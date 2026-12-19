package engine

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"agentflow/internal/domain"
	"agentflow/internal/knowledge"
	"agentflow/internal/repo"
)

func TestProjectKnowledgeNodeDefaults(t *testing.T) {
	t.Setenv("AGENTFLOW_SESSION_SECRET", "project-test")
	store, err := repo.OpenTest()
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	p := domain.Project{ID: "test-project", Name: "Design", OwnerID: 801, Members: []domain.ProjectMember{{UserID: 802, Role: "member"}, {UserID: 803, Role: "member"}}}
	if err := store.PutProject(p); err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-API-Key") != "fixture-only" {
			w.WriteHeader(403)
			return
		}
		switch r.URL.Path {
		case "/api/v1/knowledge-bases":
			fmt.Fprint(w, `{"success":true,"data":[{"id":"one","name":"Design specs"}]}`)
		case "/api/v1/knowledge-bases/one/knowledge":
			fmt.Fprint(w, `{"success":true,"data":[]}`)
		case "/api/v1/knowledge-bases/one/hybrid-search":
			fmt.Fprint(w, `{"success":true,"data":[{"id":"chunk","knowledge_id":"doc","content":"scope test","score":1}]}`)
		default:
			w.WriteHeader(403)
		}
	}))
	defer srv.Close()
	ctx := context.Background()
	e := &Engine{repo: store}
	exec := e.knowledgeExecutor()
	svc := exec.Service()
	k, err := svc.ConfigureProject(ctx, p.ID, p.OwnerID, knowledge.ProjectInput{Endpoint: srv.URL, Token: "fixture-only"}, true)
	if err != nil {
		t.Fatal(err)
	}
	_, err = svc.CreateConnector(ctx, p.OwnerID, knowledge.ConnectorInput{Type: domain.ConnectorTypeWeKnora, Name: "Other KB", Endpoint: srv.URL, Secret: domain.KnowledgeConnectorSecret{Token: "unrelated"}})
	if err != nil {
		t.Fatal(err)
	}
	node := domain.WorkflowNode{ID: "step", Type: "agent"}
	for _, uid := range []int64{801, 802, 803} {
		parent := domain.TelemetryContext{ProjectID: p.ID, ResponsibleUserID: uid}
		child := parent
		child.ParentRunID = "parent"
		run := domain.Run{ID: "child", ExecutionContext: child, Nodes: map[string]*domain.NodeRun{node.ID: {Attempt: 2}}}
		agent := domain.AgentDefinition{ID: "dev", KnowledgeBase: uid == 801}
		bundle := e.resolveNodeAssets(ctx, agent, run, "shared-template", node)
		if len(bundle.MCPServers) != 1 || bundle.MCPServers[0].ID != domain.KnowledgeMCPServerID+"-"+k.ID {
			t.Fatalf("invalid auto-mount for %d", uid)
		}
		token := strings.TrimPrefix(bundle.MCPServers[0].Headers["Authorization"], "Bearer ")
		claims, err := knowledge.VerifyProxyToken(token, time.Now())
		if err != nil || !claims.ProjectSource || claims.UserID != uid || claims.Attempt != 2 || claims.Ref.ProjectID != p.ID || claims.RunID != "child" || claims.NodeID != node.ID {
			t.Fatalf("project claims not preserved: %v", err)
		}
		read, _, err := exec.ExecuteReferenceTool(ctx, uid, *claims.Ref, knowledge.WeKnoraToolSearchKnowledge, map[string]any{"query": "scope"}, domain.KnowledgeCallOriginModelTool)
		if err != nil || len(read.Evidences) != 1 {
			t.Fatalf("uncitable project read: %v", err)
		}
		empty := []domain.KnowledgeRef{}
		run.ExecutionContext.KnowledgeRefs = &empty
		if len(e.resolveNodeAssets(ctx, agent, run, "shared-template", node).MCPServers) > 0 {
			t.Fatal("explicit empty override ignored")
		}
		run.ExecutionContext.KnowledgeRefs = nil
		run.ExecutionContext.ProjectID = "other"
		agent.KnowledgeBase = false
		if len(e.resolveNodeAssets(ctx, agent, run, "shared-template", node).MCPServers) > 0 {
			t.Fatal("shared template carried project sources across projects")
		}
	}
}
