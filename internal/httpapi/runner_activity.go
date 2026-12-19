package httpapi

import (
	"strconv"
	"strings"

	"agentflow/internal/domain"
	"agentflow/internal/engine"
	"agentflow/internal/repo"

	"github.com/gin-gonic/gin"
)

func (h *runnersHandlers) runnerActivity(c *gin.Context) {
	user, ok := h.requestUser(c.Request, true)
	if !ok || user.ID <= 0 {
		c.JSON(401, gin.H{"error": "请先登录"})
		return
	}
	runner, found := h.repo.Runner(c.Param("id"))
	if !found {
		c.JSON(404, gin.H{"error": "执行机器不存在"})
		return
	}
	scope := repo.RunnerActivityScope{Admin: h.isPlatformAdmin(c.Request)}
	if scope.Admin || runner.OwnerUserID == user.ID {
		scope.PersonalUserID = user.ID
		if projects, restricted := h.visibleProjectIDSet(c.Request); restricted {
			for id := range projects {
				scope.ProjectIDs = append(scope.ProjectIDs, id)
			}
		} else if !scope.Admin {
			for _, p := range h.repo.Projects() {
				scope.ProjectIDs = append(scope.ProjectIDs, p.ID)
			}
		}
	} else {
		projectID := strings.TrimSpace(c.Query("projectId"))
		if projectID == "" || !h.repo.CanUseRunner(runner, projectID, user.ID) {
			c.JSON(403, gin.H{"error": "无权查看此机器的任务"})
			return
		}
		scope.ProjectIDs = []string{projectID}
	}
	const size = 12
	view := c.DefaultQuery("view", "current")
	page, err := strconv.ParseInt(c.DefaultQuery("page", "1"), 10, 32)
	if err != nil || page < 1 || (view != "current" && view != "history") {
		c.JSON(400, gin.H{"error": "无效的任务视图或页码"})
		return
	}
	items, err := h.repo.RunnerActivityPage(runner.ID, scope, view == "history", int(page-1)*size, size+1)
	if err != nil {
		respond(c, err)
		return
	}
	more := len(items) > size
	if more {
		items = items[:size]
	}
	ids := make([]string, len(items))
	for i := range items {
		ids[i] = items[i].ID
	}
	reports, err := h.repo.RunnerActivityReports(ids)
	if err != nil {
		respond(c, err)
		return
	}
	for i := range items {
		item := &items[i]
		item.Model, item.Tokens = engine.RunnerTaskUsage(reports[item.ID])
		if item.CredentialSource != domain.RuntimeAuthLocal && item.CredentialSource != domain.RuntimeAuthPersonal {
			item.CredentialSource = ""
		}
	}
	c.JSON(200, gin.H{"items": items, "hasMore": more, "page": page})
}
