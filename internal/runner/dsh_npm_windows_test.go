package runner

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestWindowsNPMDSHDiscoveryAndVersion(t *testing.T) {
	node, err := exec.LookPath("node.exe")
	if err != nil {
		t.Skip("Node.js required for npm DSH")
	}
	prefix := t.TempDir()
	pkg := filepath.Join(prefix, "node_modules", "@deepseek-ai", "dsh")
	entry := filepath.Join(pkg, "lib", "dsh entry.js")
	if err := os.MkdirAll(filepath.Dir(entry), 0755); err != nil {
		t.Fatal(err)
	}
	for path, contents := range map[string]string{
		filepath.Join(pkg, "package.json"): `{"name":"@deepseek-ai/dsh","bin":{"dsh":"lib/dsh entry.js"}}`,
		entry:                              `if (process.argv[2] !== "--version") process.exit(1); console.log("0.2.2-test")`,
	} {
		if err := os.WriteFile(path, []byte(contents), 0600); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", prefix+string(os.PathListSeparator)+filepath.Dir(node))
	t.Setenv("APPDATA", t.TempDir())
	path, ok := lookupCLI("dsh")
	if !ok || path != entry {
		t.Fatalf("discovery = %q, %v", path, ok)
	}
	if version := probeVersion(context.Background(), path, nil); version != "0.2.2-test" {
		t.Fatalf("version = %q", version)
	}
	if _, ok := lookupCLI(filepath.Join(prefix, "other.js")); ok {
		t.Fatal("accepted unrelated script")
	}
	native := filepath.Join(prefix, "dsh.exe")
	if err := os.WriteFile(native, nil, 0600); err != nil {
		t.Fatal(err)
	}
	if path, ok := lookupCLI("dsh"); !ok || path != native {
		t.Fatalf("native precedence = %q", path)
	}
}
