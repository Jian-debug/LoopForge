package httpapi

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"agentflow/internal/domain"
)

func TestCodeupRunnerMR(t *testing.T) {
	t.Run("frozen", func(t *testing.T) { testCodeupRunnerMR(t, false) })
	t.Run("legacy", func(t *testing.T) { testCodeupRunnerMR(t, true) })
}

func testCodeupRunnerMR(t *testing.T, legacy bool) {
	f, posts := codeupIssueFixture(t)
	id, session := registerTestRunner(t, f.h)
	runner, _ := f.s.Runner(id)
	runner.RunnerVersion = domain.RunnerVersionGitHTTP
	runner.OwnerUserID = f.user.ID
	if err := f.s.PutRunner(runner); err != nil {
		t.Fatal(err)
	}
	run := domain.Run{
		ID: "run-codeup", Status: "running", WorkflowID: "workflow",
		ExecutionContext: domain.TelemetryContext{ProjectID: "platform", ExecutionMode: domain.ExecutionModeRunner, ExecutionRunnerID: id, ResponsibleUserID: f.user.ID, IssueID: "codeup-issue"},
		Repository:       domain.RepositoryContext{RepositoryID: "web-codeup", CloneURL: codeupTestURL, WorkBranch: "work", BaseBranch: "release"},
		Nodes:            map[string]*domain.NodeRun{"mr": {Status: "running"}},
	}
	if legacy {
		run.ExecutionContext.ExecutionMode, run.ExecutionContext.ExecutionRunnerID = "", ""
		if err := f.s.SetDefaultRunner(f.user.ID, id, time.Now()); err != nil {
			t.Fatal(err)
		}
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
	task := domain.RunnerTask{
		ID: "rt-codeup", RunnerID: id, Provider: "mock", RunID: run.ID, NodeID: "mr",
		Status: domain.RunnerTaskQueued,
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
	auth := map[string]string{"Authorization": "Bearer " + session}
	claim := requestWithHeaders(t, f.h, http.MethodPost, "/runners/tasks/claim", map[string]any{"availableRuntimes": []string{"mock"}, "capacity": 1, "noWait": true}, auth)
	if claim.Code != 200 || !strings.Contains(claim.Body.String(), `"platformCodeupMR":true`) {
		t.Fatalf("claim did not enable relay: %d", claim.Code)
	}
	if start := requestWithHeaders(t, f.h, http.MethodPost, "/runners/tasks/"+task.ID+"/start", nil, auth); start.Code != 200 {
		t.Fatal(start.Code)
	}
	task, _ = f.s.RunnerTask(task.ID)
	path := "/runners/tasks/" + task.ID + "/codeup-mr"
	input := domain.CodeupMRRequest{Attempt: task.Attempt, Path: "org/group/web", Source: "work", Target: "release", Title: "Fix"}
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
	input.Attempt = 0
	post(409)
	input.Attempt = task.Attempt
	task.Attempt++
	save()
	post(409) // same machine reclaimed this task
	input.Attempt = task.Attempt
	task.LeaseOwner = "another"
	save()
	post(409)
	task.LeaseOwner = id
	task.DesiredState = domain.RunnerTaskDesiredCancel
	save()
	post(409)
	task.DesiredState = ""
	save()
	if !legacy {
		run.ExecutionContext.ExecutionRunnerID = "other"
		if err := f.s.PutRun(run); err != nil {
			t.Fatal(err)
		}
		post(403)
		run.ExecutionContext.ExecutionRunnerID = id
		if err := f.s.PutRun(run); err != nil {
			t.Fatal(err)
		}
	}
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
	if legacy {
		if err := f.s.SetDefaultRunner(f.user.ID, "", time.Now()); err != nil {
			t.Fatal(err)
		}
		// Changing a preference affects future dispatches, not the current lease.
		post(200)
		if *posts != 1 {
			t.Fatal("did not reuse after preference change")
		}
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
	until := time.Now().Add(-time.Minute)
	task.LeaseUntil = &until
	save()
	post(409)
}
