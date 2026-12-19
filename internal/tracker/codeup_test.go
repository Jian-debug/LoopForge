package tracker

import (
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"agentflow/internal/domain"
	"agentflow/internal/gitegress"
	"agentflow/internal/repo"
)

type codeupTransport func(*http.Request) (*http.Response, error)

func (f codeupTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestCodeupDeliveryLifecycle(t *testing.T) {
	st, err := repo.OpenTest()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(st.Close)
	if err := st.PutUser(domain.User{LoginName: "codeup-user"}); err != nil {
		t.Fatal(err)
	}
	user, _ := st.UserByLoginName("codeup-user")
	cred := domain.GitHTTPCredentialSecret{GitHTTPCredential: domain.GitHTTPCredential{Host: domain.CodeupHost, Platform: "codeup", Name: "test"}, Token: "test-token"}
	if err := st.SaveGitHTTPCredential(user.ID, "", cred); err != nil {
		t.Fatal(err)
	}
	if err := st.PutProject(domain.Project{ID: "p", Name: "P", Key: "P"}); err != nil {
		t.Fatal(err)
	}
	const project = domain.MRProjectCodeup + "org/team/repo"
	r := domain.Repository{ID: "r1", ProjectID: "p", Name: "repo", CloneURL: "https://codeup.aliyun.com/org/team/repo.git", Provider: "https", DefaultBranch: "release"}
	if err := st.PutRepository(r); err != nil {
		t.Fatal(err)
	}
	other := r
	other.ID, other.Name, other.DefaultBranch = "r0", "aaa", "other"
	if err := st.PutRepository(other); err != nil {
		t.Fatal(err)
	}
	if err := st.PutIssue(domain.Issue{ID: "i1", Title: "Test", ProjectID: "p", RepositoryID: r.ID, Status: "in_progress"}); err != nil {
		t.Fatal(err)
	}
	old := codeupHTTPClient
	t.Cleanup(func() { codeupHTTPClient = old })
	state, target := "UNDER_REVIEW", "release"
	deleted := false
	codeupHTTPClient = func(gitegress.HTTPSHostLookup) *http.Client {
		return &http.Client{Transport: codeupTransport(func(req *http.Request) (*http.Response, error) {
			if req.Header.Get("x-yunxiao-token") != "test-token" || req.Method != "GET" {
				t.Fatal("wrong credential or method")
			}
			body := ""
			switch {
			case strings.HasSuffix(req.URL.Path, "/branches/work"):
				if deleted {
					return &http.Response{StatusCode: 404, Body: io.NopCloser(strings.NewReader(""))}, nil
				}
				body = `{"name":"work","commit":{"id":"abc"}}`
			case strings.HasSuffix(req.URL.Path, "/changeRequests/7"):
				body = fmt.Sprintf(`{"localId":7,"sourceProjectId":3,"targetProjectId":3,"sourceBranch":"work","status":%q,"targetBranch":%q}`, state, target)
			case strings.HasSuffix(req.URL.Path, "/changeRequests"):
				body = `[{"sourceProjectId":3,"targetProjectId":3,"sourceBranch":"work","targetBranch":"release","localId":7,"state":"TO_BE_MERGED"}]`
			case strings.HasSuffix(req.URL.Path, "/changeRequests/7/diffs/patches"):
				body = `[{"relatedMergeItemType":"MERGE_TARGET","versionNo":4,"commitId":"target"},{"relatedMergeItemType":"MERGE_SOURCE","versionNo":3,"commitId":"abc"},{"relatedMergeItemType":"MERGE_SOURCE","versionNo":1,"commitId":"old"}]`
			case strings.HasSuffix(req.URL.Path, "/org/team/repo"):
				body = `{"id":3}`
			default:
				t.Fatalf("unexpected path %s", req.URL)
			}
			return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body))}, nil
		})}
	}
	s := NewService()
	s.ConfigureWithStore(domain.SyncConfig{}, st)
	q := domain.BranchMRQuery{RemoteProject: project, SourceBranch: "work", TargetBranch: "release", ResponsibleUserID: user.ID}
	mrs, err := s.FindBranchMRsInto(q)
	if err != nil || len(mrs) != 1 || mrs[0].HeadSHA != "abc" {
		t.Fatal(mrs, err)
	}
	q.CodeupProof = &domain.CodeupGateProof{Project: project, Source: "work", Target: "release", Tip: "abc"}
	if got, err := s.FindBranchMRsInto(q); err != nil || len(got) != 0 {
		t.Fatal("unchanged repository", got, err)
	}
	q.CodeupProof.Tip = "before-push"
	for _, iid := range []int{0, 7} {
		q.CodeupProof.IID = iid
		if _, err := s.FindBranchMRsInto(q); err == nil {
			t.Fatalf("accepted a push after gate, iid=%d", iid)
		}
	}
	deleted, state = true, "MERGED"
	if _, err := s.FindBranchMRsInto(q); err == nil {
		t.Fatal("accepted a deleted ref with a stale review")
	}
	q.CodeupProof.Tip = "abc"
	if got, err := s.FindBranchMRsInto(q); err != nil || len(got) != 1 || got[0].State != "merged" {
		t.Fatal(got, err)
	}
	state = "UNDER_REVIEW"
	if _, err := s.FindBranchMRsInto(q); err == nil {
		t.Fatal("accepted an unmerged review with a deleted ref")
	}
	deleted = false
	mrs[0].RegisteredBy = user.ID
	if err := st.MarkIssueDeliveredFromSOPMRs("i1", mrs, time.Now()); err != nil {
		t.Fatal(err)
	}
	issue, _ := st.Issue("i1")
	if issue.Completed() || issue.Status != "in_review" || issue.DeliveryLocked() {
		t.Fatalf("premature completion %s %s", issue.Status, issue.DeliveryMRState)
	}
	// Closing a superseded MR should not prevent delivery via its replacement.
	previous := domain.DeliveryMR{Project: project, IID: 6, URL: domain.GongfengMRURL(project, 6), RegisteredBy: user.ID, GongfengState: "closed", TargetBranch: "release"}
	if err := st.MarkIssueDeliveredFromSOPMRs("i1", append([]domain.DeliveryMR{previous}, mrs...), time.Now()); err != nil {
		t.Fatal(err)
	}
	key := domain.MRDeliveryKey{Project: project, IID: 7}
	row := st.MRDeliveryStatesMap([]domain.MRDeliveryKey{key})[key]
	if row.RegisteredBy != user.ID {
		t.Fatal(row)
	}
	for _, test := range []struct {
		status, target, want string
		done                 bool
	}{
		{"UNDER_REVIEW", "release", "opened", false}, {"CLOSED", "release", "closed", false}, {"MERGED", "develop", "integrated", false}, {"MERGED", "release", "merged", true},
	} {
		state, target = test.status, test.target
		if ok, err := s.refreshExternalDelivery(st, row); err != nil || !ok {
			t.Fatal(ok, err)
		}
		issue, _ = st.Issue("i1")
		if issue.DeliveryMRState != test.want || issue.Completed() != test.done {
			t.Fatalf("%v: %s %s", test, issue.DeliveryMRState, issue.Status)
		}
	}
}
