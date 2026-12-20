package codeup

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	"agentflow/internal/domain"
)

func TestCodeupMergeReviewed(t *testing.T) {
	baseSHA, head := strings.Repeat("a", 40), strings.Repeat("b", 40)
	proof := domain.CodeupGateProof{Project: domain.MRProjectCodeup + "org/repo", Source: "work", Target: "main", Tip: head, IID: 4}
	for _, tc := range []string{"ok", "already", "fork", "target", "blocked", "comments", "conflict", "draft", "no-ff", "patch", "base", "work", "cancel", "wrong-result", "post-check"} {
		t.Run(tc, func(t *testing.T) {
			posts := 0
			m := map[string]any{"localId": 4, "sourceProjectId": 9, "targetProjectId": 9, "sourceBranch": "work", "targetBranch": "main", "status": "TO_BE_MERGED", "allRequirementsPass": true, "conflictCheckStatus": "NO_CONFLICT", "supportMergeFastForwardOnly": true, "unResolvedCommentCount": 0}
			switch tc {
			case "fork":
				m["sourceProjectId"] = 8
			case "target":
				m["targetBranch"] = "other"
			case "blocked":
				m["allRequirementsPass"] = false
			case "comments":
				m["unResolvedCommentCount"] = 1
			case "conflict":
				m["conflictCheckStatus"] = "CHECKING"
			case "draft":
				m["status"] = "UNDER_DEV"
			case "no-ff":
				m["supportMergeFastForwardOnly"] = false
			case "already":
				m["status"] = "MERGED"
				m["mergedRevision"] = head
			}
			client, err := New(&http.Client{Transport: transport(func(r *http.Request) (*http.Response, error) {
				path := r.URL.Path
				var data any
				switch {
				case strings.HasSuffix(path, "/changeRequests/4/merge"):
					posts++
					var body map[string]any
					if r.Method != "POST" || json.NewDecoder(r.Body).Decode(&body) != nil || body["mergeType"] != "ff-only" || body["removeSourceBranch"] != false {
						t.Fatal("wrong merge request")
					}
					m["status"] = "MERGED"
					m["mergedRevision"] = head
					if tc == "wrong-result" {
						m["mergedRevision"] = baseSHA
					}
					data = m
				case strings.HasSuffix(path, "/changeRequests/4"):
					data = m
				case strings.HasSuffix(path, "/diffs/patches"):
					tip := head
					if tc == "patch" {
						tip = baseSHA
					}
					data = []map[string]any{{"relatedMergeItemType": "MERGE_SOURCE", "versionNo": 1, "commitId": tip}, {"relatedMergeItemType": "MERGE_TARGET", "versionNo": 1, "commitId": baseSHA}}
				case strings.HasSuffix(path, "/branches/main"):
					tip := baseSHA
					if tc == "base" || tc == "already" || posts > 0 && tc != "post-check" {
						tip = head
					}
					data = map[string]any{"name": "main", "commit": map[string]string{"id": tip}}
				case strings.HasSuffix(path, "/branches/work"):
					tip := head
					if tc == "work" {
						tip = baseSHA
					}
					data = map[string]any{"name": "work", "commit": map[string]string{"id": tip}}
				case strings.HasSuffix(path, "/repositories/org/repo"):
					data = map[string]int{"id": 9}
				default:
					t.Fatalf("unexpected request %s", path)
				}
				b, _ := json.Marshal(data)
				return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(string(b)))}, nil
			})}, domain.GitHTTPCredentialSecret{GitHTTPCredential: domain.GitHTTPCredential{Host: domain.CodeupHost, Platform: "codeup"}, Token: "fake"}, "org/repo")
			if err != nil {
				t.Fatal(err)
			}
			err = client.MergeReviewed(context.Background(), proof, baseSHA, func() bool { return tc != "cancel" })
			wantPosts := 0
			if tc == "ok" || tc == "wrong-result" || tc == "post-check" {
				wantPosts = 1
			}
			if (err == nil) != (tc == "ok" || tc == "already") || posts != wantPosts {
				t.Fatalf("posts=%d err=%v", posts, err)
			}
		})
	}
}
