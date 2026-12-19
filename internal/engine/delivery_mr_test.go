package engine

import (
	"errors"
	"strings"
	"testing"
	"time"

	"agentflow/internal/domain"
	"agentflow/internal/repo"
	"agentflow/internal/runtime"
)

func TestDeliveryMRsFromRunFallsBackWhenLookupFails(t *testing.T) {
	t.Parallel()
	e := &Engine{FindBranchMR: func(project, branch string) (domain.DeliveryMR, bool, error) {
		if project == "g/a" {
			return domain.DeliveryMR{IID: 21, GongfengState: "opened"}, true, nil
		}
		return domain.DeliveryMR{}, false, errors.New("gongfeng unavailable")
	}}
	run := domain.Run{
		ID: "run-1",
		Repositories: []domain.RepositoryContext{
			{RepositoryID: "a", GongfengProjectID: "g/a", WorkBranch: "feature/x"},
			{RepositoryID: "b", GongfengProjectID: "g/b", WorkBranch: "feature/x"},
		},
		Artifacts: []domain.Artifact{{Name: "mr-body", Content: "https://git.example.com/g/a/-/merge_requests/1 https://git.example.com/g/b/-/merge_requests/6"}},
	}
	got, ok := e.deliveryMRsFromRun(run)
	if !ok || len(got) != 2 || got[0].IID != 21 || got[1].IID != 6 || got[1].RepositoryID != "b" {
		t.Fatalf("deliveryMRsFromRun() = %+v", got)
	}
}

func TestCodeupDeliveryRetryAfterTransientFailure(t *testing.T) {
	s, err := repo.OpenTest()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Close)
	issue := domain.Issue{ID: "work", ProjectID: "p", Status: "in_progress", LatestTaskID: "t", RepositoryIDs: []string{"a", "b"}}
	if err := s.PutIssue(issue); err != nil {
		t.Fatal(err)
	}
	if err := s.MarkIssueDeliveredFromSOP(issue.ID, "", time.Now().Add(-time.Hour)); err != nil {
		t.Fatal(err)
	}
	reopened, err := s.ReopenDeliveredIssue(issue.ID)
	if err != nil || reopened.DeliveryState != "reopened" {
		t.Fatal(reopened.DeliveryState, err)
	}
	reopened.LatestTaskID = "next"
	if err := s.PutIssue(reopened); err != nil {
		t.Fatal(err)
	}
	if err := s.PutTask(domain.Task{ID: "next", IssueID: issue.ID, RunID: "run", Status: "completed"}); err != nil {
		t.Fatal(err)
	}
	run := domain.Run{ID: "run", CreatedAt: reopened.DeliveryUpdatedAt.Add(time.Second), Status: "succeeded", ExecutionContext: domain.TelemetryContext{IssueID: issue.ID, ResponsibleUserID: 7},
		Events: []domain.RunEvent{{ID: "ev", RunID: "run", Type: "codeup.delivery.pending", Timestamp: time.Now().Add(-time.Hour)}}}
	for _, id := range issue.RepositoryIDs {
		run.Repositories = append(run.Repositories, domain.RepositoryContext{RepositoryID: id, CloneURL: "https://codeup.aliyun.com/org/team/" + id + ".git", WorkBranch: "feature", BaseBranch: "release"})
	}
	if err := s.PutRun(run); err != nil {
		t.Fatal(err)
	}
	e := New(s, runtime.NewManager(t.TempDir()))
	unavailable := true
	e.FindBranchMRsInto = func(q domain.BranchMRQuery) ([]domain.DeliveryMR, error) {
		if unavailable && strings.HasSuffix(q.RemoteProject, "/b") {
			return nil, errors.New("temporary timeout")
		}
		return []domain.DeliveryMR{{Project: q.RemoteProject, IID: 1, GongfengState: "opened", SourceBranch: "feature", TargetBranch: "release", HeadSHA: "tip"}}, nil
	}
	e.registerRunDelivery(run, time.Now())
	if got, _ := s.Issue(issue.ID); len(got.DeliveryMRList()) != 0 || got.DeliveryLocked() {
		t.Fatal("partial delivery")
	}
	unavailable = false
	e.RetryCodeupDeliveries()
	if got, _ := s.Issue(issue.ID); len(got.DeliveryMRList()) != 2 || got.Status != "in_review" || got.DeliveryState != "" {
		t.Fatalf("missing recovered MRs: %+v", got.DeliveryMRList())
	}
	if ids, err := s.PendingCodeupDeliveries(time.Now()); err != nil || len(ids) != 0 {
		t.Fatal(ids, err)
	}
}
