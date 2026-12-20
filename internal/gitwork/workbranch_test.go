package gitwork

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestWorkBranchHandshakeRetry(t *testing.T) {
	for _, tt := range []struct {
		name      string
		message   string
		wantCalls int
	}{
		{"recovered", "schannel: failed to receive handshake, SSL/TLS connection failed", 2},
		{"persistent", "schannel: failed to receive handshake, SSL/TLS connection failed", 3},
		{"cancelled", "schannel: failed to receive handshake, SSL/TLS connection failed", 1},
		{"certificate", "schannel: SEC_E_UNTRUSTED_ROOT", 1},
		{"forbidden", "The requested URL returned error: 403", 1},
	} {
		t.Run(tt.name, func(t *testing.T) {
			calls := 0
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			ctx = WithWorkspaceExecutor(ctx, func(_ context.Context, _ string, cmd WorkspaceCommand) (string, error) {
				calls++
				if !slices.Equal(cmd.Args, []string{"ls-remote", "--heads", "origin", "refs/heads/topic"}) {
					t.Fatalf("unexpected command: %q", cmd.Args)
				}
				if tt.name == "cancelled" {
					cancel()
				}
				if tt.name == "recovered" && calls == 2 {
					return "abc\trefs/heads/topic", nil
				}
				return "", errors.New(tt.message)
			})
			err := RequireNewRemoteWorkBranch(ctx, t.TempDir(), "topic")
			if calls != tt.wantCalls || err == nil {
				t.Fatalf("calls=%d err=%v", calls, err)
			}
			switch tt.name {
			case "recovered":
				if !errors.Is(err, ErrWorkBranchExists) {
					t.Fatal(err)
				}
			case "cancelled":
				if !errors.Is(err, context.Canceled) {
					t.Fatal(err)
				}
			default:
				if !strings.Contains(err.Error(), tt.message) {
					t.Fatal(err)
				}
			}
		})
	}
}

func TestStageChangesEmptyAndExcludedCheckouts(t *testing.T) {
	for _, tracked := range []bool{false, true} {
		name := "empty"
		if tracked {
			name = "only-excluded-tracked-files"
		}
		t.Run(name, func(t *testing.T) {
			workspace := t.TempDir()
			ctx := context.Background()
			if _, err := C(ctx, workspace, "init", "-q"); err != nil {
				t.Fatal(err)
			}
			path := filepath.Join(workspace, "config", "mcporter.json")
			if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(path, []byte("original"), 0o600); err != nil {
				t.Fatal(err)
			}
			if tracked {
				if _, err := C(ctx, workspace, "add", "config/mcporter.json"); err != nil {
					t.Fatal(err)
				}
			}
			if _, err := C(ctx, workspace, "-c", "user.name=Test", "-c", "user.email=test@example.com", "commit", "--allow-empty", "-qm", "baseline"); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(path, []byte("changed"), 0o600); err != nil {
				t.Fatal(err)
			}
			if err := StageChanges(workspace); err != nil {
				t.Fatal(err)
			}
			staged, err := C(ctx, workspace, "diff", "--cached", "--name-only")
			if err != nil || strings.TrimSpace(staged) != "" {
				t.Fatalf("excluded content was staged: %q, %v", staged, err)
			}
			// A new source file must still be staged in either checkout.
			if err := os.WriteFile(filepath.Join(workspace, "source.txt"), []byte("source"), 0o600); err != nil {
				t.Fatal(err)
			}
			if err := StageChanges(workspace); err != nil {
				t.Fatal(err)
			}
			// Preserve tracked updates and deletions, including the last source.
			if _, err := C(ctx, workspace, "-c", "user.name=Test", "-c", "user.email=test@example.com", "commit", "-qm", "source"); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(workspace, "source.txt"), []byte("updated"), 0o600); err != nil {
				t.Fatal(err)
			}
			if err := StageChanges(workspace); err != nil {
				t.Fatal(err)
			}
			if _, err := C(ctx, workspace, "diff", "--cached", "--exit-code"); err == nil {
				t.Fatal("source update was not staged")
			}
			if err := os.Remove(filepath.Join(workspace, "source.txt")); err != nil {
				t.Fatal(err)
			}
			if err := StageChanges(workspace); err != nil {
				t.Fatal(err)
			}
			deleted, err := C(ctx, workspace, "diff", "--cached", "--name-status")
			if err != nil || strings.TrimSpace(deleted) != "D\tsource.txt" {
				t.Fatalf("source deletion was not staged correctly: %q, %v", deleted, err)
			}
		})
	}
}

func workBranchGit(t *testing.T, dir string, args ...string) string {
	t.Helper()
	out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v: %s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

func workBranchFixture(t *testing.T) (string, string) {
	t.Helper()
	root := t.TempDir()
	source, remote, checkout := filepath.Join(root, "source"), filepath.Join(root, "remote.git"), filepath.Join(root, "checkout")
	if err := os.Mkdir(source, 0o700); err != nil {
		t.Fatal(err)
	}
	workBranchGit(t, source, "init", "-q", "-b", "main")
	workBranchGit(t, source, "config", "user.name", "Test")
	workBranchGit(t, source, "config", "user.email", "test@example.com")
	if err := os.WriteFile(filepath.Join(source, "README.md"), []byte("baseline\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	workBranchGit(t, source, "add", "README.md")
	workBranchGit(t, source, "commit", "-qm", "baseline")
	workBranchGit(t, source, "branch", "feature/existing")
	workBranchGit(t, root, "clone", "-q", "--bare", source, remote)
	workBranchGit(t, root, "clone", "-q", remote, checkout)
	workBranchGit(t, checkout, "checkout", "-q", "feature/existing")
	workBranchGit(t, checkout, "config", "user.name", "Test")
	workBranchGit(t, checkout, "config", "user.email", "test@example.com")
	return remote, checkout
}

func TestWorkBranchCommitUsesUserContentConversions(t *testing.T) {
	global := filepath.Join(t.TempDir(), "gitconfig")
	t.Setenv("GIT_CONFIG_GLOBAL", global)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	remote, checkout := workBranchFixture(t)
	workBranchGit(t, checkout, "config", "--global", "core.autocrlf", "true")
	workBranchGit(t, checkout, "config", "--global", "filter.tidy.clean", "git stripspace")
	workBranchGit(t, checkout, "config", "--global", "filter.tidy.smudge", "git stripspace")
	workBranchGit(t, checkout, "config", "--global", "filter.tidy.required", "true")
	ignore := filepath.Join(t.TempDir(), "ignore")
	if err := os.WriteFile(ignore, []byte("local.tmp\n"), 0600); err != nil {
		t.Fatal(err)
	}
	workBranchGit(t, checkout, "config", "--global", "core.excludesFile", ignore)
	if err := os.WriteFile(filepath.Join(checkout, "local.tmp"), []byte("ignored"), 0600); err != nil {
		t.Fatal(err)
	}
	for name, data := range map[string]string{".gitattributes": "*.trim -text filter=tidy\n", "notes.trim": "clean me   \n\n", "lines.txt": "first\r\nsecond\r\n"} {
		if err := os.WriteFile(filepath.Join(checkout, name), []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	sha, err := PushExistingWorkBranch(t.Context(), checkout, "feature/existing", "publish converted files")
	if err != nil || sha == "" {
		t.Fatalf("push: %q, %v", sha, err)
	}
	for name, want := range map[string]string{"notes.trim": "clean me\n", "lines.txt": "first\nsecond\n"} {
		out, err := exec.Command("git", "--git-dir="+remote, "cat-file", "blob", sha+":"+name).Output()
		if err != nil || string(out) != want {
			t.Fatalf("published blob %s: %q, %v", name, out, err)
		}
	}
	if out := workBranchGit(t, checkout, "ls-tree", "--name-only", sha, "local.tmp"); out != "" {
		t.Fatalf("globally ignored file was committed: %q", out)
	}
	path := filepath.Join(checkout, "notes.trim")
	if err := os.Chtimes(path, time.Unix(1234567890, 0), time.Unix(1234567890, 0)); err != nil {
		t.Fatal(err)
	}
	check := func(wantNormalEdit bool) {
		t.Helper()
		work, err := DetectUndeliveredWork(checkout)
		if err != nil || !slices.Equal(work.UncertainPaths, []string{"notes.trim"}) || strings.Contains(string(work.Diff), "notes.trim") || strings.Contains(string(work.Diff), "local.tmp") {
			t.Fatalf("unexpected recovery data: %+v, %v", work, err)
		}
		if strings.Contains(string(work.Diff), "+ordinary edit") != wantNormalEdit {
			t.Fatalf("ordinary file patch = %q", work.Diff)
		}
	}
	check(false)
	if err := os.WriteFile(path, []byte("real filtered edit  \n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(checkout, "lines.txt"), []byte("ordinary edit\n"), 0600); err != nil {
		t.Fatal(err)
	}
	check(true)
	workBranchGit(t, checkout, "add", "notes.trim", "lines.txt")
	workBranchGit(t, checkout, "commit", "-qm", "local delivery")
	if err := os.WriteFile(path, []byte("additional unstaged bytes  \n"), 0600); err != nil {
		t.Fatal(err)
	}
	work, err := DetectUndeliveredWork(checkout)
	if err != nil || work.UnpushedCommits != 1 || !slices.Equal(work.UncertainPaths, []string{"notes.trim"}) || !strings.Contains(string(work.Diff), "+real filtered edit\n") || !strings.Contains(string(work.Diff), "+ordinary edit") || strings.Contains(string(work.Diff), "additional unstaged bytes") {
		t.Fatalf("lost committed recovery data: %+v, %v", work, err)
	}
	fresh := t.TempDir()
	workBranchGit(t, fresh, "clone", "-q", "--branch", "feature/existing", remote, ".")
	cmd := exec.Command("git", "-C", fresh, "apply", "--index", "-")
	cmd.Stdin = strings.NewReader(string(work.Diff))
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("apply recovery patch: %s %v", out, err)
	}
	if got := workBranchGit(t, fresh, "show", ":notes.trim"); got != "real filtered edit" {
		t.Fatalf("recovered filtered file = %q", got)
	}
	// Remove the filtered file in a clean clone: the deletion itself
	// is fully recoverable even with an external clean driver.
	workBranchGit(t, fresh, "reset", "--hard", "HEAD")
	if err := os.Remove(filepath.Join(fresh, "notes.trim")); err != nil {
		t.Fatal(err)
	}
	deletion, err := DetectUndeliveredWork(fresh)
	if err != nil || len(deletion.UncertainPaths) != 0 || len(deletion.Files) != 1 || deletion.Files[0].Status != "D" {
		t.Fatalf("filtered deletion: %+v, %v", deletion, err)
	}
	workBranchGit(t, fresh, "checkout", "HEAD", "--", "notes.trim")
	cmd = exec.Command("git", "-C", fresh, "apply", "--index", "-")
	cmd.Stdin = strings.NewReader(string(deletion.Diff))
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("apply deletion patch: %s %v", out, err)
	}
	if _, err := os.Stat(filepath.Join(fresh, "notes.trim")); !os.IsNotExist(err) {
		t.Fatalf("filtered file remained: %v", err)
	}
}

func TestRecoveryWithoutConfiguredDriverKeepsWorkingCopy(t *testing.T) {
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	t.Setenv("GIT_CONFIG_GLOBAL", filepath.Join(t.TempDir(), "empty"))
	remote, checkout := workBranchFixture(t)
	for name, value := range map[string]string{".gitattributes": "*.optional filter=unused-driver\n", "note.optional": "before\n"} {
		if err := os.WriteFile(filepath.Join(checkout, name), []byte(value), 0600); err != nil {
			t.Fatal(err)
		}
	}
	workBranchGit(t, checkout, "add", ".gitattributes", "note.optional")
	workBranchGit(t, checkout, "commit", "-qm", "optional conversion")
	workBranchGit(t, checkout, "push", "origin", "feature/existing")
	workBranchGit(t, checkout, "update-index", "--split-index")
	if err := os.WriteFile(filepath.Join(checkout, "note.optional"), []byte("after\n"), 0600); err != nil {
		t.Fatal(err)
	}
	work, err := DetectUndeliveredWork(checkout)
	if err != nil || len(work.UncertainPaths) != 0 || len(work.Files) != 1 {
		t.Fatalf("recovery: %+v, %v", work, err)
	}
	fresh := t.TempDir()
	workBranchGit(t, fresh, "clone", "-q", "--branch", "feature/existing", remote, ".")
	cmd := exec.Command("git", "-C", fresh, "apply", "--index", "-")
	cmd.Stdin = strings.NewReader(string(work.Diff))
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("apply: %s, %v", out, err)
	}
	if got := workBranchGit(t, fresh, "show", ":note.optional"); got != "after" {
		t.Fatalf("recovered %q", got)
	}
}

func TestExistingWorkBranchPushAndPull(t *testing.T) {
	remote, checkout := workBranchFixture(t)
	if err := os.WriteFile(filepath.Join(checkout, "feature.txt"), []byte("continued\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	head, err := PushExistingWorkBranch(context.Background(), checkout, "feature/existing", "continue existing work")
	if err != nil || head == "" {
		t.Fatalf("push: head=%q err=%v", head, err)
	}
	if got := workBranchGit(t, remote, "rev-parse", "refs/heads/feature/existing"); got != head {
		t.Fatalf("remote head=%s want %s", got, head)
	}
	if branches := workBranchGit(t, remote, "for-each-ref", "--format=%(refname)", "refs/heads/"); strings.Count(branches, "\n") != 1 {
		t.Fatalf("strict continuation created another branch: %s", branches)
	}
	if got, err := PullExistingWorkBranch(context.Background(), checkout, "feature/existing"); err != nil || got != "" {
		t.Fatalf("unchanged pull: head=%q err=%v", got, err)
	}
}

func TestPullWorkBranchKeepsShallowCheckoutWithKnownHistory(t *testing.T) {
	const branch = "feature/existing"
	remote, peer := workBranchFixture(t)
	cacheTestCommit(t, peer, "shared.txt")
	workBranchGit(t, peer, "push", "-q", "origin", branch)
	checkout := t.TempDir()
	workBranchGit(t, checkout, "clone", "-q", "--no-local", "--depth=1", "--branch", branch, remote, ".")

	pull := func() string {
		t.Helper()
		head, err := PullWorkBranch(t.Context(), checkout, branch)
		if err != nil {
			t.Fatal(err)
		}
		if shallow := workBranchGit(t, checkout, "rev-parse", "--is-shallow-repository"); shallow != "true" {
			t.Fatal("pull fetched older history despite having the commits it needed")
		}
		return head
	}
	if head := pull(); head != "" {
		t.Fatalf("unchanged work branch moved to %s", head)
	}
	advanced := cacheTestCommit(t, peer, "advanced.txt")
	workBranchGit(t, peer, "push", "-q", "origin", branch)
	if head := pull(); head != advanced {
		t.Fatalf("fast-forward = %s, want %s", head, advanced)
	}

	local := cacheTestCommit(t, checkout, "local.txt")
	if head := pull(); head != "" {
		t.Fatalf("local branch was ahead but moved to %s", head)
	}
	diverged := cacheTestCommit(t, peer, "peer.txt")
	workBranchGit(t, peer, "push", "-q", "origin", branch)
	if head := pull(); head == "" || head == local {
		t.Fatalf("local commit was not rebased: HEAD = %s", head)
	}
	if parent := workBranchGit(t, checkout, "rev-parse", "HEAD^"); parent != diverged {
		t.Fatalf("rebase parent = %s, want %s", parent, diverged)
	}
	if got := workBranchGit(t, checkout, "show", "HEAD:local.txt"); got != "local.txt" {
		t.Fatalf("local work was lost in the rebase: %q", got)
	}
}

func TestPullWorkBranchRestoresHistoryForAnOlderFork(t *testing.T) {
	const branch = "feature/existing"
	remote, peer := workBranchFixture(t)
	remoteHead := cacheTestCommit(t, peer, "peer.txt")
	workBranchGit(t, peer, "push", "-q", "origin", branch)
	workBranchGit(t, peer, "checkout", "-q", "main")
	cacheTestCommit(t, peer, "new-base.txt")
	workBranchGit(t, peer, "push", "-q", "origin", "main")
	checkout := t.TempDir()
	workBranchGit(t, checkout, "clone", "-q", "--no-local", "--depth=1", "--branch", "main", remote, ".")
	workBranchGit(t, checkout, "checkout", "-qb", branch)
	cacheTestCommit(t, checkout, "local.txt")

	if head, err := PullExistingWorkBranch(t.Context(), checkout, branch); err != nil || head == "" {
		t.Fatalf("pull against older fork: head=%q err=%v", head, err)
	}
	if shallow := workBranchGit(t, checkout, "rev-parse", "--is-shallow-repository"); shallow != "false" {
		t.Fatal("pull failed to retrieve the common history")
	}
	workBranchGit(t, checkout, "merge-base", "--is-ancestor", remoteHead, "HEAD")
	if got := workBranchGit(t, checkout, "show", "HEAD:local.txt"); got != "local.txt" {
		t.Fatalf("local work was lost in the rebase: %q", got)
	}
}

func TestExistingWorkBranchNeverRecreatesMissingRemote(t *testing.T) {
	for _, tagOnly := range []bool{false, true} {
		t.Run(map[bool]string{false: "deleted", true: "same-named tag"}[tagOnly], func(t *testing.T) {
			remote, checkout := workBranchFixture(t)
			sha := workBranchGit(t, remote, "rev-parse", "refs/heads/feature/existing")
			workBranchGit(t, remote, "update-ref", "-d", "refs/heads/feature/existing")
			if tagOnly {
				workBranchGit(t, remote, "update-ref", "refs/tags/feature/existing", sha)
			}
			if err := os.WriteFile(filepath.Join(checkout, "feature.txt"), []byte("local work\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			if _, err := PullExistingWorkBranch(context.Background(), checkout, "feature/existing"); err == nil {
				t.Fatal("strict pull accepted a missing remote head")
			}
			if _, err := PushExistingWorkBranch(context.Background(), checkout, "feature/existing", "must fail"); err == nil {
				t.Fatal("strict push accepted a missing remote head")
			}
			if _, ok := RevParse(context.Background(), remote, "refs/heads/feature/existing"); ok {
				t.Fatal("strict synchronization recreated the deleted remote branch")
			}
			if _, err := os.Stat(filepath.Join(checkout, "feature.txt")); err != nil {
				t.Fatal("failed strict synchronization lost local work")
			}
		})
	}
}

func TestExistingWorkBranchRejectsNonFastForward(t *testing.T) {
	remote, checkout := workBranchFixture(t)
	peer := filepath.Join(t.TempDir(), "peer")
	workBranchGit(t, filepath.Dir(peer), "clone", "-q", "--branch", "feature/existing", remote, peer)
	workBranchGit(t, peer, "config", "user.name", "Peer")
	workBranchGit(t, peer, "config", "user.email", "peer@example.com")
	if err := os.WriteFile(filepath.Join(peer, "peer.txt"), []byte("peer work\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	workBranchGit(t, peer, "add", "peer.txt")
	workBranchGit(t, peer, "commit", "-qm", "peer work")
	workBranchGit(t, peer, "push", "-q", "origin", "feature/existing")
	remoteHead := workBranchGit(t, remote, "rev-parse", "refs/heads/feature/existing")
	if err := os.WriteFile(filepath.Join(checkout, "local.txt"), []byte("local work\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := PushExistingWorkBranch(context.Background(), checkout, "feature/existing", "local work"); err == nil || !strings.Contains(err.Error(), "拒绝覆盖") {
		t.Fatalf("expected non-fast-forward rejection, got %v", err)
	}
	if got := workBranchGit(t, remote, "rev-parse", "refs/heads/feature/existing"); got != remoteHead {
		t.Fatal("strict push overwrote peer history")
	}
	if _, err := PullExistingWorkBranch(context.Background(), checkout, "feature/existing"); err != nil {
		t.Fatalf("pull should rebase independent local work: %v", err)
	}
	if _, err := PushExistingWorkBranch(context.Background(), checkout, "feature/existing", "after pull"); err != nil {
		t.Fatalf("rebased work should fast-forward: %v", err)
	}
}

func TestExistingWorkBranchLeaseRejectsConcurrentDeletion(t *testing.T) {
	remote, checkout := workBranchFixture(t)
	if err := os.WriteFile(filepath.Join(checkout, "local.txt"), []byte("local work\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	// Git invokes pre-push after discovering the remote. Removing the ref
	// here simulates a deletion between the strict preflight and update.
	hook := "#!/bin/sh\ngit --git-dir='" + strings.ReplaceAll(remote, "'", "'\\''") + "' update-ref -d refs/heads/feature/existing\n"
	if err := os.WriteFile(filepath.Join(checkout, ".git", "hooks", "pre-push"), []byte(hook), 0o700); err != nil {
		t.Fatal(err)
	}
	if _, err := PushExistingWorkBranch(context.Background(), checkout, "feature/existing", "local work"); err == nil {
		t.Fatal("strict push accepted a remote deleted during the push")
	}
	if _, ok := RevParse(context.Background(), remote, "refs/heads/feature/existing"); ok {
		t.Fatal("strict push recreated a concurrently deleted remote branch")
	}
}

func TestDefaultWorkBranchMayStillBeCreated(t *testing.T) {
	remote, checkout := workBranchFixture(t)
	workBranchGit(t, remote, "update-ref", "-d", "refs/heads/feature/existing")
	if _, err := PullWorkBranch(context.Background(), checkout, "feature/existing"); err != nil {
		t.Fatalf("default pull should tolerate a not-yet-published branch: %v", err)
	}
	if err := os.WriteFile(filepath.Join(checkout, "generated.txt"), []byte("new issue work\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := PushWorkBranch(context.Background(), checkout, "feature/existing", "publish generated branch"); err != nil {
		t.Fatalf("default generated work branch should publish: %v", err)
	}
	if _, ok := RevParse(context.Background(), remote, "refs/heads/feature/existing"); !ok {
		t.Fatal("default push no longer creates generated work branches")
	}
}
