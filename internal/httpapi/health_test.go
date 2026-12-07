package httpapi

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"agentflow/internal/engine"
	"agentflow/internal/repo"
	"agentflow/internal/runtime"
	"agentflow/internal/tracker"
)

const (
	healthTestCommit    = "fb7a5825ceb596ea8ecd332bceedea572c4287ed"
	healthTestOtherSHA  = "0123456789abcdef0123456789abcdef01234567"
	healthTestCommitKey = "loopforge-commit"
)

// writeHealthCommitFile drops a commit file with surrounding whitespace, the
// shape the Docker build leaves behind (a trailing newline).
func writeHealthCommitFile(t *testing.T, body string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), healthTestCommitKey)
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

// newHealthTestRouter assembles the real router so the tests exercise the same
// construction path as production (commit resolved at assembly, gin middleware,
// route registration), mirroring TestGzipJSONResponses.
func newHealthTestRouter(t *testing.T) http.Handler {
	t.Helper()
	root := t.TempDir()
	st, err := repo.OpenTest()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	return New(st, engine.New(st, runtime.NewManager(filepath.Join(root, "workspaces"))), tracker.NewService(), "", "")
}

func getHealthPayload(t *testing.T, h http.Handler, path string) (healthResponse, map[string]json.RawMessage, *httptest.ResponseRecorder) {
	t.Helper()
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET %s: status=%d body=%s", path, rec.Code, rec.Body.String())
	}
	var payload healthResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &payload); err != nil {
		t.Fatalf("GET %s: decode %q: %v", path, rec.Body.String(), err)
	}
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(rec.Body.Bytes(), &raw); err != nil {
		t.Fatalf("GET %s: decode raw %q: %v", path, rec.Body.String(), err)
	}
	return payload, raw, rec
}

func TestResolveHealthCommit(t *testing.T) {
	t.Setenv("LOOPFORGE_COMMIT", "")
	cases := []struct {
		name string
		body *string
		env  string
		want string
	}{
		{name: "trims surrounding whitespace", body: stringPtr(" \r\n" + healthTestCommit + " \n"), want: healthTestCommit},
		{name: "missing file falls back to dev", body: nil, want: "dev"},
		{name: "blank file falls back to dev", body: stringPtr(" \n\t\r\n "), want: "dev"},
		{name: "non hex content is returned verbatim", body: stringPtr("v1.2.3-rc1+build.7"), want: "v1.2.3-rc1+build.7"},
		{name: "env injection used when file is missing", body: nil, env: healthTestOtherSHA, want: healthTestOtherSHA},
		{name: "file wins over environment injection", body: stringPtr(healthTestCommit), env: healthTestOtherSHA, want: healthTestCommit},
		{name: "blank file falls through to environment", body: stringPtr("\n \n"), env: healthTestOtherSHA, want: healthTestOtherSHA},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("LOOPFORGE_COMMIT", tc.env)
			path := filepath.Join(t.TempDir(), healthTestCommitKey)
			if tc.body != nil {
				path = writeHealthCommitFile(t, *tc.body)
			}
			if got := resolveHealthCommit(path); got != tc.want {
				t.Fatalf("resolveHealthCommit(%q) = %q, want %q", path, got, tc.want)
			}
		})
	}
}

func stringPtr(s string) *string { return &s }

// LOOPFORGE_COMMIT_FILE is the deployment switch that lets a test or a
// non-default image point at the build metadata; an explicit argument (the
// test seam) still wins over it.
func TestResolveHealthCommitPathPrecedence(t *testing.T) {
	t.Setenv("LOOPFORGE_COMMIT", "")
	fromEnv := writeHealthCommitFile(t, healthTestOtherSHA)
	t.Setenv("LOOPFORGE_COMMIT_FILE", "  "+fromEnv+"  ")
	if got := resolveHealthCommit(""); got != healthTestOtherSHA {
		t.Fatalf("configured LOOPFORGE_COMMIT_FILE = %q, want %q", got, healthTestOtherSHA)
	}
	explicit := writeHealthCommitFile(t, healthTestCommit)
	if got := resolveHealthCommit(explicit); got != healthTestCommit {
		t.Fatalf("explicit path = %q, want %q", got, healthTestCommit)
	}
}

// The console badge relies on every field this test pins: names, JSON types and
// values. status/role/pid predate the badge and must stay backwards compatible.
func TestHealthEndpointContract(t *testing.T) {
	t.Setenv("LOOPFORGE_COMMIT", "")
	t.Setenv("LOOPFORGE_COMMIT_FILE", writeHealthCommitFile(t, healthTestCommit+"\n"))
	h := newHealthTestRouter(t)

	payload, raw, rec := getHealthPayload(t, h, "/api/health")
	if ct := rec.Header().Get("Content-Type"); !strings.HasPrefix(ct, "application/json") {
		t.Fatalf("Content-Type = %q, want application/json", ct)
	}
	if cc := rec.Header().Get("Cache-Control"); cc != "no-store" {
		t.Fatalf("Cache-Control = %q, want no-store", cc)
	}
	wantKeys := []string{"status", "role", "pid", "commit", "startedAt", "uptimeSeconds"}
	for _, key := range wantKeys {
		if _, ok := raw[key]; !ok {
			t.Fatalf("GET /api/health payload is missing %q: %s", key, rec.Body.String())
		}
	}
	if len(raw) != len(wantKeys) {
		t.Fatalf("GET /api/health payload has unexpected fields: %s", rec.Body.String())
	}
	if payload.Status != "ok" {
		t.Fatalf("status = %q, want ok", payload.Status)
	}
	if payload.Role != "api" {
		t.Fatalf("role = %q, want api", payload.Role)
	}
	if payload.PID <= 0 || payload.PID != os.Getpid() {
		t.Fatalf("pid = %d, want this process %d", payload.PID, os.Getpid())
	}
	if payload.Commit != healthTestCommit {
		t.Fatalf("commit = %q, want %q", payload.Commit, healthTestCommit)
	}
	started, err := time.Parse(time.RFC3339, payload.StartedAt)
	if err != nil {
		t.Fatalf("startedAt %q is not RFC3339: %v", payload.StartedAt, err)
	}
	if payload.StartedAt != started.UTC().Format(time.RFC3339) || !strings.HasSuffix(payload.StartedAt, "Z") {
		t.Fatalf("startedAt %q must be UTC RFC3339", payload.StartedAt)
	}
	if payload.UptimeSeconds < 0 {
		t.Fatalf("uptimeSeconds = %d, want >= 0", payload.UptimeSeconds)
	}
	var uptime int64
	if err := json.Unmarshal(raw["uptimeSeconds"], &uptime); err != nil {
		t.Fatalf("uptimeSeconds is not an integer: %v", err)
	}
	var pid int
	if err := json.Unmarshal(raw["pid"], &pid); err != nil {
		t.Fatalf("pid is not an integer: %v", err)
	}
	for _, key := range []string{"status", "role", "commit", "startedAt"} {
		var text string
		if err := json.Unmarshal(raw[key], &text); err != nil {
			t.Fatalf("%s is not a string: %v", key, err)
		}
	}
}

// /runners/health is an alias for the same handler; runners and probes must see
// the same expanded contract, and both must describe the same process.
func TestHealthRunnersAliasContract(t *testing.T) {
	t.Setenv("LOOPFORGE_COMMIT", "")
	t.Setenv("LOOPFORGE_COMMIT_FILE", writeHealthCommitFile(t, healthTestCommit))
	h := newHealthTestRouter(t)

	api, _, _ := getHealthPayload(t, h, "/api/health")
	alias, raw, _ := getHealthPayload(t, h, "/runners/health")
	for _, key := range []string{"status", "role", "pid", "commit", "startedAt", "uptimeSeconds"} {
		if _, ok := raw[key]; !ok {
			t.Fatalf("/runners/health payload is missing %q", key)
		}
	}
	if alias.Status != "ok" || alias.Commit != healthTestCommit {
		t.Fatalf("/runners/health = %+v, want ok/%s", alias, healthTestCommit)
	}
	if alias.StartedAt != api.StartedAt || alias.Commit != api.Commit || alias.PID != api.PID {
		t.Fatalf("/runners/health %+v does not describe the same process as /api/health %+v", alias, api)
	}
	if alias.UptimeSeconds < api.UptimeSeconds {
		t.Fatalf("uptime went backwards: alias=%d api=%d", alias.UptimeSeconds, api.UptimeSeconds)
	}
}

// A missing or blank commit file is a normal local run, not an error: the
// endpoint must stay 200 and report the "dev" sentinel.
func TestHealthFallsBackToDevWithoutBuildMetadata(t *testing.T) {
	t.Setenv("LOOPFORGE_COMMIT", "")
	t.Setenv("LOOPFORGE_COMMIT_FILE", filepath.Join(t.TempDir(), "missing-commit"))
	h := newHealthTestRouter(t)

	payload, _, rec := getHealthPayload(t, h, "/api/health")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	if payload.Commit != "dev" {
		t.Fatalf("commit = %q, want dev", payload.Commit)
	}
}

func TestHealthFallsBackToInjectedCommit(t *testing.T) {
	t.Setenv("LOOPFORGE_COMMIT_FILE", filepath.Join(t.TempDir(), "missing-commit"))
	t.Setenv("LOOPFORGE_COMMIT", "  "+healthTestOtherSHA+"  ")
	h := newHealthTestRouter(t)

	payload, _, _ := getHealthPayload(t, h, "/api/health")
	if payload.Commit != healthTestOtherSHA {
		t.Fatalf("commit = %q, want %q", payload.Commit, healthTestOtherSHA)
	}
}

// The commit is pinned when the server is assembled, so replacing the file
// under a running process cannot silently change the version it reports.
func TestHealthResolvesCommitOnceAtAssembly(t *testing.T) {
	t.Setenv("LOOPFORGE_COMMIT", "")
	path := writeHealthCommitFile(t, healthTestCommit)
	t.Setenv("LOOPFORGE_COMMIT_FILE", path)
	h := newHealthTestRouter(t)

	first, _, _ := getHealthPayload(t, h, "/api/health")
	if first.Commit != healthTestCommit {
		t.Fatalf("commit = %q, want %q", first.Commit, healthTestCommit)
	}
	if err := os.WriteFile(path, []byte(healthTestOtherSHA+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	second, _, _ := getHealthPayload(t, h, "/api/health")
	if second.Commit != healthTestCommit {
		t.Fatalf("commit changed under a running process: %q, want pinned %q", second.Commit, healthTestCommit)
	}
}

// Repeated probes of one process must report the same start time and a
// non-decreasing uptime, which is what the console diffes against.
func TestHealthStartedAtIsStableAndUptimeDoesNotRegress(t *testing.T) {
	t.Setenv("LOOPFORGE_COMMIT", "")
	t.Setenv("LOOPFORGE_COMMIT_FILE", writeHealthCommitFile(t, healthTestCommit))
	h := newHealthTestRouter(t)

	first, _, _ := getHealthPayload(t, h, "/api/health")
	second, _, _ := getHealthPayload(t, h, "/api/health")
	if first.StartedAt != second.StartedAt {
		t.Fatalf("startedAt changed between probes: %q then %q", first.StartedAt, second.StartedAt)
	}
	if second.UptimeSeconds < first.UptimeSeconds {
		t.Fatalf("uptime regressed: %d then %d", first.UptimeSeconds, second.UptimeSeconds)
	}
}

func TestBuildHealthResponseUptimeBoundaries(t *testing.T) {
	startedAt := time.Date(2026, 12, 7, 12, 30, 0, 0, time.FixedZone("CST", 8*60*60))
	cases := []struct {
		name string
		now  time.Time
		want int64
	}{
		{name: "clock stepped backwards is clamped", now: startedAt.Add(-5 * time.Second), want: 0},
		{name: "sub second before start is zero", now: startedAt.Add(-time.Nanosecond), want: 0},
		{name: "same instant", now: startedAt, want: 0},
		{name: "sub second uptime floors", now: startedAt.Add(999 * time.Millisecond), want: 0},
		{name: "one second", now: startedAt.Add(time.Second), want: 1},
		{name: "fifty nine seconds", now: startedAt.Add(59*time.Second + 999*time.Millisecond), want: 59},
		{name: "one hour", now: startedAt.Add(time.Hour), want: 3600},
		{name: "one day and an hour", now: startedAt.Add(25 * time.Hour), want: 90000},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := buildHealthResponse(tc.now, startedAt, healthTestCommit)
			if got.UptimeSeconds != tc.want {
				t.Fatalf("uptimeSeconds = %d, want %d", got.UptimeSeconds, tc.want)
			}
			if got.StartedAt != "2026-12-07T04:30:00Z" {
				t.Fatalf("startedAt = %q, want UTC RFC3339 2026-12-07T04:30:00Z", got.StartedAt)
			}
			if got.Status != "ok" || got.Role != "api" || got.Commit != healthTestCommit {
				t.Fatalf("response = %+v, want ok/api/%s", got, healthTestCommit)
			}
		})
	}
}

func TestBuildHealthResponseNeverLeavesCommitEmpty(t *testing.T) {
	now := time.Now()
	for _, commit := range []string{"", "   ", "\n\t"} {
		got := buildHealthResponse(now, now, commit)
		if got.Commit != "dev" {
			t.Fatalf("commit %q produced %q, want dev", commit, got.Commit)
		}
	}
	if got := buildHealthResponse(now, now, " "+healthTestCommit+" "); got.Commit != healthTestCommit {
		t.Fatalf("commit = %q, want trimmed %q", got.Commit, healthTestCommit)
	}
}
