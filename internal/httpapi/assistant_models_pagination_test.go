package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"agentflow/internal/domain"
	"agentflow/internal/repo"
	"agentflow/internal/runtime"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

func paginationModels(prefix string, start, count int) []map[string]string {
	models := make([]map[string]string, 0, count)
	for i := start; i < start+count; i++ {
		models = append(models, map[string]string{
			"id":           fmt.Sprintf("%s-%03d", prefix, i),
			"display_name": fmt.Sprintf("Model %03d", i),
		})
	}
	return models
}

func writeOpenAIModelPage(t *testing.T, w http.ResponseWriter, models []map[string]string, hasMore bool, lastID string) {
	t.Helper()
	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(map[string]any{
		"data": models, "has_more": hasMore, "last_id": lastID,
	}); err != nil {
		t.Errorf("encode model page: %v", err)
	}
}

func TestDiscoverAssistantEngineModelsReturnsEveryModel(t *testing.T) {
	for _, total := range []int{100, 101, 150} {
		t.Run(strconv.Itoa(total), func(t *testing.T) {
			service := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != "/models" || r.Header.Get("Authorization") != "Bearer fixture-key" {
					t.Errorf("unexpected model-list request: %s", r.URL)
					http.Error(w, "unexpected request", http.StatusBadRequest)
					return
				}
				writeOpenAIModelPage(t, w, paginationModels("openai", 0, total), false, "")
			}))
			t.Cleanup(service.Close)

			models, err := discoverAssistantEngineModelsWithClient(context.Background(), service.Client(), false, "", "fixture-key", service.URL)
			if err != nil {
				t.Fatal(err)
			}
			if len(models) != total || models[0].ID != "openai-000" || models[total-1].ID != fmt.Sprintf("openai-%03d", total-1) {
				t.Fatalf("models=%d first=%q last=%q", len(models), models[0].ID, models[len(models)-1].ID)
			}
		})
	}
}

func TestDiscoverAnthropicModelsPaginatesAllPages(t *testing.T) {
	requests := 0
	service := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests++
		if r.URL.Path != "/v1/models" || r.Header.Get("Authorization") != "Bearer fixture-key" ||
			r.Header.Get("anthropic-version") == "" || r.URL.Query().Get("limit") != "1000" {
			t.Errorf("unexpected Anthropic model-list request: %s", r.URL)
			http.Error(w, "unexpected request", http.StatusBadRequest)
			return
		}
		switch r.URL.Query().Get("after_id") {
		case "":
			writeOpenAIModelPage(t, w, paginationModels("anthropic", 0, 100), true, "anthropic-099")
		case "anthropic-099":
			writeOpenAIModelPage(t, w, paginationModels("anthropic", 100, 100), true, "anthropic-199")
		case "anthropic-199":
			writeOpenAIModelPage(t, w, paginationModels("anthropic", 200, 50), false, "")
		default:
			t.Errorf("unexpected cursor %q", r.URL.Query().Get("after_id"))
			http.Error(w, "unexpected cursor", http.StatusBadRequest)
		}
	}))
	t.Cleanup(service.Close)

	models, err := discoverAssistantEngineModelsWithClient(context.Background(), service.Client(), true, "", "fixture-key", service.URL)
	if err != nil {
		t.Fatal(err)
	}
	if len(models) != 250 || models[0].ID != "anthropic-000" || models[249].ID != "anthropic-249" || requests != 3 {
		t.Fatalf("models=%d first=%q last=%q requests=%d", len(models), models[0].ID, models[len(models)-1].ID, requests)
	}
}

func TestDiscoverAssistantModelsDeduplicatesAcrossPages(t *testing.T) {
	service := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Query().Get("after_id") {
		case "":
			writeOpenAIModelPage(t, w, paginationModels("anthropic", 0, 100), true, "anthropic-099")
		case "anthropic-099":
			// The second page repeats the last ten IDs before adding ten new ones.
			page := append(paginationModels("anthropic", 90, 10), paginationModels("anthropic", 100, 10)...)
			writeOpenAIModelPage(t, w, page, false, "")
		default:
			http.Error(w, "unexpected cursor", http.StatusBadRequest)
		}
	}))
	t.Cleanup(service.Close)

	models, err := discoverAssistantEngineModelsWithClient(context.Background(), service.Client(), true, "", "fixture-key", service.URL)
	if err != nil {
		t.Fatal(err)
	}
	if len(models) != 110 || models[90].ID != "anthropic-090" || models[109].ID != "anthropic-109" {
		t.Fatalf("deduplicated models=%d", len(models))
	}
}

func TestDiscoverAssistantModelsFollowsExplicitOpenAIPagination(t *testing.T) {
	service := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Query().Get("after_id") {
		case "":
			writeOpenAIModelPage(t, w, paginationModels("openai-page", 0, 100), true, "openai-page-099")
		case "openai-page-099":
			writeOpenAIModelPage(t, w, paginationModels("openai-page", 100, 50), false, "")
		default:
			http.Error(w, "unexpected cursor", http.StatusBadRequest)
		}
	}))
	t.Cleanup(service.Close)

	models, err := discoverAssistantEngineModelsWithClient(context.Background(), service.Client(), false, "", "fixture-key", service.URL)
	if err != nil {
		t.Fatal(err)
	}
	if len(models) != 150 || models[149].ID != "openai-page-149" {
		t.Fatalf("models=%d", len(models))
	}
}

func TestDiscoverAssistantModelsRejectsRepeatedCursor(t *testing.T) {
	var requests atomic.Int32
	service := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		next := "cursor-a"
		if r.URL.Query().Get("after_id") == "cursor-a" {
			next = "cursor-b"
		}
		writeOpenAIModelPage(t, w, paginationModels("cursor", 0, 1), true, next)
	}))
	t.Cleanup(service.Close)

	models, err := discoverAssistantEngineModelsWithClient(context.Background(), service.Client(), true, "", "fixture-key", service.URL)
	if err == nil || !strings.Contains(err.Error(), "重复的分页游标") || models != nil || requests.Load() != 3 {
		t.Fatalf("models=%v error=%v requests=%d, want a repeated-cursor error after 3 requests", models, err, requests.Load())
	}
}

func TestDiscoverAssistantModelsReturnsNoPartialListWhenLaterPageFails(t *testing.T) {
	service := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("after_id") == "" {
			writeOpenAIModelPage(t, w, paginationModels("anthropic", 0, 100), true, "page-2")
			return
		}
		http.Error(w, "provider failed", http.StatusInternalServerError)
	}))
	t.Cleanup(service.Close)

	models, err := discoverAssistantEngineModelsWithClient(context.Background(), service.Client(), true, "", "fixture-key", service.URL)
	if err == nil || models != nil {
		t.Fatalf("models=%v error=%v", models, err)
	}
}

func TestDiscoverGeminiModelsPaginatesAllPages(t *testing.T) {
	var tokens []string
	service := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/gemini/v1beta/models" || r.Header.Get("x-goog-api-key") != "fixture-key" || r.URL.Query().Get("pageSize") != "1000" {
			t.Errorf("unexpected Gemini model-list request: %s", r.URL)
			http.Error(w, "unexpected request", http.StatusBadRequest)
			return
		}
		token := r.URL.Query().Get("pageToken")
		tokens = append(tokens, token)
		type geminiModel struct {
			Name        string   `json:"name"`
			DisplayName string   `json:"displayName"`
			Methods     []string `json:"supportedGenerationMethods"`
		}
		page := make([]geminiModel, 0, 101)
		start, count := 0, 100
		next := "page-2"
		if token == "page-2" {
			start, count, next = 100, 50, ""
		}
		for i := start; i < start+count; i++ {
			page = append(page, geminiModel{
				Name: fmt.Sprintf("models/gemini-%03d", i), DisplayName: fmt.Sprintf("Gemini %03d", i),
				Methods: []string{"generateContent"},
			})
		}
		if token == "" {
			page = append(page, geminiModel{Name: "models/embedding", Methods: []string{"embedContent"}})
		}
		if err := json.NewEncoder(w).Encode(map[string]any{"models": page, "nextPageToken": next}); err != nil {
			t.Errorf("encode Gemini page: %v", err)
		}
	}))
	t.Cleanup(service.Close)

	models, err := discoverGeminiModels(context.Background(), "fixture-key", service.URL+"/gemini/v1beta/")
	if err != nil {
		t.Fatal(err)
	}
	if len(models) != 150 || models[0].ID != "gemini-000" || models[149].ID != "gemini-149" ||
		len(tokens) != 2 || tokens[0] != "" || tokens[1] != "page-2" {
		t.Fatalf("models=%d tokens=%v", len(models), tokens)
	}
}

func TestDiscoverGeminiModelsRejectsRepeatedPageToken(t *testing.T) {
	var requests atomic.Int32
	service := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		next := "cursor-a"
		if r.URL.Query().Get("pageToken") == "cursor-a" {
			next = "cursor-b"
		}
		_, _ = fmt.Fprintf(w, `{"models":[{"name":"models/gemini","supportedGenerationMethods":["generateContent"]}],"nextPageToken":%q}`, next)
	}))
	t.Cleanup(service.Close)

	models, err := discoverGeminiModels(context.Background(), "fixture-key", service.URL)
	if err == nil || !strings.Contains(err.Error(), "重复的分页游标") || models != nil || requests.Load() != 3 {
		t.Fatalf("models=%v error=%v requests=%d, want a repeated-cursor error after 3 requests", models, err, requests.Load())
	}
}

func TestCachedCursorModelsKeepsMoreThan100(t *testing.T) {
	h, owner := workbenchFixture(t)
	key := "crsr_test_" + t.Name()
	user, err := h.repo.UpdateUserCredentials(owner.ID, repo.UserCredentialUpdate{
		AgentCLICredentials: map[string]repo.AgentCLICredentialUpdate{"cursor": {APIKey: key}},
	})
	if err != nil {
		t.Fatal(err)
	}

	previous := assistantCursorModels
	assistantCursorModels = func(context.Context, string) ([]domain.CLIModel, error) {
		models := make([]domain.CLIModel, 1000)
		for i := range models {
			id := fmt.Sprintf("cursor-model-%03d", i)
			models[i] = domain.CLIModel{
				ID: id, Name: fmt.Sprintf("Cursor Model %03d", i),
				Efforts: map[string]string{"high": id + "-high"}, DefaultEffort: "high",
			}
		}
		models[999].Name = strings.Repeat("界", repo.MaxCLIModelNameRunes-1) + " 续"
		return models, nil
	}
	t.Cleanup(func() { assistantCursorModels = previous; clearCursorModelsCache() })
	if got, pending := cachedCursorModels(key); got != nil || !pending {
		t.Fatalf("cold cache answered with models: %+v, pending=%v", got, pending)
	}
	deadline := time.Now().Add(2 * time.Second)
	for {
		got, pending := cachedCursorModels(key)
		if !pending && len(got) == 1000 {
			if got[999].ID != "cursor-model-999" {
				t.Fatalf("last model = %q", got[999].ID)
			}
			c, rec := workbenchContext(user, http.MethodGet, "/api/assistant/models?executor=cursor", &bytes.Buffer{})
			h.models(c)
			var catalog assistantModelCatalog
			if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &catalog) != nil || len(catalog.Models) != 1000 || catalog.Models[999].ID != got[999].ID {
				t.Fatalf("picker lost discovered models: %d %s", rec.Code, rec.Body.String())
			}
			stored, ok := h.repo.User(user.ID)
			if !ok {
				t.Fatal("missing user after catalog refresh")
			}
			models := assistantCursorCatalog(stored)
			if len(models) != 1000 {
				t.Fatalf("saved %d models, want 1000", len(models))
			}
			if models[999].Name != strings.Repeat("界", repo.MaxCLIModelNameRunes-1) {
				t.Fatalf("saved display name = %q", models[999].Name)
			}
			raw, err := json.Marshal(stored.AgentCLICredentials)
			if err != nil || len(raw) <= 65535 {
				t.Fatalf("expected a catalog larger than MySQL TEXT, got %d bytes: %v", len(raw), err)
			}
			id := got[999].ID
			if err := validateAssistantEffort(t.Context(), stored, "cursor:"+id, "high"); err != nil {
				t.Fatal(err)
			}
			command := runtime.AgentCLICommand(runtime.AgentCLICursor, runtime.AgentCLICommandOptions{Model: id, Effort: "high", Prompt: "p", Chat: true})
			home := runtime.AgentCLIHome{Base: t.TempDir(), Rel: "home"}
			argv, _, err := runtime.ApplyAgentCLICredential(runtime.AgentCLICursor, runtime.AgentCLIUserCredentials(stored)[runtime.AgentCLICursor], command.AgentCLI, home, home.Base, command.Argv)
			if i := slices.Index(argv, "--model"); err != nil || i < 0 || i+1 >= len(argv) || argv[i+1] != id+"-high" {
				t.Fatalf("command for model 1000: %q, %v", argv, err)
			}
			if cached, _ := cachedCursorModels(key); len(cached) != 1000 {
				t.Fatalf("cached %d models after saving, want 1000", len(cached))
			}
			if err := h.repo.DB.Callback().Query().Before("gorm:query").Register("test:unnecessary-catalog-query", func(*gorm.DB) {
				t.Error("refreshing an unchanged Cursor catalog accessed the database")
			}); err != nil {
				t.Fatal(err)
			}
			h.refreshCursorCatalog(stored)
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("background discovery did not keep every Cursor model: models=%d pending=%v", len(got), pending)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func TestAssistantModelsEndpointReturnsMoreThan100DiscoveredModels(t *testing.T) {
	h, owner := workbenchFixture(t)
	baseURL := "https://pagination-gateway.example/v1"
	if _, err := h.repo.UpdateUserCredentials(owner.ID, repo.UserCredentialUpdate{
		AgentCLICredentials: map[string]repo.AgentCLICredentialUpdate{"opencode": {
			APIKey: "fixture-pagination-key", BaseURL: &baseURL,
		}},
	}); err != nil {
		t.Fatal(err)
	}
	previous := assistantEngineDiscover
	assistantEngineDiscover = func(_ context.Context, engine string, anthropic bool, key, endpoint string) ([]assistantDiscoveredModel, error) {
		if engine != "opencode" || anthropic || key != "fixture-pagination-key" || endpoint != baseURL {
			t.Errorf("unexpected discovery: engine=%s anthropic=%v key=%s endpoint=%s", engine, anthropic, key, endpoint)
		}
		models := make([]assistantDiscoveredModel, 150)
		for i := range models {
			models[i] = assistantDiscoveredModel{ID: fmt.Sprintf("gateway-%03d", i), Name: fmt.Sprintf("Gateway %03d", i)}
		}
		return models, nil
	}
	t.Cleanup(func() { assistantEngineDiscover = previous })

	c, rec := workbenchContext(owner, http.MethodGet, "/api/assistant/models?executor=opencode", bytes.NewBuffer(nil))
	h.models(c)
	var catalog assistantModelCatalog
	if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &catalog) != nil {
		t.Fatalf("model catalog: %d %s", rec.Code, rec.Body)
	}
	if len(catalog.Models) != 150 || catalog.Models[149].ID != "gateway-149" {
		t.Fatalf("catalog returned %d models", len(catalog.Models))
	}
}

func TestProbeCLIModelsReturnsMoreThan100DiscoveredModels(t *testing.T) {
	h, owner := workbenchFixture(t)
	previous := assistantEngineDiscover
	assistantEngineDiscover = func(_ context.Context, engine string, anthropic bool, key, endpoint string) ([]assistantDiscoveredModel, error) {
		if engine != "opencode" || anthropic {
			t.Errorf("unexpected probe: engine=%s anthropic=%v", engine, anthropic)
		}
		models := make([]assistantDiscoveredModel, 150)
		for i := range models {
			models[i] = assistantDiscoveredModel{ID: fmt.Sprintf("probe-%03d", i), Name: fmt.Sprintf("Probe %03d", i)}
		}
		return models, nil
	}
	t.Cleanup(func() { assistantEngineDiscover = previous })

	body := bytes.NewBufferString(`{"engine":"opencode","apiKey":"fixture-probe-key","baseUrl":"https://probe-gateway.example/v1"}`)
	c, rec := workbenchContext(owner, http.MethodPost, "/", body)
	c.Params = gin.Params{{Key: "id", Value: strconv.FormatInt(owner.ID, 10)}}
	(&usersHandlers{deps: h.deps}).probeCLIModels(c)
	var result cliModelProbeResult
	if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &result) != nil {
		t.Fatalf("model probe: %d %s", rec.Code, rec.Body)
	}
	if len(result.Models) != 150 || result.Models[149].ID != "probe-149" {
		t.Fatalf("probe returned %d models: %s", len(result.Models), rec.Body)
	}
}
