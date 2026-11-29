package engine

import (
	"context"
	"fmt"
	"strings"

	"agentflow/internal/domain"
)

// StartConversationWorkspace allocates an idle workspace, never a LOOP scheduler
// or a group of role tasks. Docker definitions are frozen by the normal run builder.
func (e *Engine) StartConversationWorkspace(input string, actor domain.TelemetryContext, sandboxID string) (domain.Run, error) {
	if strings.TrimSpace(input) == "" {
		return domain.Run{}, fmt.Errorf("请填写工作区目标")
	}
	actor.ProjectID = strings.TrimSpace(actor.ProjectID)
	if actor.ProjectID == "" {
		if actor.ResponsibleUserID <= 0 {
			return domain.Run{}, fmt.Errorf("个人工作区需要登录用户")
		}
	} else if _, ok := e.repo.Project(actor.ProjectID); !ok {
		return domain.Run{}, fmt.Errorf("项目不存在")
	}
	if actor.DispatchSandbox != nil {
		p := actor.DispatchSandbox
		if p.Driver != domain.SandboxDriverLocal || p.ID != sandboxID || !p.SupportsConversation(actor.ExecutionRunnerID) {
			return domain.Run{}, fmt.Errorf("本机直接运行需要绑定执行机器")
		}
	} else if _, err := e.repo.ConversationSandbox(actor.ProjectID, sandboxID); err != nil {
		return domain.Run{}, err
	}
	wf := domain.WorkflowDefinition{ID: domain.ConversationWorkspaceWorkflowID, Name: "对话工作区", Version: 1, ProjectID: actor.ProjectID, SandboxProfileID: sandboxID, Nodes: []domain.WorkflowNode{}, Edges: []domain.WorkflowEdge{}}
	return e.startWorkflowDefinition(context.Background(), wf, input, nil, actor, true)
}
