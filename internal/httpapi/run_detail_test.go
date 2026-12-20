package httpapi

import (
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"agentflow/internal/domain"
	"agentflow/internal/engine"
	"agentflow/internal/repo"
	"agentflow/internal/runtime"
	"agentflow/internal/tracker"
)

func TestRunCancellationAudit(t *testing.T) {
	s, err := repo.OpenTest()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Close)
	h := New(s, engine.New(s, runtime.NewManager(t.TempDir())), tracker.NewService(), "", "")
	user := domain.User{ID: 73, LoginName: "operator"}
	if err := s.PutUser(user); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ id, status, node, source, phase, reason string }{
		{"just-admitted", "running", "pending", "mcp", "before_start", "基线过期"},
		{"executing", "running", "running", "api", "during_execution", "停止 取消 测试"},
		{"approval", "waiting", "waiting_approval", "web", "waiting", ""},
	} {
		t.Run(tc.id, func(t *testing.T) {
			now := time.Now().UTC()
			run := domain.Run{ID: tc.id, WorkflowID: "wf", Status: tc.status, CreatedAt: now,
				ExecutionContext: domain.TelemetryContext{Language: "en", ResponsibleUserID: 52},
				Nodes:            map[string]*domain.NodeRun{"probe": {NodeID: "probe", Status: tc.node}},
				Events:           []domain.RunEvent{{ID: "start", Type: "run.started", RunID: tc.id, Timestamp: now}}}
			if err := s.PutRun(run); err != nil {
				t.Fatal(err)
			}
			path := "/api/runs/" + tc.id
			body := fmt.Sprintf(`{"reason":%q,"actor":"forged","source":"system"}`, tc.reason)
			target := path + "/cancel"
			if tc.source == "mcp" {
				target = "/mcp"
				body = fmt.Sprintf(`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"runs_cancel","arguments":{"path":{"id":%q},"body":{"reason":%q}}}}`, tc.id, tc.reason)
			}
			var handler http.Handler = h
			if tc.source == "web" {
				body = ""
				handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					r.Header.Set("Origin", "http://"+r.Host)
					h.ServeHTTP(w, r)
				})
			}
			if tc.source == "api" {
				invalid := doJSONAsUser(t, h, user, http.MethodPost, target, fmt.Sprintf(`{"reason":%q}`, strings.Repeat("字", 501)))
				if invalid.Code != http.StatusBadRequest {
					t.Fatal(invalid.Code)
				}
			}
			rec := doJSONAsUser(t, handler, user, http.MethodPost, target, body)
			if rec.Code != http.StatusOK {
				t.Fatal(rec.Body.String())
			}
			detail := requestEmptyJSON[domain.Run](t, h, http.MethodGet, path, http.StatusOK)
			full, _ := s.RunState(tc.id)
			stream, _ := s.RunStreamView(tc.id)
			for _, v := range []domain.Run{detail, publicLiveRun(full), publicLiveRun(stream)} {
				if v.Status != "cancelled" || len(v.Events) != 1 || v.Events[0].Type != domain.RunEventCancelRequested || v.Events[0].Timestamp.Before(now.Truncate(time.Millisecond)) {
					t.Fatalf("status=%s events=%+v", v.Status, v.Events)
				}
				a := v.Events[0].Cancellation
				if a == nil || a.ActorID != user.ID || a.Actor != "operator" || a.Source != tc.source || a.Stage != tc.phase || a.Reason != tc.reason {
					t.Fatalf("unexpected audit: %+v", a)
				}
			}
		})
	}
}

func TestRunDetailAndPublicLiveIncludeAutoAssignFailure(t *testing.T) {
	s, err := repo.OpenTest()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Close)
	h := New(s, engine.New(s, runtime.NewManager(t.TempDir())), tracker.NewService(), "", "")
	now := time.Now().UTC()
	for _, scenario := range []struct {
		name              string
		autoSelectSandbox bool
		executionMode     string
	}{
		{name: "fixed-sandbox"},
		{name: "automatic-sandbox", autoSelectSandbox: true},
		{name: "already-bound", autoSelectSandbox: true, executionMode: domain.ExecutionModeCloud},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			run := domain.Run{
				ID: scenario.name, WorkflowID: "wf", Status: "failed", CreatedAt: now,
				ExecutionContext: domain.TelemetryContext{
					ProjectID: "platform", ExecutionPool: domain.ExecutionPoolProjectAuto, ExecutionMode: scenario.executionMode,
				},
				WorkflowSnapshot: domain.WorkflowDefinition{
					ID: "wf", AutoSelectSandbox: scenario.autoSelectSandbox,
					Nodes: []domain.WorkflowNode{{ID: "work", Type: "script"}},
				},
				Nodes: map[string]*domain.NodeRun{"work": {NodeID: "work", Status: "pending"}},
			}
			var want []domain.RunEvent
			if scenario.autoSelectSandbox {
				selected := domain.RunEvent{ID: "sandbox", RunID: run.ID, Type: domain.RunEventSandboxSelected, Message: "已选择沙箱", Timestamp: now}
				run.Events = append(run.Events, selected)
				want = append(want, selected)
			}
			run.Events = append(run.Events, domain.RunEvent{
				ID: "first-failure", RunID: run.ID, Type: domain.RunEventFailed, Message: "上次自动分配失败", Timestamp: now,
			})
			// Published snapshots may contain more events than the detail history cap.
			for i := range 80 {
				run.Events = append(run.Events, domain.RunEvent{ID: "queued-" + strconv.Itoa(i), RunID: run.ID, Type: "run.queued", Timestamp: now})
			}
			failed := domain.RunEvent{
				ID: "latest-failure", RunID: run.ID, Type: domain.RunEventFailed, Timestamp: now,
				Message: "兼容的项目执行机器已离线超过 2 分钟，请启动执行机器后重试",
			}
			run.Events = append(run.Events, failed)
			if scenario.executionMode == "" {
				want = append(want, failed)
			}
			if err := s.PutRun(run); err != nil {
				t.Fatal(err)
			}

			detail := requestEmptyJSON[domain.Run](t, h, http.MethodGet, "/api/runs/"+run.ID, http.StatusOK)
			if !slices.Equal(detail.Events, want) {
				t.Fatalf("GET events = %+v, want %+v", detail.Events, want)
			}
			stream, ok := s.RunStreamView(run.ID)
			if !ok {
				t.Fatal("run stream view is unavailable")
			}
			if live := publicLiveRun(stream); !slices.Equal(live.Events, want) {
				t.Fatalf("initial SSE events = %+v, want %+v", live.Events, want)
			}
			full, ok := s.RunState(run.ID)
			if !ok {
				t.Fatal("full run state is unavailable")
			}
			if live := publicLiveRun(full); !slices.Equal(live.Events, want) {
				t.Fatalf("published SSE events = %+v, want %+v", live.Events, want)
			}
		})
	}
}
