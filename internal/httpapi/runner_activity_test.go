package httpapi

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"agentflow/internal/domain"
	"agentflow/internal/repo"
)

func TestRunnerActivity(t *testing.T) {
	owner := cvBNewHTTPFixture(t)
	member := owner
	member.user = domain.User{ID: 91, LoginName: "activity-member", ChineseName: "发起人甲"}
	st := owner.s
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	check(st.PutUser(member.user))
	check(st.PutProject(domain.Project{ID: "one", Name: "共享项目", OwnerID: owner.user.ID, Members: []domain.ProjectMember{{UserID: member.user.ID, Role: "member"}}}))
	check(st.PutProject(domain.Project{ID: "two", Name: "其他项目", OwnerID: owner.user.ID}))
	check(st.PutRunner(domain.Runner{ID: "laptop", Name: "Laptop", OwnerUserID: owner.user.ID}))
	check(st.SetRunnerSharedProjects("laptop", owner.user.ID, []string{"one"}))
	for _, project := range []string{"one", "two"} {
		check(st.PutRun(domain.Run{ID: "run-" + project, Status: "running", ExecutionContext: domain.TelemetryContext{ProjectID: project, TriggerUserID: member.user.ID, ResponsibleUserID: owner.user.ID}}))
		check(st.PutRunnerTask(domain.RunnerTask{ID: "task-" + project, RunID: "run-" + project, NodeID: "review", RunnerID: "laptop", Status: "running", Provider: "codex", Prompt: "SECRET", Invocation: &domain.RunnerInvocation{CredentialSource: "local", Executor: domain.ExecutorDefinition{Model: "requested"}, CodeBuddyAPIKey: "SECRET"}}))
	}
	check(st.PutRun(domain.Run{ID: "personal", Kind: domain.RunKindWorkspace, ExecutionContext: domain.TelemetryContext{ResponsibleUserID: member.user.ID}}))
	check(st.PutRunnerTask(domain.RunnerTask{ID: "private", RunID: "personal", RunnerID: "laptop", Provider: "terminal"}))
	check(st.PutRunnerTask(domain.RunnerTask{ID: "other-machine", RunID: "run-one", RunnerID: "other", Provider: "terminal"}))
	_, err := st.AppendRunnerTaskEvents("task-one", []domain.RunnerTaskEvent{
		{Seq: 1, Type: "observation", Data: `{"id":"a","name":"usage.update","sessionId":"s","usage":{"inputTokens":10}}`},
		{Seq: 2, Type: "observation", Data: `{"id":"b","name":"usage.final","sessionId":"s","model":"actual","usage":{"inputTokens":11,"outputTokens":2},"message":"SECRET"}`},
		{Seq: 3, Type: "stdout", Data: "SECRET"},
		{Seq: 4, Type: "observation", Data: `{"id":"b","name":"usage.final","sessionId":"s","usage":{"inputTokens":999}}`},
	})
	check(err)
	_, err = st.AppendRunnerTaskEvents("task-two", []domain.RunnerTaskEvent{
		{Seq: 1, Type: "observation", Data: `{"name":"usage.final","attributes":{"usageReported":false},"usage":{"inputTokens":0}}`},
	})
	check(err)
	const url = "/api/runners/laptop/activity"
	get := func(f cvBHTTPFixture, query string, code int) ([]repo.RunnerActivity, bool) {
		t.Helper()
		rec := cvBRequest(t, f, "GET", url+query, nil, true)
		if rec.Code != code || strings.Contains(rec.Body.String(), "SECRET") {
			t.Fatalf("unexpected response %d %s", rec.Code, rec.Body)
		}
		var page struct {
			Items   []repo.RunnerActivity
			HasMore bool
		}
		check(json.Unmarshal(rec.Body.Bytes(), &page))
		return page.Items, page.HasMore
	}
	get(member, "", 403)
	get(member, "?projectId=two", 403)
	get(owner, "?view=bad", 400)
	get(owner, "?page=0", 400)
	items, _ := get(member, "?projectId=one", 200)
	if len(items) != 1 || items[0].ID != "task-one" || items[0].ProjectName != "共享项目" || items[0].Initiator != "发起人甲" || items[0].CredentialSource != "local" || items[0].RequestedModel != "requested" || items[0].Model != "actual" || items[0].Tokens == nil || *items[0].Tokens != 13 {
		t.Fatalf("shared activity: %+v", items)
	}
	items, _ = get(owner, "", 200)
	if len(items) != 2 {
		t.Fatalf("owner activity: %+v", items)
	}
	for _, item := range items {
		if item.ID == "task-two" && (item.Tokens != nil || item.Model != "" || item.RequestedModel != "requested") {
			t.Fatalf("unreported tokens or model presented as actual: %+v", item)
		}
	}
	for i := 0; i < 13; i++ {
		check(st.PutRunnerTask(domain.RunnerTask{ID: fmt.Sprintf("history-%02d", i), RunnerID: "laptop", RunID: "run-one", Provider: "terminal", Status: []string{"success", "failed", "canceled"}[i%3], CreatedAt: time.Unix(100, 0)}))
	}
	items, more := get(member, "?projectId=one&view=history", 200)
	if !more || len(items) != 12 || items[0].ID != "history-12" || items[0].Tokens != nil {
		t.Fatalf("first page: %+v", items)
	}
	items, more = get(member, "?projectId=one&view=history&page=2", 200)
	if more || len(items) != 1 || items[0].ID != "history-00" {
		t.Fatalf("last page: %+v", items)
	}
	check(st.SetRunnerSharedProjects("laptop", owner.user.ID, nil))
	get(member, "?projectId=one", 403)
}

func TestRunnerActivityUntargetedTasks(t *testing.T) {
	f := cvBNewHTTPFixture(t)
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	_, err := f.s.GrantPlatformAdmin(f.user.LoginName)
	check(err)
	for _, id := range []string{"first", "last"} {
		check(f.s.PutRunner(domain.Runner{ID: id, Name: id, OwnerUserID: f.user.ID}))
	}
	check(f.s.PutRunnerTask(domain.RunnerTask{ID: "auto", Provider: "codex", TriggerUserID: f.user.ID, MaxAttempts: 2}))
	now := time.Now().UTC()
	claim := func(id string) {
		t.Helper()
		_, found, err := f.s.ClaimRunnerTask(id, []string{"codex"}, now, time.Minute)
		check(err)
		if !found {
			t.Fatalf("no task for %s", id)
		}
	}
	assertPage := func(id, view string, size int) {
		t.Helper()
		rec := cvBRequest(t, f, "GET", "/api/runners/"+id+"/activity?view="+view, nil, true)
		var page struct{ Items []repo.RunnerActivity }
		check(json.Unmarshal(rec.Body.Bytes(), &page))
		if rec.Code != 200 || len(page.Items) != size || (size > 0 && (page.Items[0].Initiator == "" || page.Items[0].RunID != "")) {
			t.Fatalf("%s %s: %s", id, view, rec.Body)
		}
	}
	claim("first")
	assertPage("first", "current", 1)
	now = now.Add(2 * time.Minute)
	_, err = f.s.ExpireRunnerTasks(now)
	check(err)
	assertPage("first", "current", 0)
	claim("last")
	check(f.s.CompleteRunnerTask("auto", "last", "success", nil, "", "", nil, nil, now))
	assertPage("first", "history", 0)
	assertPage("last", "history", 1)
}
