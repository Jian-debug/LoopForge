package httpapi

import (
	"bytes"
	"context"
	"strings"
	"testing"

	"agentflow/internal/application"
	"agentflow/internal/domain"
	"agentflow/internal/mcpserver"
)

type draftWriteProbe struct {
	calls  int
	during func()
}

func (p *draftWriteProbe) Invoke(context.Context, application.Operation, mcpserver.ToolInput) (mcpserver.InvokeResult, error) {
	p.calls++
	p.during()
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
