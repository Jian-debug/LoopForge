package runner

import (
	"runtime"
	"slices"
	"testing"
)

func TestPreferWindowsLocalCodexMXC(t *testing.T) {
	for _, tc := range []struct {
		driver, provider, subcommand string
		localCodex                   bool
	}{
		{"local", "codex", "exec", true}, {"local", "codex", "app-server", true},
		{"docker", "codex", "exec", false}, {"local", "agy", "exec", false}, {"local", "codex", "login", false},
	} {
		args := []string{tc.provider, tc.subcommand, "-c", "keep=true"}
		want := slices.Clone(args)
		if runtime.GOOS == "windows" && tc.localCodex {
			want = slices.Insert(want, 2, "-c", "features.prefer_mxc=true")
		}
		if got := preferWindowsLocalCodexMXC(tc.driver, tc.provider, args); !slices.Equal(got, want) {
			t.Errorf("%s %s %s: got %q, want %q", tc.driver, tc.provider, tc.subcommand, got, want)
		}
	}
}
