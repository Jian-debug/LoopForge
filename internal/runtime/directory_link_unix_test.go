//go:build unix

package runtime

import (
	"os"
	"testing"
)

func linkTestDirectory(t *testing.T, target, path string) {
	t.Helper()
	if err := os.Symlink(target, path); err != nil {
		t.Fatal(err)
	}
}
