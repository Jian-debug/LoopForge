package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"

	"agentflow/internal/application"
	"agentflow/internal/domain"
	"agentflow/internal/mcpserver"
)

type draftWriteProbe struct {
	calls  int
	status int
	during func()
}

func (p *draftWriteProbe) Invoke(context.Context, application.Operation, mcpserver.ToolInput) (mcpserver.InvokeResult, error) {
	p.calls++
	p.during()
	if p.status != 0 {
		return mcpserver.InvokeResult{Status: p.status}, nil
	}
	return mcpserver.InvokeResult{Status: 200, Body: []byte(`{"id":"created"}`)}, nil
}

func TestDraftReplayAfterLostResponse(t *testing.T) {
	h, u := workbenchFixture(t)
	const id = "lost-reply"
	const content = `{"drafts":[{"tool":"issues_save","query":{"view":"full"},"body":{"title":"once"}}]}`
	if err := h.repo.PutAssistantSession(u.ID, domain.AssistantSession{ID: id, Messages: []domain.AssistantMessage{{Role: "assistant", Content: content}}}); err != nil {
		t.Fatal(err)
	}
	probe := &draftWriteProbe{}
	call := func(title string) (mcpserver.InvokeResult, error) {
		c, _ := workbenchContext(u, "POST", "/mcp", &bytes.Buffer{})
		c.Request.Header.Set(chatSessionHeader, id)
		invoker := confirmedDraftInvoker{h, c, "0:0:" + strings.Repeat("a", 64), probe}
		return invoker.Invoke(c.Request.Context(), application.Operation{Name: "issues_save", Method: "PUT", Path: "/api/issues"}, mcpserver.ToolInput{Query: map[string]string{"view": "full"}, Body: map[string]any{"title": title}})
	}
	probe.during = func() {
		if probe.calls > 1 {
			t.Fatal("duplicate execution")
		}
		if _, err := call("once"); err == nil {
			t.Fatal("accepted concurrent confirm")
		}
		s, _ := h.repo.AssistantSession(u.ID, id)
		s.Messages = append(s.Messages, domain.AssistantMessage{Role: "user", Content: "keep"})
		if err := h.repo.PutAssistantSession(u.ID, s); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := call("once"); err != nil {
		t.Fatal(err)
	} // discard the first response
	replay, err := call("once")
	if err != nil || string(replay.Body) != `{"id":"created"}` || probe.calls != 1 {
		t.Fatalf("replay: %s, %v, writes=%d", replay.Body, err, probe.calls)
	}
	if _, err := call("changed"); err == nil {
		t.Fatal("replayed different arguments")
	}
	s, _ := h.repo.AssistantSession(u.ID, id)
	if len(s.Messages) != 2 || s.Messages[1].Content != "keep" || !strings.Contains(s.Messages[0].Content, `"saved":true`) {
		t.Fatal("lost message or receipt")
	}
}

// Simulate the two possible crash boundaries. Recovery requires independent
// verification and must not turn a tracker timeout into a second creation.
func TestDraftExecutionReconciliation(t *testing.T) {
	h, u := workbenchFixture(t)
	const id = "interrupted"
	const key = "0:0:"
	const content = `{"drafts":[{"tool":"issues_save","body":{"syncTarget":"tapd","title":"once"}}]}`
	if err := h.repo.PutAssistantSession(u.ID, domain.AssistantSession{ID: id, Messages: []domain.AssistantMessage{{Role: "assistant", Content: content}}}); err != nil {
		t.Fatal(err)
	}
	probe := &draftWriteProbe{status: 400}
	call := func() (mcpserver.InvokeResult, error) {
		c, _ := workbenchContext(u, "POST", "/mcp", &bytes.Buffer{})
		c.Request.Header.Set(chatSessionHeader, id)
		invoker := confirmedDraftInvoker{h, c, key + strings.Repeat("b", 64), probe}
		return invoker.Invoke(c.Request.Context(), application.Operation{Name: "issues_save", Method: "PUT", Path: "/api/issues"}, mcpserver.ToolInput{Body: map[string]any{"title": "once", "syncTarget": "tapd"}})
	}
	claim := func() string {
		s, _ := h.repo.AssistantSession(u.ID, id)
		var reply struct {
			Drafts []struct{ ExecutionPending string }
		}
		if err := json.Unmarshal([]byte(s.Messages[0].Content), &reply); err != nil {
			t.Fatal(err)
		}
		return reply.Drafts[0].ExecutionPending
	}
	// Interrupt just after claiming and before any business effect.
	probe.during = func() { panic("interrupted") }
	func() {
		defer func() {
			if recover() != "interrupted" {
				t.Fatal("expected interruption")
			}
		}()
		call()
	}()
	first := claim()
	if _, err := call(); err == nil {
		t.Fatal("unverified retry")
	}
	if info, err := h.repo.ReconcileDraft(id, 0, 0, "", "", nil); err != nil || !strings.Contains(info, first) {
		t.Fatalf("inspect: %s %v", info, err)
	}
	if _, err := h.repo.ReconcileDraft(id, 0, 0, first, "not-executed", nil); err != nil {
		t.Fatal(err)
	}
	// The tracker commits but the API receives an error and responds 400.
	created := 0
	probe.during = func() { created++ }
	if res, err := call(); err != nil || res.Status != 400 {
		t.Fatal(res, err)
	}
	second := claim()
	if _, err := h.repo.ReconcileDraft(id, 0, 0, first, "not-executed", nil); err == nil {
		t.Fatal("stale claim released a new attempt")
	}
	if _, err := call(); err == nil || created != 1 {
		t.Fatal("duplicated tracker issue")
	}
	if _, err := h.repo.ReconcileDraft(id, 0, 0, second, "committed", json.RawMessage(`{"id":"tracker-1"}`)); err != nil {
		t.Fatal(err)
	}
	replay, err := call()
	if err != nil || created != 1 || string(replay.Body) != `{"id":"tracker-1"}` {
		t.Fatal("committed receipt was not replayed")
	}
}

func TestDraftRetryAfterIssueValidationRejection(t *testing.T) {
	f := cvBNewHTTPFixture(t)
	const id = "retry-missing-project"
	const body = `{"projectId":"restored","title":"Create just once"}`
	const content = `{"drafts":[{"tool":"issues_save","body":` + body + `}]}`
	if err := f.s.PutAssistantSession(f.user.ID, domain.AssistantSession{ID: id, Messages: []domain.AssistantMessage{{Role: "assistant", Content: content}}}); err != nil {
		t.Fatal(err)
	}
	call := func(wantError bool) {
		req := authedRequest(t, httptest.NewRequest("POST", "/mcp", strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"issues_save","arguments":{"body":`+body+`}}}`)), f.user)
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set(chatSessionHeader, id)
		req.Header.Set("X-AgentFlow-Draft", "0:0:"+strings.Repeat("b", 64))
		w := httptest.NewRecorder()
		f.h.ServeHTTP(w, req)
		var res struct{ Result *struct{ IsError bool } }
		if json.Unmarshal(w.Body.Bytes(), &res) != nil || res.Result == nil || res.Result.IsError != wantError {
			t.Fatalf("unexpected MCP response %d: %s", w.Code, w.Body.String())
		}
		if wantError && !strings.Contains(w.Body.String(), "project not found") {
			t.Fatalf("not a project validation failure: %s", w.Body.String())
		}
	}
	call(true)
	stored, _ := f.s.AssistantSession(f.user.ID, id)
	if strings.Contains(stored.Messages[0].Content, "executionPending") {
		t.Fatal("validation locked the draft")
	}
	if err := f.s.PutProject(domain.Project{ID: "restored", Name: "Restored", OwnerID: f.user.ID}); err != nil {
		t.Fatal(err)
	}
	call(false)
	call(false)
	if got := len(f.s.ProjectIssues("restored")); got != 1 {
		t.Fatalf("created %d issues", got)
	}
}
