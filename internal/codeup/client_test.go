package codeup

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"

	"agentflow/internal/domain"
)

type transport func(*http.Request) (*http.Response, error)

func (f transport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestCreateReuseAndRead(t *testing.T) {
	ctx := context.Background()
	const path = "org/group/repo"
	const item = `{"sourceProjectId":9,"targetProjectId":9,"sourceBranch":"work/1","targetBranch":"main","localId":12,"state":"UNDER_REVIEW"}`
	posts := 0
	lost := false
	httpClient := &http.Client{Transport: transport(func(r *http.Request) (*http.Response, error) {
		if r.Header.Get("x-yunxiao-token") != "fake" || r.URL.Host != "openapi-rdc.aliyuncs.com" || r.Header.Get("Authorization") != "" {
			t.Fatalf("wrong endpoint/auth %s", r.URL)
		}
		repo := base + "org/repositories/org%2Fgroup%2Frepo"
		body := ""
		status := 200
		headers := http.Header{}
		switch {
		case r.URL.String() == repo:
			body = `{"id":9}`
		case r.URL.String() == repo+"/branches/work%2F1":
			body = `{"name":"work/1","commit":{"id":"abc"}}`
		case r.URL.String() == repo+"/changeRequests/12/diffs/patches":
			body = `[{"relatedMergeItemType":"MERGE_SOURCE","commitId":"abc","versionNo":1}]`
		case r.URL.String() == repo+"/changeRequests/12":
			body = `{"localId":12,"status":"MERGED","targetBranch":"main"}`
		case r.URL.String() == repo+"/changeRequests" && r.Method == "POST":
			posts++
			var got map[string]any
			if json.NewDecoder(r.Body).Decode(&got) != nil || got["sourceProjectId"] != float64(9) || got["targetProjectId"] != float64(9) || got["title"] != "Fix" || got["targetBranch"] != "main" || got["sourceBranch"] != "work/1" {
				t.Fatalf("bad payload %v", got)
			}
			body = item
			if lost {
				status = 409
				body = "private details"
			}
		case r.URL.Path == "/oapi/v1/codeup/organizations/org/changeRequests" && r.URL.Query().Get("projectIds") == "9":
			if r.URL.Query().Get("perPage") == "1" {
				body = "[]"
				break
			}
			if r.URL.Query().Get("state") == "merged" {
				body = "[" + strings.Replace(item, "UNDER_REVIEW", "MERGED", 1) + "]"
				break
			}
			if r.URL.Query().Get("state") != "opened" {
				t.Fatal("must filter open MRs")
			}
			if r.URL.Query().Get("page") == "1" {
				headers.Set("x-next-page", "2")
				body = "[" + strings.Replace(item, "ProjectId\":9", "ProjectId\":8", 1) + "," + strings.Replace(item, "main", "other", 1) + "]"
			} else if posts > 0 {
				body = "[" + item + "]"
			} else {
				if r.URL.Query().Get("page") != "2" {
					t.Fatal("continued past the last Codeup page")
				}
				headers.Set("X-Next-Page", "2")
				headers.Set("X-Total-Pages", "2")
				body = "[]"
			}
		default:
			t.Fatalf("unexpected %s %s", r.Method, r.URL)
		}
		return &http.Response{StatusCode: status, Header: headers, Body: io.NopCloser(strings.NewReader(body))}, nil
	})}
	cred := domain.GitHTTPCredentialSecret{GitHTTPCredential: domain.GitHTTPCredential{Host: domain.CodeupHost, Platform: "codeup"}, Token: "fake"}
	c, err := New(httpClient, cred, path)
	if err != nil {
		t.Fatal(err)
	}
	if mr, ok, err := c.FindReviewed(ctx, 9, "work/1", "main", "abc"); err != nil || !ok || mr.State != "merged" {
		t.Fatal(mr, ok, err)
	}
	if _, ok, err := c.FindReviewed(ctx, 9, "work/1", "main", "different"); err != nil || ok {
		t.Fatal(ok, err)
	}
	if err := c.CheckMRRead(ctx, 9); err != nil {
		t.Fatal(err)
	}
	if head, err := c.BranchHead(ctx, "work/1"); err != nil || head != "abc" {
		t.Fatal(head, err)
	}
	for i := 0; i < 3; i++ {
		if i == 2 {
			posts = 0
			lost = true
		}
		mr, err := c.Ensure(ctx, "work/1", "main", "Fix", "")
		if err != nil || posts != 1 || mr.State != "opened" || mr.URL != "https://codeup.aliyun.com/org/group/repo/change/12" {
			t.Fatal(mr, posts, err)
		}
	}
	if m, err := c.Get(ctx, 12); err != nil || m.State != "merged" {
		t.Fatal(m, err)
	}
	if _, err := c.Ensure(ctx, "main", "main", "Fix", ""); err == nil {
		t.Fatal("accepted equal branches")
	}
	cred.Platform = "other"
	if _, err := New(httpClient, cred, path); err == nil {
		t.Fatal("reused generic Git token")
	}
}

func TestFailClosed(t *testing.T) {
	for _, status := range []int{200, 302, 403, 500} {
		client := &http.Client{Transport: transport(func(r *http.Request) (*http.Response, error) {
			if r.Method != "GET" {
				t.Error("unexpected write")
			}
			return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader("secret"))}, nil
		})}
		c, err := New(client, domain.GitHTTPCredentialSecret{GitHTTPCredential: domain.GitHTTPCredential{Host: domain.CodeupHost, Platform: "codeup"}, Token: "secret"}, "org/repo")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := c.Ensure(context.Background(), "work", "main", "Fix", ""); err == nil || strings.Contains(fmt.Sprint(err), "secret") {
			t.Fatal(status, err)
		}
	}
}
