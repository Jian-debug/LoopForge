package gitwork

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestOfflineWorkspaceGitOverridesFSMonitor(t *testing.T) {
	dir := t.TempDir()
	cvSRunGit(t, "init", "-q", dir)
	cvSRunGit(t, "-C", dir, "config", "core.fsmonitor", "true")
	t.Setenv("GIT_DIR", filepath.Join(t.TempDir(), "unused.git"))
	t.Setenv("GIT_CONFIG_COUNT", "1")
	t.Setenv("GIT_CONFIG_KEY_0", "core.fsmonitor")
	t.Setenv("GIT_CONFIG_VALUE_0", "true")

	out, err := RunOfflineWorkspaceGit(t.Context(), dir, "config", "--get", "core.fsmonitor")
	if err != nil || string(out) != "\n" {
		t.Fatalf("offline Git fsmonitor setting = %q, err = %v", out, err)
	}
}

func TestWorkspaceInspectionSupportsLinkedCheckout(t *testing.T) {
	_, mainCheckout := workBranchFixture(t)
	root := filepath.Dir(mainCheckout)
	linked := filepath.Join(root, "linked-inspection")
	workBranchGit(t, mainCheckout, "worktree", "add", "-q", "-b", "linked-inspection", linked, "origin/main")
	ctx := WithWorkspaceCheckoutRoot(t.Context(), root)
	if err := RecordBaselineContext(ctx, linked, "main"); err != nil {
		t.Fatal(err)
	}
	if WorkspaceHasRepoWork(ctx, linked) {
		t.Fatal("clean linked checkout has workspace changes")
	}
	if err := os.WriteFile(filepath.Join(linked, "notes.txt"), []byte("notes\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if !WorkspaceHasRepoWork(ctx, linked) {
		t.Fatal("workspace inspection missed the untracked file")
	}
	inventory, err := PatchInventoryContext(ctx, linked)
	if err != nil || !strings.Contains(string(inventory), "notes.txt") {
		t.Fatalf("linked checkout inventory = %q, err = %v", inventory, err)
	}
}

func TestInspectionKeepsCheckoutConfigOutOfContentCommands(t *testing.T) {
	_, checkout := workBranchFixture(t)
	workBranchGit(t, checkout, "config", "filter.custom.clean", "unused-in-inspection")
	w, err := openWorkspaceInspection(t.Context(), checkout)
	if err != nil {
		t.Fatal(err)
	}
	defer w.close()
	if _, err := w.git(nil, "status", "--porcelain"); err != nil {
		t.Fatal(err)
	}
	if !w.filterDrivers["custom"] || w.contentDir == "" || w.contentDir == filepath.Join(checkout, ".git") {
		t.Fatal("missing isolated Git directory or conversion metadata")
	}
	raw, err := os.ReadFile(filepath.Join(w.contentDir, "config"))
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), "filter") || strings.Contains(strings.Join(w.contentOptions, "\n"), "unused-in-inspection") {
		t.Fatal("inspection retained an executable conversion setting")
	}
}

func TestWorkspaceInspectionRejectsMetadataOutsideRun(t *testing.T) {
	root := t.TempDir()
	other := t.TempDir()
	cvSRunGit(t, "init", "-q", other)
	if err := os.WriteFile(filepath.Join(root, ".git"), []byte("gitdir: "+filepath.Join(other, ".git")+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := RunOfflineWorkspaceGit(t.Context(), root, "status", "--porcelain"); err == nil {
		t.Fatal("workspace inspection accepted Git metadata outside its root")
	}
}

func TestWorkspaceStatusAndHandoffDetectDirtySubmodule(t *testing.T) {
	sub, _ := workBranchFixture(t)
	_, checkout := workBranchFixture(t)
	workBranchGit(t, checkout, "-c", "protocol.file.allow=always", "submodule", "add", "-q", sub, "child")
	workBranchGit(t, checkout, "commit", "-qm", "add submodule")
	workBranchGit(t, checkout, "push", "origin", "feature/existing")
	if err := RecordBaselineContext(t.Context(), checkout, "feature/existing"); err != nil {
		t.Fatal(err)
	}
	check := func(dirty bool) {
		t.Helper()
		status, err := ReadWorkspaceStatus(t.Context(), checkout)
		if err != nil || (len(status) > 0) != dirty || (dirty && string(status) != " M child\x00") || WorkspaceHasRepoWork(t.Context(), checkout) != dirty {
			t.Fatalf("dirty=%t status=%q err=%v", dirty, status, err)
		}
		inventory, err := PatchInventoryContext(t.Context(), checkout)
		if err != nil || (len(inventory) > 0) != dirty || dirty && !strings.Contains(string(inventory), "M\tchild\t") {
			t.Fatalf("dirty=%t handoff=%q err=%v", dirty, inventory, err)
		}
		recovery, err := DetectUndeliveredWorkContext(t.Context(), checkout)
		if err != nil || (len(recovery.UncertainPaths) != 0) != dirty || dirty && recovery.UncertainPaths[0] != "child" {
			t.Fatalf("dirty=%t recovery paths=%v err=%v", dirty, recovery.UncertainPaths, err)
		}
	}
	check(false)
	file := filepath.Join(checkout, "child", "README.md")
	if err := os.WriteFile(file, []byte("edited inside child\n"), 0600); err != nil {
		t.Fatal(err)
	}
	check(true)
	workBranchGit(t, filepath.Dir(file), "restore", "README.md")
	check(false)
	workBranchGit(t, checkout, "submodule", "deinit", "-f", "--", "child")
	check(false)
}
