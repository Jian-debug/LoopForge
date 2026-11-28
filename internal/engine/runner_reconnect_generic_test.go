package engine

import (
	"testing"

	"agentflow/internal/domain"
	"agentflow/internal/repo"
)

// A generic template ships its roles inside the template payload. Dispatch
// resolves those roles through the template, so reconnect validation has to do
// the same instead of failing on a stored-catalog miss.
func TestValidateExecutionReconnectResolvesGenericTemplateAgent(t *testing.T) {
	e, _ := cvEEngine(t)
	cvERunner(t, e, "online", domain.RunnerStatusOnline, "codex")
	node := domain.WorkflowNode{ID: "n", Type: "agent", AgentID: "tpl-agent"}
	if err := e.repo.PutGenericTemplate(repo.GenericTemplate{
		Workflow: domain.WorkflowDefinition{ID: "wf-tpl", SandboxProfileID: "local", Nodes: []domain.WorkflowNode{node}},
		Agents:   []domain.AgentDefinition{{ID: "tpl-agent", Name: "Template Role", ExecutorID: "codex"}},
	}); err != nil {
		t.Fatal(err)
	}
	run := cvERunnerRun("generic-reconnect", "online")
	run.WorkflowSnapshot = domain.WorkflowDefinition{ID: "wf-tpl", SandboxProfileID: "local", Nodes: []domain.WorkflowNode{node}}
	if err := e.validateExecutionReconnect(run, "n"); err != nil {
		t.Fatalf("generic template role rejected: %v", err)
	}
	run.WorkflowSnapshot.Nodes[0].AgentID = "absent-agent"
	if err := e.validateExecutionReconnect(run, "n"); err == nil {
		t.Fatal("absent agent accepted")
	}
}
