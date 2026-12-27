package httpapi

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"regexp"
	"strconv"

	"agentflow/internal/application"
	"agentflow/internal/mcpserver"

	"github.com/gin-gonic/gin"
)

// The session plus message and draft positions identify the slot. Never trust
// the client digest alone: compare the actual tool and arguments on every read.
var confirmedDraftKey = regexp.MustCompile(`^([0-9]+):([0-9]+):[a-f0-9]{64}$`)

// Only a local business handler can attest to a pre-write rejection.
// HTTP status, error text and upstream response headers are not evidence.
type draftValidationKey struct{}

type confirmedDraftInvoker struct {
	h    *assistantHandlers
	c    *gin.Context
	key  string
	next mcpserver.Invoker
}

func (i *confirmedDraftInvoker) Invoke(ctx context.Context, op application.Operation, input mcpserver.ToolInput) (mcpserver.InvokeResult, error) {
	var empty mcpserver.InvokeResult
	parts := confirmedDraftKey.FindStringSubmatch(i.key)
	id := i.c.GetHeader(chatSessionHeader)
	user, ok := i.h.requestUser(i.c.Request, true)
	if !ok || id == "" || parts == nil || op.ReadOnly {
		return empty, errors.New("无效的草稿确认")
	}
	owner, shared, err := i.h.conversationScope(i.c, id, "", "", user.ID)
	if err != nil {
		return empty, err
	}
	mi, _ := strconv.Atoi(parts[1])
	di, _ := strconv.Atoi(parts[2])
	conflict := errors.New("草稿已变更或正在执行，请刷新会话核对结果")
	claim := i.key + ":" + rand.Text()
	var result mcpserver.InvokeResult
	var rejectedBeforeWrite bool
	// Claim before invoking. On a concurrent transcript edit, retry only
	// the receipt write against the latest version, never the side effect.
	for attempt := 0; attempt < 4; attempt++ {
		session, err := loadAssistantConversation(i.h.repo, owner, id)
		if err != nil || mi >= len(session.Messages) || session.Messages[mi].Role != "assistant" {
			return empty, conflict
		}
		var content map[string]any
		decoder := json.NewDecoder(bytes.NewBufferString(session.Messages[mi].Content))
		decoder.UseNumber()
		if decoder.Decode(&content) != nil {
			return empty, conflict
		}
		drafts, _ := content["drafts"].([]any)
		if di >= len(drafts) {
			return empty, conflict
		}
		draft, _ := drafts[di].(map[string]any)
		if draft["tool"] != op.Name || draft["auto"] == true || (draft["proposal"] != nil || draft["decision"] != nil) && draft["decision"] != "accepted" {
			return empty, conflict
		}
		args := map[string]any{}
		for _, k := range []string{"body", "query", "path"} {
			if draft[k] != nil {
				args[k] = draft[k]
			}
		}
		// Decode through the same typed input as MCP. Object key order and
		// empty path/query wrappers do not change the operation.
		raw, _ := json.Marshal(mcpserver.NormalizeToolArguments(op, args))
		var expected mcpserver.ToolInput
		dec := json.NewDecoder(bytes.NewReader(raw))
		dec.UseNumber()
		if dec.Decode(&expected) != nil || jsonObject(input) != jsonObject(expected) {
			return empty, conflict
		}
		if draft["saved"] == true {
			body, _ := json.Marshal(draft["savedResult"])
			return mcpserver.InvokeResult{Status: 200, ContentType: "application/json", Body: body}, nil
		}
		if attempt == 0 {
			if draft["executionPending"] != nil {
				return empty, conflict
			}
			draft["executionPending"] = claim
		} else {
			if draft["executionPending"] != claim {
				return empty, conflict
			}
			delete(draft, "executionPending")
			if !rejectedBeforeWrite {
				draft["saved"] = true
				draft["savedResult"] = nil
				if json.Valid(result.Body) {
					draft["savedResult"] = json.RawMessage(result.Body)
				}
			}
		}
		next := session
		next.TitleEdited = false
		next.Messages = append([]assistantMessage(nil), session.Messages...)
		next.Messages[mi].Content = jsonObject(content)
		if shared {
			err = i.h.repo.PutSharedAssistantReceipt(owner, next, session)
		} else {
			err = i.h.repo.PutAssistantSessionIfUnchanged(owner, next, session)
		}
		if attempt != 0 {
			if err == nil {
				return result, nil
			}
			continue
		}
		if err != nil {
			return empty, conflict
		}
		if op.Name == "issues_save" {
			ctx = context.WithValue(ctx, draftValidationKey{}, &rejectedBeforeWrite)
		}
		result, err = i.next.Invoke(ctx, op, input)
		// Even HTTP 400 can follow a committed tracker write (e.g. the
		// upstream response was lost). Only a verified outcome may release
		// the claim. See loopforge-draft-reconcile for offline recovery.
		if err != nil || (!rejectedBeforeWrite && (result.Status < 200 || result.Status >= 300)) {
			return result, err
		}
	}
	// The Host can still persist the receipt through its normal retry ledger.
	return result, nil
}
