//go:build !windows

package runtime

import (
	"os"
	"path/filepath"
	"testing"
)

func installRunnerExitDocker(t *testing.T) {
	t.Helper()
	bin := t.TempDir()
	script := `#!/bin/sh
case "$*" in
  *"prctl(36,"*) echo supervised ;;
  *"native CLI supervisor did not stop"*) exit "$LOOPFORGE_TEST_DOCKER_STOP_STATUS" ;;
  *) exit 1 ;;
esac`
	if err := os.WriteFile(filepath.Join(bin, "docker"), []byte(script), 0755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
}
