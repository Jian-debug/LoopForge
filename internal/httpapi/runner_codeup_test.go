package httpapi

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"agentflow/internal/domain"
)

func TestCodeupRunnerMR(t *testing.T) {
	f, posts := codeupIssueFixture(t)
	id, session := registerTestRunner(t, f.h)
	run := domain.Run{
		ID: "run-codeup", Status: "running", WorkflowID: "workflow",
		ExecutionContext: domain.TelemetryContext{ProjectID: "platform", ExecutionRunnerID: id, ResponsibleUserID: f.user.ID, IssueID: "codeup-issue"},
		Repository:       domain.RepositoryContext{RepositoryID: "web-codeup", CloneURL: codeupTestURL, WorkBranch: "work", BaseBranch: "release"},
		Nodes:            map[string]*domain.NodeRun{"mr": {Status: "running"}},
	}
	if err := f.s.PutRun(run); err != nil {
		t.Fatal(err)
	}
	issue, _ := f.s.Issue("codeup-issue")
	issue.LatestTaskID = "delivery"
	if err := f.s.PutIssue(issue); err != nil {
		t.Fatal(err)
	}
	if err := f.s.PutTask(domain.Task{ID: issue.LatestTaskID, IssueID: issue.ID, RunID: run.ID}); err != nil {
		t.Fatal(err)
	}
	until := time.Now().Add(time.Minute)
	task := domain.RunnerTask{
		ID: "rt-codeup", RunnerID: id, Provider: "terminal", RunID: run.ID, NodeID: "mr",
		Status: domain.RunnerTaskRunning, LeaseOwner: id, LeaseUntil: &until,
		Invocation: &domain.RunnerInvocation{
			RunID: run.ID, NodeID: "mr", GitHTTPUserID: f.user.ID,
			Repositories: []domain.RunnerRepository{{RepositoryID: "web-codeup", CloneURL: codeupTestURL, WorkBranch: "work", Ref: "release"}},
		},
	}
	save := func() {
		t.Helper()
		if err := f.s.PutRunnerTask(task); err != nil {
			t.Fatal(err)
		}
	}
	save()
	path := "/runners/tasks/" + task.ID + "/codeup-mr"
	input := domain.CodeupMRRequest{Path: "org/group/web", Source: "work", Target: "release", Title: "Fix"}
	post := func(want int) {
		t.Helper()
		r := requestWithHeaders(t, f.h, http.MethodPost, path, input, map[string]string{"Authorization": "Bearer " + session})
		if r.Code != want || strings.Contains(r.Body.String(), "mock-access") || (want == 200 && !strings.Contains(r.Body.String(), "org/group/web/change/8")) {
			t.Fatalf("got %d %s, want %d", r.Code, r.Body.String(), want)
		}
	}
	if r := requestWithHeaders(t, f.h, http.MethodPost, path, input, nil); r.Code != 401 {
		t.Fatal(r.Code)
	}
	task.LeaseOwner = "another"
	save()
	post(409)
	task.LeaseOwner = id
	task.DesiredState = domain.RunnerTaskDesiredCancel
	save()
	post(409)
	task.DesiredState = ""
	save()
	input.Path = "org/other"
	post(403)
	input.Path = "org/group/web"
	input.Target = "master"
	post(403)
	input.Target = "release"
	input.Source = "other"
	post(403)
	input.Source = "work"
	task.Invocation.GitHTTPUserID++
	save()
	post(403)
	task.Invocation.GitHTTPUserID--
	save()
	if *posts != 0 {
		t.Fatal("unauthorized remote write")
	}
	post(200)
	post(200)
	if *posts != 1 {
		t.Fatal("expected one remote write", *posts)
	}
	issue, _ = f.s.Issue(issue.ID)
	if len(issue.DeliveryMRList()) != 0 {
		t.Fatal("registered before delivery verification")
	}
	issue.LatestTaskID = "newer"
	if err := f.s.PutIssue(issue); err != nil {
		t.Fatal(err)
	}
	post(403)
	until = time.Now().Add(-time.Minute)
	save()
	post(409)
}
