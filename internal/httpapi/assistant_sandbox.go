package httpapi

import (
	"agentflow/internal/domain"
	"fmt"
	"strings"

	"github.com/gin-gonic/gin"
)

func (d *deps) conversationSandboxChoice(s domain.AssistantSession, userID int64, id string) (domain.SandboxProfile, error) {
	if id != domain.DirectRunnerSandboxID {
		return d.repo.ResolveConversationSandbox(s.ProjectID, id)
	}
	target := s.Execution()
	runner, ok := d.repo.Runner(target.RunnerID)
	if !ok || target.Pool != domain.ExecutionModeRunner || userID <= 0 || s.Shared || s.RunID != "" ||
		runner.OwnerUserID != userID || runner.OS != "windows" || !d.repo.CanUseConversationRunner(runner, s.ProjectID, userID) {
		return domain.SandboxProfile{}, fmt.Errorf("本机直接运行需要在自己的对话中选择自己的 Windows 执行机器")
	}
	return domain.DirectRunnerSandbox(runner.ID), nil
}

func (d *deps) conversationProfileAllowed(profile domain.SandboxProfile, s domain.AssistantSession, userID int64) bool {
	if profile.Driver != domain.SandboxDriverLocal {
		return domain.ConversationSandboxDriver(profile.Driver)
	}
	if s.UserID != userID || s.SandboxProfileID != domain.DirectRunnerSandboxID || !profile.SupportsConversation(s.Execution().RunnerID) {
		return false
	}
	_, err := d.conversationSandboxChoice(s, userID, s.SandboxProfileID)
	return err == nil
}

// sessionSandbox changes only the environment preference, never the transcript
// or the already-frozen environment of an existing workspace.
func (h *assistantHandlers) sessionSandbox(c *gin.Context) {
	u, ok := h.requestUser(c.Request, true)
	if !ok {
		c.JSON(401, gin.H{"error": "请先登录"})
		return
	}
	ownerID, _, err := h.conversationScope(c, c.Param("id"), "", "", u.ID)
	if err != nil {
		c.JSON(403, gin.H{"error": err.Error()})
		return
	}
	s, ok := h.repo.AssistantSession(ownerID, c.Param("id"))
	if !ok || s.Shared || s.RunID != "" || (s.ProjectID == "" && s.UserID != u.ID) {
		c.JSON(403, gin.H{"error": "仅个人对话或普通项目会话可以选择运行环境"})
		return
	}
	var body struct {
		SandboxProfileID *string `json:"sandboxProfileId"`
	}
	if !decode(c, &body) {
		return
	}
	if body.SandboxProfileID == nil {
		c.JSON(400, gin.H{"error": "请提供 sandboxProfileId，空字符串表示跟随项目默认"})
		return
	}
	id := strings.TrimSpace(*body.SandboxProfileID)
	if id == domain.DirectRunnerSandboxID && s.UserID != u.ID {
		c.JSON(403, gin.H{"error": "只有会话创建者能选择本机直接运行"})
		return
	}
	if id != "" {
		profile, err := h.conversationSandboxChoice(s, u.ID, id)
		if err != nil {
			c.JSON(400, gin.H{"error": err.Error()})
			return
		}
		id = profile.ID
	}
	if err := h.repo.SetAssistantSessionSandbox(ownerID, s.ID, id); err != nil {
		c.JSON(409, gin.H{"error": err.Error()})
		return
	}
	stored, _ := h.repo.AssistantSession(ownerID, s.ID)
	c.JSON(200, sanitizeAssistantSessionForViewer(stored, u.ID))
}
