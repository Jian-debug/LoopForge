package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"agentflow/internal/codeup"
	"agentflow/internal/domain"
)

var workspaceCodeupTool = agentToolDescriptor{
	Name: "workbench_codeup_mr", Kind: "workspace",
	Description: "推送 Codeup 工作分支后，按当前项目的仓库地址、源分支和目标分支创建或复用合并请求，并登记到当前需求。目标分支省略时使用项目仓库配置。不会合并。",
	InputSchema: json.RawMessage(`{"type":"object","properties":{"repository":{"type":"string","description":"Codeup HTTPS or SSH clone URL"},"source":{"type":"string"},"target":{"type":"string"},"title":{"type":"string"},"description":{"type":"string"}},"required":["repository","source","title"],"additionalProperties":false}`),
}

func (h *agentToolGateway) workspaceCodeupMR(ctx context.Context, s *AgentToolSession, run domain.Run, args map[string]any) (string, error) {
	if s.Mode != AgentToolAssistant || s.RuntimeMode != domain.AssistantModeWorkspace || s.ProjectID == "" || run.ExecutionContext.ProjectID != s.ProjectID || s.ExecMode.ReadOnly || !h.nativeToolTurnActive(ctx, s) || !h.speakerProjectWriter(s.ProjectID, s.User, s.UserID) {
		return "", errAgentToolForbidden
	}
	if run.ExecutionContext.IssueID != "" {
		if issue, ok := h.repo.Issue(run.ExecutionContext.IssueID); !ok || issue.ProjectID != s.ProjectID || issue.Completed() || issue.Status == "cancelled" {
			return "", errors.New("工作区绑定的需求不可交付")
		}
	}
	if !run.IsWorkspace() && (!sopStopped(run) || run.ExecutionContext.IssueID == "") {
		return "", errors.New("请先暂停已绑定需求的 LOOP，再接管工作区")
	}
	raw, _ := args["repository"].(string)
	path, ok := domain.CodeupRepositoryPath(raw)
	if !ok {
		return "", errors.New("请提供 Codeup 仓库克隆地址")
	}
	repos := projectRepositories(h.repo.Repositories(), s.ProjectID)
	repo, ok := repositoryForMRProject(repos, domain.MRProjectCodeup+path)
	if !ok {
		return "", errors.New("当前项目未绑定此 Codeup 仓库")
	}
	source, _ := args["source"].(string)
	target, _ := args["target"].(string)
	title, _ := args["title"].(string)
	body, _ := args["description"].(string)
	if !run.IsWorkspace() {
		allowed := false
		for _, rc := range run.RepositoryContexts() {
			if rc.RepositoryID == repo.ID && rc.DeliveryProject() == repo.DeliveryProject() && !rc.ReadOnly && !rc.AlignOnly && source == rc.WorkBranch {
				base := rc.BaseBranch
				if base == "" {
					base = rc.DefaultBranch
				}
				if target == "" {
					target = base
				}
				allowed = target == base
				break
			}
		}
		if !allowed {
			return "", errAgentToolForbidden
		}
	}
	if target == "" {
		target = repo.DefaultBranch
	}
	if !domain.ValidNewWorkBranchName(source) || !domain.ValidNewWorkBranchName(target) || source == target || strings.TrimSpace(title) == "" {
		return "", errors.New("请提供有效的工作分支、目标分支和 MR 标题")
	}
	call := assistantMCPCall{Server: "Codeup", Tool: workspaceCodeupTool.Name, Arguments: map[string]any{"repository": path, "source": source, "target": target, "title": title, "description": body}}
	if !s.ExecMode.AutoWrite {
		if err := h.waitForExternalWriteApproval(ctx, s, call.Tool, call); err != nil {
			return "", err
		}
	} else if s.ExecMode.ReviewWrites {
		review := reviewAssistantAction(withApprovalActionSource(ctx, approvalSourceExternalMCP), call.Tool, "创建或复用 Codeup MR 并登记需求", call.Arguments)
		if !review.allows() {
			return "", assistantReviewRefusal(call.Tool, review)
		}
	}
	if !h.nativeToolTurnActive(ctx, s) || !h.speakerProjectWriter(s.ProjectID, s.User, s.UserID) {
		return "", errAgentToolForbidden
	}
	cred, _ := h.repo.GitHTTPCredentialForHost(ctx, s.UserID, domain.CodeupHost)
	client, err := codeup.New(gitHostClient(h.repo.PlatformGitHTTPSAddresses), cred, path)
	if err != nil {
		return "", err
	}
	head, err := client.BranchHead(ctx, source)
	if err != nil {
		return "", err
	}
	checkouts, err := h.assistant().workspaceCheckouts(ctx, run)
	if err != nil {
		return "", err
	}
	matched := false
	for _, checkout := range checkouts {
		if !slices.Contains(checkout.Heads, head) {
			continue
		}
		for _, remote := range checkout.Remotes {
			if p, ok := domain.CodeupRepositoryPath(remote); ok && p == path {
				matched = true
			}
		}
	}
	if !matched {
		return "", errors.New("Codeup 远端分支与当前工作区不匹配，请先推送工作分支")
	}
	mr, err := client.Ensure(ctx, source, target, title, body)
	if err != nil {
		return "", err
	}
	key := domain.MRDeliveryKey{Project: mr.Project, IID: mr.IID}
	if previous := h.repo.MRDeliveryStatesMap([]domain.MRDeliveryKey{key})[key]; previous.IssueID != "" && previous.IssueID != run.ExecutionContext.IssueID {
		return "", fmt.Errorf("%s 已关联其他需求", mr.URL)
	}
	issue, _, err := h.linkConversationRequirement(s, run, conversationRequirement{Title: title, Description: body}, true)
	if err != nil || issue.ID == "" {
		return "", fmt.Errorf("Codeup MR %s 已存在，关联需求失败", mr.URL)
	}
	if err := h.recordConversationMRs(issue.ID, []deliveredMR{{URL: mr.URL, SourceBranch: source, TargetBranch: target, RegisteredBy: s.UserID}}, repos); err != nil {
		return "", fmt.Errorf("Codeup MR %s 已存在，登记失败: %w", mr.URL, err)
	}
	data, _ := json.Marshal(map[string]any{"url": mr.URL, "issueId": issue.ID, "target": target, "source": source})
	return string(data), nil
}
