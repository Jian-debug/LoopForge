package engine

import (
	"strings"

	"agentflow/internal/domain"
	"agentflow/internal/locale"
	"agentflow/internal/repo"
)

func fixedSelectionSource(node domain.WorkflowNode, role domain.AgentDefinition) string {
	switch {
	case domain.IsPreviewBuildAgent(node.AgentID):
		return "preview"
	case role.ExecutorID != "" || strings.TrimSpace(role.Model) != "" || strings.TrimSpace(role.Effort) != "":
		return "role"
	case node.ExecutorID != "":
		return "node"
	default:
		return "builtin"
	}
}

func (a sopExecutorAccess) describeCredential(choice *SOPExecutorRequirement) {
	if !choice.Configured {
		return
	}
	choice.CredentialSource = a.credentialSource(choice.Kind)
	if choice.CredentialSource == "platform_shared" {
		choice.Model = sponsoredModel(strings.TrimSpace(choice.Model), a.sponsoredModels)
		choice.SelectionSource = "platform_shared"
	}
}

// Describe the already resolved default. Do not select a second executor for display.
func (a sopExecutorAccess) defaultPreview(d domain.AssistantDefaults) SOPExecutorRequirement {
	ex, ok := repo.BuiltInExecutor(d.Executor)
	if !ok {
		return SOPExecutorRequirement{SelectionSource: "responsible"}
	}
	choice := SOPExecutorRequirement{Kind: ex.Kind, Name: ex.Name, Configured: a.configured(ex.Kind), Model: d.Model, Effort: d.Effort}
	switch {
	case a.runnerLogin(ex.Kind) && (ex.Kind == "codex" || ex.Kind == "claude-code"):
		choice.SelectionSource = "runner_login"
	case a.user.AssistantDefaults.Executor == ex.Kind && a.user.HasExecutorCredential(ex.Kind):
		choice.SelectionSource = "personal"
		if strings.TrimSpace(a.user.AssistantDefaults.Model) == "" && d.Model != "" {
			choice.SelectionSource = "personal_catalog"
		}
	case a.user.HasExecutorCredential(ex.Kind):
		choice.SelectionSource = "credential_fallback"
	default:
		choice.SelectionSource = "runner_login"
	}
	a.describeCredential(&choice)
	return choice
}

// PlatformSOPDefault is only applicable when there is no pool assignment.
func PlatformSOPDefault(s *repo.Store, userID int64) SOPExecutorRequirement {
	a := newSOPExecutorAccess(s, domain.TelemetryContext{ResponsibleUserID: userID})
	return a.defaultPreview(a.defaults())
}

// RunnerSOPDefaults previews an unpinned role for the viewer, even on shared
// machines. Never use the machine owner's personal preferences for a member.
func RunnerSOPDefaults(s *repo.Store, userID int64, runners []repo.RunnerProjectView) map[string]SOPExecutorRequirement {
	out := make(map[string]SOPExecutorRequirement, len(runners))
	if len(runners) == 0 || userID <= 0 {
		return out
	}
	a := newSOPExecutorAccess(s, domain.TelemetryContext{ResponsibleUserID: userID})
	for _, view := range runners {
		a.runner, a.usesRunner = view.Runner, true
		a.execution.ExecutionRunnerID = view.ID
		out[view.ID] = a.defaultPreview(a.defaults())
	}
	return out
}

// A child LOOP shares the parent's checkout. Preview its roles on the same
// candidate without adding child nodes to the parent graph or readiness gates.
func (e *Engine) previewChildSteps(wf domain.WorkflowDefinition, ec domain.TelemetryContext, lang locale.Language) []SOPPreflightStep {
	var result []SOPPreflightStep
	visited := map[string]bool{wf.ID: true}
	_ = e.walkWorkflowGraph(wf, ec.ProjectID, e.storedGraph(), func(child domain.WorkflowDefinition, _ domain.WorkflowNode) error {
		if visited[child.ID] {
			return nil
		}
		visited[child.ID] = true
		child = child.LocalizedTemplate(lang)
		steps := make([]SOPPreflightStep, len(child.Nodes))
		for i, node := range child.Nodes {
			steps[i] = SOPPreflightStep{ID: node.ID, Type: node.Type, Name: node.Name, WorkflowName: child.Name}
		}
		// Unresolved steps stay visible as pending, never as a new blocker.
		_, _, _ = e.planSOPExecutorSteps(child, ec, true, steps, lang)
		for _, step := range steps {
			if step.Type == "agent" {
				result = append(result, step)
			}
		}
		return nil
	})
	return result
}
