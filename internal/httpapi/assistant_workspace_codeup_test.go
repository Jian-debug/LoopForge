package httpapi

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"agentflow/internal/domain"
	"agentflow/internal/engine"
	"agentflow/internal/gitegress"
	"agentflow/internal/runtime"
)

const codeupTestURL = "https://codeup.aliyun.com/org/group/web.git"

func codeupTestClient(t *testing.T, head string, posts *int) *http.Client {
	return &http.Client{Transport: gitTokenTestTransport(func(r *http.Request) (*http.Response, error) {
		if r.Header.Get("x-yunxiao-token") != "mock-access" || r.URL.Host != "openapi-rdc.aliyuncs.com" {
			t.Fatal("unexpected host or credential")
		}
		body := ""
		const item = `{"localId":8,"sourceProjectId":1,"targetProjectId":1,"sourceBranch":"work","targetBranch":"release","status":"UNDER_REVIEW"}`
		switch {
		case strings.HasSuffix(r.URL.Path, "/changeRequests/8") && r.Method == "GET":
			body = strings.Replace(item, "UNDER_REVIEW", "MERGED", 1)
		case strings.HasSuffix(r.URL.Path, "/branches/work"):
			body = fmt.Sprintf(`{"name":"work","commit":{"id":%q}}`, head)
		case strings.HasSuffix(r.URL.Path, "/org/group/web"):
			body = `{"id":1}`
		case strings.HasSuffix(r.URL.Path, "/changeRequests") && r.Method == "GET":
			body = "[]"
			if *posts > 0 {
				body = "[" + item + "]"
			}
		case strings.HasSuffix(r.URL.Path, "/org/group/web/changeRequests") && r.Method == "POST":
			(*posts)++
			body = item
		default:
			t.Fatal(r.Method, r.URL)
		}
		headers := http.Header{}
		if body == "[]" {
			if r.URL.Query().Get("page") == "2" {
				t.Fatal("retried empty list")
			}
			headers.Set("X-Next-Page", "1")
			headers.Set("X-Total-Pages", "1")
		}
		return &http.Response{StatusCode: 200, Header: headers, Body: io.NopCloser(strings.NewReader(body))}, nil
	})}
}

func TestCodeupWorkspaceApprovalRegistration(t *testing.T) {
	g, s, st := conversationIssueFixture(t)
	en := engine.New(st, runtime.NewManager(t.TempDir()))
	g.deps.engine = en
	s.workspaceRunID = "ws-1"
	s.RuntimeMode = domain.AssistantModeWorkspace
	if _, ok := lookupAgentTool(g.buildCatalog(context.Background(), s), workspaceCodeupTool.Name); ok {
		t.Fatal("unexpected Codeup tool before binding a Codeup repository")
	}
	if err := st.PutRepository(domain.Repository{ID: "web-codeup", ProjectID: "p", Provider: "https", Name: "web", CloneURL: codeupTestURL, DefaultBranch: "release"}); err != nil {
		t.Fatal(err)
	}
	if err := st.SaveGitHTTPCredential(s.UserID, "", domain.GitHTTPCredentialSecret{GitHTTPCredential: domain.GitHTTPCredential{Name: "Codeup", Host: domain.CodeupHost, Platform: "codeup"}, Token: "mock-access"}); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(en.RunWorkspace("ws-1"), "web")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	git := func(args ...string) string {
		out, err := exec.Command("git", append([]string{"-C", dir, "-c", "user.name=test", "-c", "user.email=test@example.org"}, args...)...).CombinedOutput()
		if err != nil {
			t.Fatal(err, string(out))
		}
		return strings.TrimSpace(string(out))
	}
	git("init", "-q")
	git("commit", "--allow-empty", "-qm", "test")
	git("remote", "add", "origin", codeupTestURL)
	posts := 0
	head := "wrong"
	old := gitHostClient
	t.Cleanup(func() { gitHostClient = old })
	gitHostClient = func(gitegress.HTTPSHostLookup) *http.Client { return codeupTestClient(t, head, &posts) }
	ctx := context.Background()
	run, _ := st.Run("ws-1")
	run.Repositories = nil
	run.Repository = domain.RepositoryContext{}
	if err := st.PutRun(run); err != nil {
		t.Fatal(err)
	}
	token, err := en.BeginConversationWorkspaceUse(run.ID)
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("AGENTFLOW_WORKSPACE_IDLE_TIMEOUT", "1ns")
	defer en.ReleaseWorkspace(run.ID)
	defer en.ReleaseConversationWorkspace(run.ID)
	defer en.EndConversationWorkspaceUse(ctx, run.ID, token)
	s.RunID, s.WorkspaceToken = run.ID, token
	args := map[string]any{"repository": codeupTestURL, "source": "work", "title": "Fix"}
	if _, ok := lookupAgentTool(g.buildCatalog(ctx, s), workspaceCodeupTool.Name); !ok {
		t.Fatal("missing workspace tool")
	}
	if _, err := g.workspaceCodeupMR(ctx, s, run, args); err == nil {
		t.Fatal("missing approval")
	}
	s.ExecMode.AutoWrite = true
	s.ExecMode.ReadOnly = true
	if _, err := g.workspaceCodeupMR(ctx, s, run, args); err == nil {
		t.Fatal("allowed read-only write")
	}
	s.ExecMode.ReadOnly = false
	if _, err := g.workspaceCodeupMR(ctx, s, run, args); err == nil || posts != 0 {
		t.Fatal("accepted unpushed head", err)
	}
	head = git("rev-parse", "HEAD")
	remote := run
	remote.ExecutionContext.ExecutionMode = domain.ExecutionModeRunner
	remote.ExecutionContext.ExecutionRunnerID = "runner-1"
	g.runnerControls = newRunnerControlHub()
	g.runnerControls.handedOver.Store(true)
	remoteHead := "different"
	g.runnerControls.successor = func(_ context.Context, runnerID string, req domain.RunnerWorkspaceRequest) (domain.RunnerWorkspaceResponse, error) {
		if runnerID != "runner-1" || req.RunID != run.ID || req.Operation != domain.RunnerWorkspaceOperationCheckouts {
			t.Fatalf("unexpected checkout request: %s %+v", runnerID, req)
		}
		payload := fmt.Sprintf(`{"checkouts":[{"remotes":[%q],"heads":[%q]}]}`, codeupTestURL, remoteHead)
		return domain.RunnerWorkspaceResponse{Payload: json.RawMessage(payload)}, nil
	}
	if _, err := g.workspaceCodeupMR(ctx, s, remote, args); err == nil || !strings.Contains(err.Error(), "与当前工作区不匹配") || posts != 0 {
		t.Fatal("expected mismatched runner checkout", err, posts)
	}
	remoteHead = head
	if result, err := g.workspaceCodeupMR(ctx, s, remote, args); err != nil || !strings.Contains(result, "/change/8") || posts != 1 {
		t.Fatal(result, err, posts)
	}
	for i := 0; i < 2; i++ {
		result, err := g.dispatch(ctx, s, workspaceCodeupTool, args)
		if err != nil || !strings.Contains(result, "/change/8") || posts != 1 {
			t.Fatal(result, err, posts)
		}
	}
	run, _ = st.RunState("ws-1")
	issue, _ := st.Issue(run.ExecutionContext.IssueID)
	if list := issue.DeliveryMRList(); issue.Status != "in_review" || len(list) != 1 || list[0].RepositoryID != "web-codeup" || list[0].TargetBranch != "release" {
		t.Fatalf("issue %s %+v", issue.Status, list)
	}
	key := domain.MRDeliveryKey{Project: domain.MRProjectCodeup + "org/group/web", IID: 8}
	if row := st.MRDeliveryStatesMap([]domain.MRDeliveryKey{key})[key]; row.RegisteredBy != s.UserID || row.IssueID != issue.ID {
		t.Fatal(row)
	}
}

func TestCodeupRepositorySave(t *testing.T) {
	f := cvBNewHTTPFixture(t)
	for _, addr := range []string{"https://codeup.aliyun.com/org/group/web", "git clone " + codeupTestURL, "git@codeup.aliyun.com:org/group/web.git"} {
		r := cvBRequest(t, f, "POST", "/api/repositories", map[string]string{"projectId": "platform", "repoUrl": addr, "defaultBranch": "release"}, true)
		var item domain.Repository
		if r.Code != 200 || json.Unmarshal(r.Body.Bytes(), &item) != nil || item.WebURL != "https://codeup.aliyun.com/org/group/web" || item.DefaultBranch != "release" || item.DeliveryProject() != domain.MRProjectCodeup+"org/group/web" || item.Provider == "https" && item.CloneURL != codeupTestURL {
			t.Fatal(addr, r.Code, r.Body.String())
		}
	}
	for _, addr := range []string{"https://codeup.aliyun.com/org/group/web/change/8", "git@codeup.aliyun.com:org/group/web/change/8", "http://codeup.aliyun.com/org/repo.git", "https://codeup.aliyun.com/org/group/web/tree/main"} {
		if r := cvBRequest(t, f, "POST", "/api/repositories", map[string]string{"projectId": "platform", "repoUrl": addr}, true); r.Code != 400 {
			t.Fatal("bad address accepted", addr, r.Code)
		}
	}
}

func TestCodeupCredentialCheck(t *testing.T) {
	f := cvBNewHTTPFixture(t)
	endpoint := fmt.Sprintf("/api/users/%d/git-http-credentials", f.user.ID)
	input := map[string]any{"name": "Codeup", "host": "other.example.com", "platform": "codeup", "token": "mock-access"}
	if r := cvBRequest(t, f, "PUT", endpoint, input, true); r.Code != 400 {
		t.Fatal("accepted unrelated host", r.Code)
	}
	input["host"] = domain.CodeupHost
	r := cvBRequest(t, f, "PUT", endpoint, input, true)
	var creds []domain.GitHTTPCredential
	if r.Code != 200 || json.Unmarshal(r.Body.Bytes(), &creds) != nil || len(creds) != 1 {
		t.Fatal(r.Code)
	}
	old := gitHTTPVerifyClient
	t.Cleanup(func() { gitHTTPVerifyClient = old })
	posts := 0
	gitHTTPVerifyClient = func(gitegress.HTTPSHostLookup) *http.Client { return codeupTestClient(t, "", &posts) }
	endpoint += "/" + creds[0].ID + "/verify"
	r = cvBRequest(t, f, "POST", endpoint, map[string]any{"repoUrl": codeupTestURL}, true)
	var result gitTokenVerifyResult
	if r.Code != 200 || json.Unmarshal(r.Body.Bytes(), &result) != nil || !result.RepositoryReadable || !result.Valid || posts != 0 || strings.Contains(r.Body.String(), "mock-access") {
		t.Fatal(r.Code, result)
	}
}

func codeupIssueFixture(t *testing.T) (cvBHTTPFixture, *int) {
	t.Helper()
	f := cvBNewHTTPFixture(t)
	if err := f.s.PutRepository(domain.Repository{ID: "web-codeup", ProjectID: "platform", Provider: "https", Name: "web", CloneURL: codeupTestURL, WebURL: strings.TrimSuffix(codeupTestURL, ".git"), DefaultBranch: "release"}); err != nil {
		t.Fatal(err)
	}
	if err := f.s.PutIssue(domain.Issue{ID: "codeup-issue", ProjectID: "platform", RepositoryID: "web-codeup", Title: "Codeup 合并请求验收", Status: "in_progress", Source: "local"}); err != nil {
		t.Fatal(err)
	}
	if err := f.s.SaveGitHTTPCredential(f.user.ID, "", domain.GitHTTPCredentialSecret{GitHTTPCredential: domain.GitHTTPCredential{Host: domain.CodeupHost, Platform: "codeup", Name: "Codeup"}, Token: "mock-access"}); err != nil {
		t.Fatal(err)
	}
	old := gitHostClient
	t.Cleanup(func() { gitHostClient = old })
	posts := 0
	gitHostClient = func(gitegress.HTTPSHostLookup) *http.Client { return codeupTestClient(t, "abc", &posts) }
	return f, &posts
}

func TestCodeupIssueManagement(t *testing.T) {
	f, posts := codeupIssueFixture(t)
	path := "/api/issues/codeup-issue/codeup-mrs"
	input := map[string]string{"repositoryId": "web-codeup", "source": "work", "target": "release", "title": "Fix"}
	post := func(suffix string, body any, status int) domain.Issue {
		t.Helper()
		r := cvBRequest(t, f, "POST", path+suffix, body, true)
		if r.Code != status {
			t.Fatal(r.Code, r.Body.String())
		}
		var issue domain.Issue
		if status == 200 && json.Unmarshal(r.Body.Bytes(), &issue) != nil {
			t.Fatal("invalid issue")
		}
		return issue
	}
	if r := cvBRequest(t, f, "POST", path, input, false); r.Code != 401 && r.Code != 403 {
		t.Fatal("unauthenticated create", r.Code)
	}
	input["repositoryId"] = "wrong"
	post("", input, 400)
	input["repositoryId"] = "web-codeup"
	input["target"] = "unconfirmed"
	post("", input, 409)
	input["target"] = "release"
	if *posts != 0 {
		t.Fatal("unexpected remote write")
	}
	for range 2 {
		v := post("", input, 200)
		if *posts != 1 || v.Status != "in_review" || v.DeliveryMRState != "opened" || len(v.DeliveryMRList()) != 1 || v.DeliveryMRList()[0].SourceBranch != "work" {
			t.Fatal(*posts, v.Status, v.DeliveryMRState)
		}
	}
	post("/refresh", map[string]string{"url": "https://codeup.aliyun.com/org/group/web/change/9"}, 400)
	v := post("/refresh", map[string]string{"url": "https://codeup.aliyun.com/org/group/web/change/8"}, 200)
	if v.Status != "done" || !v.DeliveryLocked() || v.DeliveryMRState != "merged" {
		t.Fatal(v.Status, v.DeliveryMRState)
	}
	post("", input, 409)
}
