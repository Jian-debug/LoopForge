package httpapi

import (
	"log"
	"net/http"
	"time"

	"agentflow/internal/codeup"
	"agentflow/internal/domain"

	"github.com/gin-gonic/gin"
)

// A runner may request an MR only for its active LOOP checkout. The normal
// completion gate independently verifies the remote head and links the issue.
func (h *runnersHandlers) runnerTaskCodeupMR(c *gin.Context) {
	runner, ok := h.runnerSessionAuth(c)
	if !ok {
		return
	}
	var input domain.CodeupMRRequest
	if !decodeLimit(c, &input, 64<<10) {
		return
	}
	task, ok := h.repo.RunnerTask(c.Param("id"))
	if !ok || task.LeaseOwner != runner.ID || task.RunnerID != runner.ID ||
		input.Attempt <= 0 || task.Attempt != input.Attempt || task.LeaseUntil == nil ||
		!task.LeaseUntil.After(time.Now()) || task.Status != domain.RunnerTaskRunning || task.DesiredState == domain.RunnerTaskDesiredCancel {
		c.JSON(http.StatusConflict, gin.H{"error": "task lease lost"})
		return
	}
	run, err := h.repo.RunWithNodes(task.RunID)
	if err != nil || run.ID == "" || !codeupTaskMatches(task, run, input) ||
		(run.ExecutionContext.IssueID != "" && !h.repo.CodeupDeliveryCurrent(run)) {
		c.JSON(http.StatusForbidden, gin.H{"error": "Codeup 合并请求与当前任务的仓库、分支或责任人不匹配"})
		return
	}
	ctx := c.Request.Context()
	cred, _ := h.repo.GitHTTPCredentialForHost(ctx, run.ExecutionContext.ResponsibleUserID, domain.CodeupHost)
	client, err := codeup.New(gitHostClient(h.repo.PlatformGitHTTPSAddresses), cred, input.Path)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	mr, err := client.Ensure(ctx, input.Source, input.Target, input.Title, input.Description)
	if err != nil {
		c.JSON(http.StatusBadGateway, gin.H{"error": err.Error()})
		return
	}
	log.Printf("Codeup MR via platform run=%s task=%s iid=%d", run.ID, task.ID, mr.IID)
	c.JSON(http.StatusOK, gin.H{"url": mr.URL})
}

func codeupTaskMatches(task domain.RunnerTask, run domain.Run, input domain.CodeupMRRequest) bool {
	inv, actor := task.Invocation, run.ExecutionContext
	// Legacy runs have no target snapshot. Dispatch already captured the
	// selected default in task.RunnerID, which the lease check authenticated.
	legacy := actor.ExecutionMode == "" && actor.ExecutionRunnerID == "" && actor.ExecutionPool != domain.ExecutionPoolProjectAuto
	if !legacy && (actor.ExecutionMode != domain.ExecutionModeRunner || actor.ExecutionRunnerID != task.RunnerID) {
		return false
	}
	node := run.Nodes[task.NodeID]
	if inv == nil || task.Action != "" || inv.RunID != run.ID || inv.NodeID != task.NodeID ||
		actor.ResponsibleUserID <= 0 || inv.GitHTTPUserID != actor.ResponsibleUserID ||
		run.Status != "running" || run.CancelRequested || run.PauseRequested || node == nil || node.Status != "running" || actor.IsEvolutionReplay() {
		return false
	}
	for _, rc := range run.RepositoryContexts() {
		if rc.ReadOnly || rc.AlignOnly || rc.WorkBranch != input.Source || rc.DeliveryProject() != domain.MRProjectCodeup+input.Path {
			continue
		}
		for _, repo := range inv.Repositories {
			if repo.RepositoryID == rc.RepositoryID && repo.CloneURL == rc.CloneURL && repo.WorkBranch == input.Source && repo.Ref == input.Target {
				return true
			}
		}
	}
	return false
}
