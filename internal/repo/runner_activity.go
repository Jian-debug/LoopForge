package repo

import (
	"encoding/json"
	"strings"
	"time"

	"agentflow/internal/domain"
)

// RunnerActivity intentionally excludes prompts, commands, workspace paths,
// credentials and output from the administrative RunnerTask representation.
type RunnerActivity struct {
	Attempt          int       `json:"-"`
	ID               string    `json:"id"`
	RunID            string    `json:"runId,omitempty"`
	NodeID           string    `json:"nodeId,omitempty"`
	WorkflowName     string    `json:"workflowName,omitempty"`
	Action           string    `json:"action,omitempty"`
	ProjectID        string    `json:"projectId,omitempty"`
	ProjectName      string    `json:"projectName,omitempty"`
	Initiator        string    `json:"initiator,omitempty"`
	Responsible      string    `json:"responsible,omitempty"`
	Scheduled        bool      `json:"scheduled,omitempty"`
	Provider         string    `json:"provider"`
	Model            string    `gorm:"-" json:"model,omitempty"`
	RequestedModel   string    `json:"requestedModel,omitempty"`
	Effort           string    `json:"effort,omitempty"`
	SelectionSource  string    `json:"selectionSource,omitempty"`
	CredentialSource string    `json:"credentialSource,omitempty"`
	Tokens           *int64    `gorm:"-" json:"tokens"`
	Status           string    `json:"status"`
	CreatedAt        time.Time `json:"createdAt"`
}

type RunnerActivityScope struct {
	ProjectIDs     []string
	PersonalUserID int64
	Admin          bool
}

// Filter before pagination so a shared machine cannot reveal other projects'
// tasks, even through the number or ordering of pages.
func (r *RunnersRepo) RunnerActivityPage(runnerID string, scope RunnerActivityScope, history bool, offset, limit int) ([]RunnerActivity, error) {
	task := func(path string) string { return r.sqlColumnJSONText("t.payload", path) }
	ctx := r.sqlExecutionContextJSONText
	project := "COALESCE(NULLIF(" + ctx("projectId") + ", ''), CASE WHEN r.kind <> 'workspace' THEN i.project_id END, '')"
	responsible := ctx("responsibleUserId")
	trigger := "COALESCE(" + ctx("triggerUserId") + ", " + task("triggerUserId") + ")"
	fields := []string{
		"t.id", "t.attempt", "t.provider", "t.status", "t.created_at", "r.id AS run_id",
		task("nodeId") + " AS node_id", task("action") + " AS action",
		task("invocation.executor.model") + " AS requested_model",
		task("invocation.executor.effort") + " AS effort",
		task("invocation.selectionSource") + " AS selection_source",
		task("invocation.credentialSource") + " AS credential_source",
		"COALESCE(" + r.sqlColumnJSONText("r.snapshot", "name") + ", r.workflow_id) AS workflow_name",
		project + " AS project_id", "p.name AS project_name",
		"COALESCE(NULLIF(u.chinese_name,''), u.login_name) AS initiator",
		"COALESCE(NULLIF(owner_user.chinese_name,''), owner_user.login_name) AS responsible",
		"COALESCE(" + ctx("scheduleJobId") + ", '') <> '' AS scheduled",
	}
	statuses := []string{domain.RunnerTaskQueued, domain.RunnerTaskLeased, domain.RunnerTaskRunning}
	if history {
		statuses = []string{domain.RunnerTaskSuccess, domain.RunnerTaskFailed, domain.RunnerTaskCanceled}
	}
	q := r.DB.Table("runner_tasks t").Select(strings.Join(fields, ", ")).
		Joins("LEFT JOIN runs r ON r.id = "+task("runId")).
		Joins("LEFT JOIN issues i ON i.id = "+ctx("issueId")).
		Joins("LEFT JOIN projects p ON p.id = "+project).
		Joins("LEFT JOIN users u ON u.id = "+trigger).
		Joins("LEFT JOIN users owner_user ON owner_user.id = "+responsible).
		Where("(t.runner_id = ? OR (t.runner_id = '' AND t.lease_owner = ?)) AND t.status IN ?", runnerID, runnerID, statuses)
	if scope.Admin {
		q = q.Where("r.id IS NULL OR "+project+" <> '' OR r.kind <> ? OR "+responsible+" = ?", domain.RunKindWorkspace, scope.PersonalUserID)
	} else {
		allowed := r.DB.Where(project+" IN ?", scope.ProjectIDs)
		if scope.PersonalUserID > 0 {
			allowed = allowed.Or("("+project+" = '' AND "+responsible+" = ?)", scope.PersonalUserID)
		}
		q = q.Where(allowed)
	}
	rows := []RunnerActivity{}
	err := q.Order("t.created_at DESC, t.id DESC").Offset(offset).Limit(limit).Scan(&rows).Error
	return rows, err
}

// Read just the visible page's model and usage reports, in runner sequence order.
func (r *RunnersRepo) RunnerActivityReports(items []RunnerActivity) (map[string][]domain.TelemetryEvent, error) {
	events := make(map[string][]domain.TelemetryEvent)
	// Match the lease captured by the page query, even if the task is
	// reclaimed before its events are read. Legacy retries with no separate
	// cursor are ambiguous, so leave their actual usage unreported.
	ids := make([]string, 0, len(items))
	bases := make(map[string]int64, len(items))
	for _, item := range items {
		if item.Status == domain.RunnerTaskQueued {
			continue
		}
		ids = append(ids, item.ID)
		bases[item.ID] = runnerEventBase(item.Attempt)
	}
	if len(ids) == 0 {
		return events, nil
	}
	rows, err := r.DB.Model(&runnerTaskEventRow{}).Select("task_id, seq, data").
		Where("task_id IN ? AND type = ?", ids, "observation").
		Where("data LIKE ? OR data LIKE ? OR data LIKE ?", `%"usage"%`, `%"model"%`, `%"model.request"%`).
		Order("task_id, seq").Rows()
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id, data string
		var seq int64
		if err := rows.Scan(&id, &seq, &data); err != nil {
			return nil, err
		}
		if delta := seq - bases[id]; delta <= 0 || delta >= runnerEventStride {
			continue
		}
		var event domain.TelemetryEvent
		if json.Unmarshal([]byte(data), &event) == nil {
			events[id] = append(events[id], event)
		}
	}
	return events, rows.Err()
}
