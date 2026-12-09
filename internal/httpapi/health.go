package httpapi

import (
	"os"
	"strings"
	"time"
)

// processStartedAt is captured once, at package init and therefore before the
// database and the HTTP listener come up, so /api/health can report how long
// this process has been running. It is deliberately kept in the local
// representation instead of calling .UTC(): that would strip the monotonic
// clock reading and let a wall-clock change (NTP step, manual clock set) make
// uptimeSeconds jump backwards. Only the formatted startedAt is converted.
var processStartedAt = time.Now()

// healthResponse is the public payload of GET /api/health, shared by the
// runner alias /runners/health. status/role/pid are the original contract;
// commit/startedAt/uptimeSeconds were added with the console version badge.
// The JSON names are part of the API contract: see docs/api/openapi.yaml
// (Health) and the delivered api-after.json.
type healthResponse struct {
	Status        string `json:"status"`
	Role          string `json:"role"`
	PID           int    `json:"pid"`
	Commit        string `json:"commit"`
	StartedAt     string `json:"startedAt"`
	UptimeSeconds int64  `json:"uptimeSeconds"`
}

// resolveHealthCommit reports the revision this binary was built from. A
// commit file wins over the LOOPFORGE_COMMIT environment variable so a
// published image (the Dockerfile writes /app/loopforge-commit) reports what
// was actually built instead of whatever the runtime environment claims.
//
// An explicit path (used by tests) wins over LOOPFORGE_COMMIT_FILE, which wins
// over the image default. A missing or blank source is not an error: a local
// run without build metadata reports "dev". Contents are trimmed but otherwise
// returned verbatim; the console renders them as text, never as HTML.
//
// This is intentionally separate from commitSource()/buildCommit() in
// studio.go, which read the environment first and only accept hex SHAs for the
// static corner label. Reordering that behaviour is out of scope here.
func resolveHealthCommit(path string) string {
	if strings.TrimSpace(path) == "" {
		path = strings.TrimSpace(os.Getenv("LOOPFORGE_COMMIT_FILE"))
	}
	if strings.TrimSpace(path) == "" {
		path = defaultBuildCommitFile
	}
	if body, err := os.ReadFile(path); err == nil {
		if raw := strings.TrimSpace(string(body)); raw != "" {
			return raw
		}
	}
	if raw := strings.TrimSpace(os.Getenv("LOOPFORGE_COMMIT")); raw != "" {
		return raw
	}
	return "dev"
}

// buildHealthResponse stamps the process facts into the wire format. now and
// startedAt are arguments so tests can cover the boundary cases without
// sleeping or depending on the wall clock: uptime is whole seconds, floored,
// and clamped at zero so a backwards clock change can never produce a negative
// value. commit is never empty in the payload.
func buildHealthResponse(now, startedAt time.Time, commit string) healthResponse {
	uptime := int64(now.Sub(startedAt) / time.Second)
	if uptime < 0 {
		uptime = 0
	}
	commit = strings.TrimSpace(commit)
	if commit == "" {
		commit = "dev"
	}
	return healthResponse{
		Status:        "ok",
		Role:          "api",
		PID:           os.Getpid(),
		Commit:        commit,
		StartedAt:     startedAt.UTC().Format(time.RFC3339),
		UptimeSeconds: uptime,
	}
}
