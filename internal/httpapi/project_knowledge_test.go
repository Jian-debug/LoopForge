package httpapi

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"agentflow/internal/domain"
	"agentflow/internal/knowledge"
	"github.com/gin-gonic/gin"
)

// The test double speaks the WeKnora wire format. It rejects missing keys
// and refuses to answer requests for any other source.
func projectKnowledgeServer(t *testing.T) string {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.Header.Get("X-API-Key") != "fixture-read-key" {
			w.WriteHeader(403)
			return
		}
		switch r.URL.Path {
		case "/api/v1/knowledge-bases":
			fmt.Fprint(w, `{"success":true,"data":[{"id":"design","name":"Project design","knowledge_count":1}]}`)
		case "/api/v1/knowledge-bases/design/hybrid-search":
			fmt.Fprint(w, `{"success":true,"data":[{"id":"passage1","knowledge_id":"doc1","content":"example project passage","chunk_index":1,"score":0.95}]}`)
		case "/api/v1/knowledge-bases/design/knowledge":
			fmt.Fprint(w, `{"success":true,"data":[{"id":"doc1","title":"Design"}]}`)
		default:
			w.WriteHeader(403)
		}
	}))
	t.Cleanup(srv.Close)
	return srv.URL
}

func TestProjectKnowledgeInheritance(t *testing.T) {
	s, h, _, _ := newKnowledgeTestServer(t)
	p := domain.Project{ID: "design-project", Name: "Test project", OwnerID: 801, Members: []domain.ProjectMember{{UserID: 802, Role: "member"}, {UserID: 803, Role: "viewer"}, {UserID: 804, Role: "maintainer"}}}
	users := map[int64]domain.User{}
	for _, id := range []int64{801, 802, 803, 804, 805} {
		u := domain.User{ID: id, LoginName: fmt.Sprintf("test%d", id)}
		if err := s.PutUser(u); err != nil {
			t.Fatal(err)
		}
		users[id], _ = s.User(id)
	}
	if err := s.PutProject(p); err != nil {
		t.Fatal(err)
	}
	url := projectKnowledgeServer(t)
	cfg := `{"endpoint":"` + url + `","token":"fixture-read-key","sourceId":"design"}`
	path := "/api/projects/" + p.ID + "/knowledge"
	check := func(uid int64, method, path, body string, code int) string {
		t.Helper()
		res := doJSONAsUser(t, h, users[uid], method, path, body)
		if res.Code != code || strings.Contains(res.Body.String(), "fixture-read-key") {
			t.Fatalf("%s %s as %d: %d %s", method, path, uid, res.Code, res.Body.String())
		}
		return res.Body.String()
	}
	check(802, "PUT", path, cfg, 403)
	check(805, "GET", path, "", 403)
	check(804, "POST", path+"/check", cfg, 200)
	check(801, "PUT", path, strings.Replace(cfg, "design", "wrong", 1), 400)
	check(801, "PUT", path, cfg, 200)
	k, err := s.ProjectKnowledge(p.ID)
	if err != nil || !k.Enabled || k.SecretEnc == "" || strings.Contains(k.SecretEnc, "fixture-read-key") {
		t.Fatal("project key not safely stored")
	}
	svc := knowledge.NewService(s, nil)
	d := &deps{repo: s, knowledgeSvc: svc, knowledgeExec: knowledge.NewExecutor(svc)}
	a := &assistantHandlers{deps: d}
	g := &agentToolGateway{deps: d}
	saved := domain.AssistantSession{ID: "existing", ProjectID: p.ID, UserID: 801, Title: "existing chat"}
	if err := s.PutAssistantSession(801, saved); err != nil {
		t.Fatal(err)
	}
	req := assistantRequest{ProjectID: p.ID, SessionID: saved.ID}
	for _, uid := range []int64{801, 802, 803, 804} {
		check(uid, "GET", path, "", 200)
		raw := check(uid, "POST", path+"/query", `{"tool":"search_knowledge","arguments":{"query":"design"}}`, 200)
		var reply struct {
			Data struct{ Results []struct{ Snippet string } }
		}
		if json.Unmarshal([]byte(raw), &reply) != nil || len(reply.Data.Results) != 1 || reply.Data.Results[0].Snippet != "example project passage" || strings.Contains(raw, "[[knowledge:") {
			t.Fatalf("invalid structured query result: %s", raw)
		}
		check(uid, "POST", path+"/query", `{"tool":"search_knowledge","arguments":{"query":"test","knowledge_base_ids":["other"]}}`, 400)
		check(uid, "POST", path+"/query", `{"tool":"delete"}`, 400)
		refs, err := a.conversationKnowledge(801, uid, saved, req)
		if err != nil || len(refs) != 1 || refs[0].ConnectorID != k.ID || refs[0].ProjectID != p.ID {
			t.Fatalf("inheritance for %d: %+v %v", uid, refs, err)
		}
		for _, mode := range []string{"chat", "workspace", "designer", "clarify"} {
			sess := &AgentToolSession{UserID: uid, User: users[uid], Mode: AgentToolAssistant, ProjectID: p.ID, KnowledgeRefs: refs, ChatSessionID: saved.ID, ChatOwnerID: 801}
			switch mode {
			case "workspace":
				sess.RuntimeMode = domain.AssistantModeWorkspace
			case "designer":
				sess.Surface = assistantSurfaceSOPDesigner
			case "clarify":
				sess.Mode = AgentToolClarify
			}
			name := knowledgeToolNamespace(k.ID) + "__search_knowledge"
			if _, ok := lookupAgentTool(g.buildCatalog(context.Background(), sess), name); !ok {
				t.Fatalf("%s missing inherited tools", mode)
			}
			out, err := g.callTool(context.Background(), sess, json.RawMessage(`{"name":"`+name+`","arguments":{"query":"design"}}`))
			if err != nil || len(sess.knowledgeReads) != 1 || len(sess.knowledgeReads[0].Evidences) == 0 || !strings.Contains(fmt.Sprint(out), "[[knowledge:") {
				t.Fatalf("%s read %v %v", mode, err, out)
			}
		}
	}
	if !strings.Contains(check(801, "GET", "/api/assistant/sessions", "", 200), saved.ID) {
		t.Fatal("owner lost project chat in listing")
	}
	old, _ := s.AssistantSession(801, saved.ID)
	if !old.KnowledgeRestricted || !old.ProjectKnowledgeUsed || len(old.KnowledgeRefs) > 0 {
		t.Fatal("derived refs persisted or transcript not protected")
	}
	if rec := doJSONAsUser(t, h, users[805], "GET", "/api/assistant/sessions/existing", ""); rec.Code == 200 {
		t.Fatal("read-only link leaked transcript")
	}
	if _, ok := svc.ProjectRef(p.ID, 805); ok {
		t.Fatal("outsider inherited")
	}
	if _, ok := svc.ProjectRef("other", 801); ok {
		t.Fatal("other project inherited")
	}
	ref := k.Reference()
	wide := ref
	wide.Mode = "all"
	wide.Sources = nil
	if _, _, err := d.executor().ReferenceTools(context.Background(), 802, wide); err == nil {
		t.Fatal("reference allowed expansion")
	}
	before := d.executor().BuildCatalogXML(context.Background(), 802, []domain.KnowledgeRef{ref}, "chat", nil)
	if before == "" {
		t.Fatal("empty cache fixture")
	}
	run := domain.Run{ID: "project-read", Status: "running", ExecutionContext: domain.TelemetryContext{ProjectID: p.ID, ResponsibleUserID: 802}, Nodes: map[string]*domain.NodeRun{"node": {NodeID: "node", Status: "running", Attempt: 2}}}
	if err := s.PutRun(run); err != nil {
		t.Fatal(err)
	}
	token, err := knowledge.SignProxyToken(knowledge.ProxyClaims{RunID: run.ID, NodeID: "node", Attempt: 2, UserID: 802, ProjectID: p.ID, Ref: &ref}, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	call := func() *httptest.ResponseRecorder {
		return doJSON(t, h, "POST", knowledge.ProxyPath, `{"id":1,"jsonrpc":"2.0","method":"tools/call","params":{"name":"search_knowledge","arguments":{"query":"design"}}}`, map[string]string{"Authorization": "Bearer " + token})
	}
	if rec := call(); rec.Code != 200 || !strings.Contains(rec.Body.String(), "example project passage") {
		t.Fatalf("proxy: %d %s", rec.Code, rec.Body.String())
	}
	p, _ = s.Project(p.ID)
	p.Members = []domain.ProjectMember{{UserID: 804, Role: "maintainer"}}
	if err := s.PutProject(p); err != nil {
		t.Fatal(err)
	}
	if call().Code != 403 {
		t.Fatal("token survived removal")
	}
	if d.executor().BuildCatalogXML(context.Background(), 802, []domain.KnowledgeRef{ref}, "chat", nil) != "" {
		t.Fatal("cached catalog survived removal")
	}
	check(802, "GET", path, "", 403)
	conn, err := svc.CreateConnector(context.Background(), 801, knowledge.ConnectorInput{Name: "Design", Type: domain.ConnectorTypeWeKnora, Endpoint: url, Config: &domain.KnowledgeConnectorConfig{DefaultSources: []string{"design"}}, Secret: domain.KnowledgeConnectorSecret{Token: "fixture-read-key"}})
	if err != nil {
		t.Fatal(err)
	}
	fromSaved := `{"sourceId":"design","connectorId":"` + conn.ID + `"}`
	check(804, "PUT", path, fromSaved, 400)
	check(801, "PUT", path, strings.Replace(fromSaved, "{", `{"endpoint":"https://example.org",`, 1), 400)
	check(801, "PUT", path, fromSaved, 200)
	newRef, ok := svc.ProjectRef(p.ID, 801)
	legacy := domain.KnowledgeRef{ConnectorID: conn.ID, Mode: "allowlist", Sources: []string{"design"}}
	if !ok || len(svc.AttachProject(801, newRef, []domain.KnowledgeRef{legacy})) != 1 {
		t.Fatal("duplicate legacy connector")
	}
	if err := svc.DeleteConnector(801, conn.ID); err != nil {
		t.Fatal(err)
	}
	check(804, "POST", path+"/query", `{"tool":"search_knowledge","arguments":{"query":"design"}}`, 200)
	if _, ok := svc.ReferenceMeta(801, ref); ok {
		t.Fatal("old reference survived replacement")
	}
	check(801, "PUT", path, `{"disable":true}`, 200)
	if _, ok := svc.ProjectRef(p.ID, 801); ok {
		t.Fatal("disabled binding inherited")
	}
	if rec := doJSONAsUser(t, h, users[802], "GET", "/api/assistant/sessions/existing", ""); rec.Code == 200 {
		t.Fatal("history exposed on disable")
	}
}

func TestProjectKnowledgeGenerationVisibility(t *testing.T) {
	s, _, _, _ := newKnowledgeTestServer(t)
	p := domain.Project{ID: "protected", Name: "Project", OwnerID: 701, Members: []domain.ProjectMember{{UserID: 702, Role: "member"}}}
	if err := s.PutProject(p); err != nil {
		t.Fatal(err)
	}
	pending := domain.AssistantSession{ID: "old-conversation", UserID: 701, ProjectID: p.ID, Title: "unbound"}
	if err := s.PutAssistantSession(701, pending); err != nil {
		t.Fatal(err)
	}
	if err := s.PutProjectKnowledge(domain.ProjectKnowledge{ID: "pkb-1", ProjectID: p.ID, Enabled: true}); err != nil {
		t.Fatal(err)
	}
	gen := domain.AssistantGeneration{ID: "turn", SessionID: pending.ID, UserID: 701, ProjectID: p.ID, ActorID: 701, Status: "running", StartedAt: time.Now().UTC()}
	if err := s.BeginAssistantGeneration(gen, pending); err != nil {
		t.Fatal(err)
	}
	saved, ok := s.AssistantSessionMetadata(pending.ID)
	if !ok || !saved.ProjectKnowledgeUsed || !saved.KnowledgeRestricted || s.GenerationKnowledgeAllowed(pending.ID, 701, 703, true) || !s.GenerationKnowledgeAllowed(pending.ID, 701, 702, false) {
		t.Fatal("pending generation visible before project protection")
	}
	for _, mode := range []string{"live", "poll", "handover"} {
		t.Run(mode, func(t *testing.T) {
			session := domain.AssistantSession{ID: "stream-" + mode, UserID: 701, ProjectID: p.ID, Title: "stream"}
			if err := s.PutAssistantSession(701, session); err != nil {
				t.Fatal(err)
			}
			rec := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(rec)
			c.Request = httptest.NewRequest("GET", "/", nil)
			g := domain.AssistantGeneration{ID: session.ID, SessionID: session.ID, UserID: 701, ProjectID: p.ID, Status: "running", Error: "public"}
			allowed := func() bool { return s.GenerationKnowledgeAllowed(session.ID, 701, 703, true) }
			calls := 0
			restricted := func() domain.AssistantGeneration {
				if err := s.ProtectProjectKnowledge(701, session.ID, p.ID); err != nil {
					t.Fatal(err)
				}
				next := g
				next.Status = "completed"
				next.Error = "protected-response"
				return next
			}
			live := &assistantLiveGeneration{changed: make(chan struct{})}
			live.read = func() domain.AssistantGeneration {
				calls++
				if calls == 1 && mode == "live" {
					live.publish()
					return g
				}
				return restricted()
			}
			if mode != "poll" {
				assistantLiveGenerations.Store(g.ID, live)
				defer assistantLiveGenerations.Delete(g.ID)
			}
			reload := func() (domain.AssistantGeneration, bool) { return restricted(), true }
			if mode == "live" {
				serveAssistantGenerationStream(c, g, allowed, reload)
			} else {
				streamPersistedAssistantGeneration(c, g, allowed, reload)
			}
			if !strings.Contains(rec.Body.String(), "public") || strings.Contains(rec.Body.String(), "protected-response") {
				t.Fatalf("stale subscription exposed data: %s", rec.Body.String())
			}
		})
	}
	p, _ = s.Project(p.ID)
	p.Members = []domain.ProjectMember{}
	if err := s.PutProject(p); err != nil {
		t.Fatal(err)
	}
	if s.GenerationKnowledgeAllowed(pending.ID, 701, 702, false) {
		t.Fatal("removed member retained stream")
	}
}
