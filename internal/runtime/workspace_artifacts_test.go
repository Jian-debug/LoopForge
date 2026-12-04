package runtime

import (
	"agentflow/internal/domain"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

func TestWriteArtifactInputAcrossNodes(t *testing.T) {
	root := t.TempDir()
	const input = ".agentflow/inputs/implement/implementation.md"
	target := filepath.Join(root, filepath.FromSlash(input))
	write := func(content, digest string) error {
		return WriteArtifactInput(root, input, digest, strings.NewReader(content))
	}
	for _, content := range []string{"first", "first", "upstream revision"} {
		if err := write(content, WorkspaceContentSHA(content)); err != nil {
			t.Fatalf("materialize %q: %v", content, err)
		}
	}
	if err := write("inline revision", ""); err != nil {
		t.Fatalf("materialize legacy inline input: %v", err)
	}
	if err := write("partial download", WorkspaceContentSHA("expected")); err == nil {
		t.Fatal("accepted corrupt transfer")
	}
	got, err := os.ReadFile(target)
	if err != nil || string(got) != "inline revision" {
		t.Fatalf("last valid input = %q, %v", got, err)
	}
	info, err := os.Stat(target)
	if err != nil || info.Mode().Perm()&0222 != 0 {
		t.Fatalf("published input is not read-only: %v, %v", info, err)
	}
	files, err := os.ReadDir(filepath.Dir(target))
	if err != nil || len(files) != 1 {
		t.Fatalf("unexpected handoff files: %v, %v", files, err)
	}
}

func TestWriteArtifactInputPreservesPreviousLinks(t *testing.T) {
	root := t.TempDir()
	const input = ".agentflow/inputs/implement/implementation.md"
	if err := WriteArtifactInput(root, input, "", strings.NewReader("before")); err != nil {
		t.Fatal(err)
	}
	previous := filepath.Join(root, "previous.md")
	if err := os.Link(filepath.Join(root, filepath.FromSlash(input)), previous); err != nil {
		t.Fatal(err)
	}
	if err := WriteArtifactInput(root, input, "", strings.NewReader("after")); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(previous)
	if err != nil || string(got) != "before" {
		t.Fatalf("previous link = %q, %v", got, err)
	}
	info, err := os.Stat(previous)
	if err != nil || info.Mode().Perm()&0222 != 0 {
		t.Fatalf("changed attributes of previous link: %v, %v", info, err)
	}
}

func TestRestoreMissingArtifactsPreservesExistingAndRaces(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "change-report.md"), []byte("new group edits"), 0644); err != nil {
		t.Fatal(err)
	}
	files := []domain.WorkspaceArtifactFile{{Path: "docs/design.md", Content: "archived design", SHA256: WorkspaceContentSHA("archived design")}, {Path: "change-report.md", Content: "old report", SHA256: WorkspaceContentSHA("old report")}}
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := RestoreMissingWorkspaceArtifacts(root, files); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	for name, want := range map[string]string{"docs/design.md": "archived design", "change-report.md": "new group edits"} {
		got, err := os.ReadFile(filepath.Join(root, name))
		if err != nil || string(got) != want {
			t.Fatalf("%s: %s %v", name, got, err)
		}
	}
	again, err := RestoreMissingWorkspaceArtifacts(root, files)
	if err != nil || len(again) != 0 {
		t.Fatalf("not idempotent: %v %v", again, err)
	}
}
func TestRestoreMissingArtifactsRejectsUnsafeAndCorruptFiles(t *testing.T) {
	for _, path := range []string{"../escape", "/tmp/escape", ".git/config", "sub/.env"} {
		t.Run(path, func(t *testing.T) {
			root := t.TempDir()
			_, err := RestoreMissingWorkspaceArtifacts(root, []domain.WorkspaceArtifactFile{{Path: path, Content: "x", SHA256: WorkspaceContentSHA("x")}})
			if err == nil {
				t.Fatal("unsafe path accepted")
			}
		})
	}
	root := t.TempDir()
	_, err := RestoreMissingWorkspaceArtifacts(root, []domain.WorkspaceArtifactFile{{Path: "first.md", Content: "valid", SHA256: WorkspaceContentSHA("valid")}, {Path: "bad.md", Content: "corrupted", SHA256: WorkspaceContentSHA("original")}})
	if err == nil {
		t.Fatal("bad digest accepted")
	}
	if _, err := os.Stat(filepath.Join(root, "first.md")); !os.IsNotExist(err) {
		t.Fatal("validation made a partial write")
	}
	outside := t.TempDir()
	if err := os.Symlink(outside, filepath.Join(root, "link")); err != nil {
		t.Fatal(err)
	}
	_, _ = RestoreMissingWorkspaceArtifacts(root, []domain.WorkspaceArtifactFile{{Path: "link/report.md", Content: "x", SHA256: WorkspaceContentSHA("x")}})
	if _, err := os.Stat(filepath.Join(outside, "report.md")); !os.IsNotExist(err) {
		t.Fatal("escaped through symlink")
	}
}
