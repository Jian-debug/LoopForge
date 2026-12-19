package gitwork

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"agentflow/internal/procwatch"
)

func TestWatchCloneWindowsLongPaths(t *testing.T) {
	origin := t.TempDir()
	cacheTestGit(t, origin, "init", "-q", "-b", "main")
	cacheTestGit(t, origin, "config", "core.longpaths", "true")
	name := strings.Repeat("x", 180) + ".txt"
	cacheTestCommit(t, origin, name)

	workspace := filepath.Join(t.TempDir(), strings.Repeat("w", 90))
	if err := os.Mkdir(workspace, 0700); err != nil {
		t.Fatal(err)
	}
	if _, err := WatchClone(context.Background(), workspace, procwatch.Options{}, CloneOptions{}, "--", origin, "."); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(workspace, name)); err != nil {
		t.Fatal(err)
	}
	if out, err := Run(context.Background(), workspace, "status", "--porcelain"); err != nil || out != "" {
		t.Fatalf("status after checkout = %q, %v", out, err)
	}
}
