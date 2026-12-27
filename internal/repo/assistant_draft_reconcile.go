package repo

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"agentflow/internal/domain"
)

// ReconcileDraft is an offline operator action. Never expire an uncertain
// operation based on elapsed time: the tracker may already have committed it.
// With no outcome it only reads the current attempt and tool name.
func (r *AssistantRepo) ReconcileDraft(id string, mi, di int, claim, outcome string, receipt json.RawMessage) (string, error) {
	meta, ok := r.AssistantSessionMetadata(id)
	if !ok || meta.ID != id {
		return "", errors.New("session not found")
	}
	current, ok := r.AssistantSession(meta.UserID, id)
	if !ok || mi < 0 || mi >= len(current.Messages) || current.Messages[mi].Role != "assistant" {
		return "", errors.New("assistant message not found")
	}
	var content map[string]any
	decoder := json.NewDecoder(strings.NewReader(current.Messages[mi].Content))
	decoder.UseNumber()
	if err := decoder.Decode(&content); err != nil {
		return "", err
	}
	drafts, _ := content["drafts"].([]any)
	if di < 0 || di >= len(drafts) {
		return "", errors.New("draft not found")
	}
	draft, _ := drafts[di].(map[string]any)
	pending, _ := draft["executionPending"].(string)
	if draft["saved"] == true || !strings.HasPrefix(pending, fmt.Sprintf("%d:%d:", mi, di)) {
		return "", errors.New("no matching pending operation")
	}
	if outcome == "" {
		return fmt.Sprintf("tool=%q claim=%q", draft["tool"], pending), nil
	}
	if pending != claim {
		return "", errors.New("attempt changed")
	}
	switch outcome {
	case "not-executed":
		if len(receipt) != 0 {
			return "", errors.New("unexpected receipt")
		}
	case "committed":
		if !json.Valid(receipt) {
			return "", errors.New("verified JSON receipt required")
		}
		draft["saved"] = true
		draft["savedResult"] = receipt
	default:
		return "", errors.New("expected not-executed or committed")
	}
	delete(draft, "executionPending")
	data, err := json.Marshal(content)
	if err != nil {
		return "", err
	}
	next := current
	next.Messages = append([]domain.AssistantMessage(nil), current.Messages...)
	next.Messages[mi].Content = string(data)
	if err := r.PutAssistantSessionIfUnchanged(meta.UserID, next, current); err != nil {
		return "", err
	}
	return outcome, nil
}
