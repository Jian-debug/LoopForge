package runner

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"strings"
	"testing"

	"agentflow/internal/domain"
	"agentflow/internal/gitwork"
	"agentflow/internal/runtime"
)

func TestCodeupHelperUsesTaskSession(t *testing.T) {
	const link = "https://codeup.aliyun.com/org/group/web/change/8"
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var input domain.CodeupMRRequest
		if r.Method != "POST" || r.URL.Path != "/runners/tasks/rt-test/codeup-mr" || r.Header.Get("Authorization") != "Bearer session" ||
			json.NewDecoder(r.Body).Decode(&input) != nil || input.Attempt != 2 || input.Path != "org/group/web" || input.Source != "work" || input.Target != "release" || len(input.Description) != 5000 {
			t.Error("unexpected runner request")
			w.WriteHeader(400)
			return
		}
		if input.Title == "deny" {
			http.Error(w, "denied by platform", 403)
			return
		}
		json.NewEncoder(w).Encode(map[string]string{"url": link})
	}))
	defer s.Close()
	d := Daemon{client: NewClient(s.URL)}
	d.client.SetSession("session")
	task := domain.RunnerTask{ID: "rt-test", Attempt: 2, Invocation: &domain.RunnerInvocation{GitHTTPCredentials: map[string]domain.GitHTTPExecutionCredential{
		domain.CodeupHost: {GitHTTPCredential: domain.GitHTTPCredential{Host: domain.CodeupHost, Platform: domain.GitPlatformCodeup}, Token: "unused-codeup-token"},
	}}}
	if d.taskGitCredentials(task).CodeupMR != nil {
		t.Fatal("old platform must keep its local client")
	}
	task.Invocation.PlatformCodeupMR = true
	workspace := t.TempDir()
	env, closeRelay, err := runtime.RunGitEnvironment(context.Background(), nil, workspace, d.taskGitCredentials(task))
	if err != nil {
		t.Fatal(err)
	}
	defer closeRelay()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	for _, title := range []string{"Fix", "deny"} {
		cmd := exec.Command(exe, "codeup-mr", "org/group/web", "work", "release", title, strings.Repeat("x", 5000))
		cmd.Dir = workspace
		cmd.Env = gitwork.WithEnvValue(os.Environ(), runtime.SessionGatewayEnv, env[runtime.SessionGatewayEnv])
		out, err := cmd.CombinedOutput()
		if title == "Fix" && (err != nil || strings.TrimSpace(string(out)) != link) {
			t.Fatal(err, string(out))
		}
		if title == "deny" && (err == nil || !strings.Contains(string(out), "denied by platform")) {
			t.Fatal(err, string(out))
		}
	}
}
