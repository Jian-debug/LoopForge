package httpapi

import (
	"net/http"
	"slices"
	"strings"
	"time"

	"agentflow/internal/codeup"
	"agentflow/internal/domain"

	"github.com/gin-gonic/gin"
)

// UI actions always use the signed-in writer's own credential. The scheduled
// tracker separately keeps using the user who first registered the MR.
func (h issuesHandlers) issueCodeupClient(c *gin.Context, project string) (*codeup.Client, int64) {
	user, ok := h.requestUser(c.Request, false)
	if !ok || user == nil || user.ID <= 0 {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "请先登录"})
		return nil, 0
	}
	cred, _ := h.repo.GitHTTPCredentialForHost(c.Request.Context(), user.ID, domain.CodeupHost)
	client, err := codeup.New(gitHostClient(h.repo.PlatformGitHTTPSAddresses), cred, strings.TrimPrefix(project, domain.MRProjectCodeup))
	if err != nil {
		c.JSON(400, gin.H{"error": err.Error()})
		return nil, 0
	}
	return client, user.ID
}

func (h issuesHandlers) createCodeupMR(c *gin.Context, issue domain.Issue) {
	var input struct{ RepositoryID, Source, Target, Title, Description string }
	if !decodeLimit(c, &input, 64<<10) {
		return
	}
	ids := issue.EffectiveRepositoryIDs()
	if len(ids) == 0 {
		p, _ := h.repo.Project(issue.ProjectID)
		ids = []string{p.DefaultRepositoryID}
	}
	r, ok := h.repo.Repository(input.RepositoryID)
	if !ok || r.ProjectID != issue.ProjectID || !slices.Contains(ids, r.ID) || !strings.HasPrefix(r.DeliveryProject(), domain.MRProjectCodeup) {
		c.JSON(400, gin.H{"error": "请选择当前需求绑定的 Codeup 仓库"})
		return
	}
	if issue.Completed() || issue.Status == "cancelled" || issue.DeliveryLocked() || input.Target != r.DefaultBranch {
		c.JSON(409, gin.H{"error": "需求状态或交付分支已变化，请刷新后重试"})
		return
	}
	client, uid := h.issueCodeupClient(c, r.DeliveryProject())
	if client == nil {
		return
	}
	mr, err := client.Ensure(c.Request.Context(), input.Source, input.Target, input.Title, input.Description)
	if err != nil {
		c.JSON(400, gin.H{"error": err.Error()})
		return
	}
	if err := h.registerIssueMRs(issue.ID, []deliveredMR{{URL: mr.URL, SourceBranch: mr.SourceBranch, TargetBranch: mr.TargetBranch, RegisteredBy: uid}}, []domain.Repository{r}); err != nil {
		c.JSON(409, gin.H{"error": "Codeup MR 已存在，登记失败：" + mr.URL + " " + err.Error()})
		return
	}
	updated, _ := h.repo.Issue(issue.ID)
	h.writeIssueView(c, 200, updated)
}

func (h issuesHandlers) refreshCodeupMR(c *gin.Context, issue domain.Issue) {
	var input struct{ URL string }
	if !decodeLimit(c, &input, 8<<10) {
		return
	}
	project, id, url, ok := domain.ParseDeliveryMRURL(input.URL)
	if !ok || !strings.HasPrefix(project, domain.MRProjectCodeup) || !issue.HasDeliveryMR(url) {
		c.JSON(400, gin.H{"error": "请选择已关联的 Codeup 合并请求"})
		return
	}
	key := domain.MRDeliveryKey{Project: project, IID: id}
	if row := h.repo.MRDeliveryStatesMap([]domain.MRDeliveryKey{key})[key]; row.IssueID != issue.ID {
		c.JSON(409, gin.H{"error": "合并请求归属已变化"})
		return
	}
	client, _ := h.issueCodeupClient(c, project)
	if client == nil {
		return
	}
	mr, err := client.Get(c.Request.Context(), id)
	if err != nil {
		c.JSON(502, gin.H{"error": err.Error()})
		return
	}
	if err := h.repo.UpdateMRDeliveryState(project, id, mr.State, mr.TargetBranch, time.Time{}, time.Now().UTC()); err != nil {
		respond(c, err)
		return
	}
	updated, _ := h.repo.Issue(issue.ID)
	h.writeIssueView(c, 200, updated)
}
