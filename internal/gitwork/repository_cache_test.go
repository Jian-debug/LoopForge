package gitwork

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"testing"
	"time"

	"agentflow/internal/procwatch"
)

func cacheTestGit(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	cmd.Env = append(os.Environ(), "GIT_CONFIG_NOSYSTEM=1", "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@example.com", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@example.com")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v %s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

func cacheTestCommit(t *testing.T, dir, name string) string {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), []byte(name), 0o600); err != nil {
		t.Fatal(err)
	}
	cacheTestGit(t, dir, "add", name)
	cacheTestGit(t, dir, "commit", "-q", "-m", name)
	return cacheTestGit(t, dir, "rev-parse", "HEAD")
}

func TestRepositoryCachePathRejectsUnsafeIDs(t *testing.T) {
	root := t.TempDir()
	if got := RepositoryCachePath(root, "service"); got != filepath.Join(root, "service.git") {
		t.Fatalf("cache path = %q", got)
	}
	for _, id := range []string{"", "../escape", "a/b", ".hidden", "a..b", "-flag"} {
		if got := RepositoryCachePath(root, id); got != "" {
			t.Fatalf("%q accepted as %q", id, got)
		}
	}
	if got := RepositoryCachePath("", "service"); got != "" {
		t.Fatalf("empty root accepted as %q", got)
	}
}

func TestCloneFromRepositoryCacheKeepsAnIndependentCheckout(t *testing.T) {
	config := filepath.Join(t.TempDir(), "gitconfig")
	if err := os.WriteFile(config, []byte("[safe]\n\tbareRepository = explicit\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GIT_CONFIG_GLOBAL", config)
	origin := t.TempDir()
	cacheTestGit(t, origin, "init", "-q", "-b", "main")
	first := cacheTestCommit(t, origin, "a.txt")
	cacheTestGit(t, origin, "checkout", "-q", "-b", "feature")
	feature := cacheTestCommit(t, origin, "b.txt")
	cacheTestGit(t, origin, "checkout", "-q", "main")
	remote := "file://" + origin
	root := filepath.Join(t.TempDir(), "cache")
	ctx := context.Background()

	workspace := t.TempDir()
	if err := CloneFromRepositoryCache(ctx, root, "service", remote, "main", workspace, CloneOptions{SingleBranch: true}, procwatch.Options{}); err != nil {
		t.Fatal(err)
	}
	cache := filepath.Join(root, "service.git")
	if got := cacheTestGit(t, cache, "--git-dir=.", "config", "gc.auto"); got != "0" {
		t.Fatalf("cache gc.auto = %q", got)
	}
	if head := cacheTestGit(t, workspace, "rev-parse", "HEAD"); head != first {
		t.Fatalf("clone HEAD = %s, want %s", head, first)
	}
	if url := cacheTestGit(t, workspace, "remote", "get-url", "origin"); url != remote {
		t.Fatalf("clone origin = %q, want the repository remote", url)
	}
	if _, err := os.Stat(filepath.Join(workspace, ".git", "objects", "info", "alternates")); !os.IsNotExist(err) {
		t.Fatalf("checkout should have its own objects: %v", err)
	}

	next := cacheTestCommit(t, origin, "c.txt")
	branchWorkspace := t.TempDir()
	if err := CloneFromRepositoryCache(ctx, root, "service", remote, "feature", branchWorkspace, CloneOptions{Shallow: true}, procwatch.Options{}); err != nil {
		t.Fatal(err)
	}
	if head := cacheTestGit(t, branchWorkspace, "rev-parse", "HEAD"); head != feature {
		t.Fatalf("branch clone HEAD = %s, want %s", head, feature)
	}
	if count := cacheTestGit(t, branchWorkspace, "rev-list", "--count", "HEAD"); count != "1" {
		t.Fatalf("shallow checkout has %s commits, want 1", count)
	}
	if count := cacheTestGit(t, cache, "--git-dir=.", "rev-list", "--count", "refs/heads/feature"); count != "2" {
		t.Fatalf("host cache lost history: got %s commits, want 2", count)
	}
	if got := cacheTestGit(t, cache, "--git-dir=.", "rev-parse", "refs/heads/main"); got != next {
		t.Fatalf("cache main = %s, want the fetched %s", got, next)
	}

	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	err := CloneFromRepositoryCache(cancelled, root, "service", remote, "main", t.TempDir(), CloneOptions{}, procwatch.Options{})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled checkout error = %v", err)
	}
	if got := cacheTestGit(t, cache, "--git-dir=.", "rev-parse", "refs/heads/main"); got != next {
		t.Fatalf("cancelled checkout changed the cache: %q", got)
	}

	// The checkout can be used on a different machine without this cache.
	if err := os.RemoveAll(cache); err != nil {
		t.Fatal(err)
	}
	cacheTestGit(t, workspace, "fsck", "--full")
	cacheTestGit(t, branchWorkspace, "fsck", "--full")
}

func TestCloneFromRepositoryCacheReplacesABrokenCache(t *testing.T) {
	origin := t.TempDir()
	cacheTestGit(t, origin, "init", "-q", "-b", "main")
	head := cacheTestCommit(t, origin, "a.txt")
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "service.git"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "service.git", "junk"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	dir := RepositoryCachePath(root, "service")
	if err := CloneFromRepositoryCache(context.Background(), root, "service", "file://"+origin, "main", t.TempDir(), CloneOptions{}, procwatch.Options{}); err != nil {
		t.Fatal(err)
	}
	if got := cacheTestGit(t, dir, "--git-dir=.", "rev-parse", "refs/heads/main"); got != head {
		t.Fatalf("cache main = %s, want %s", got, head)
	}
	if _, err := os.Stat(filepath.Join(dir, "junk")); !os.IsNotExist(err) {
		t.Fatalf("broken cache content kept: %v", err)
	}
	workspace := t.TempDir()
	file := filepath.Join(workspace, "notes")
	if err := os.WriteFile(file, []byte("keep"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := CloneFromRepositoryCache(context.Background(), root, "service", "file://"+origin, "main", workspace, CloneOptions{}, procwatch.Options{}); err == nil {
		t.Fatal("nonempty workspace accepted for clone")
	}
	if content, err := os.ReadFile(file); err != nil || string(content) != "keep" {
		t.Fatalf("existing workspace file was changed: %q %v", content, err)
	}

	target := t.TempDir()
	link := filepath.Join(t.TempDir(), "workspace")
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}
	if err := CloneFromRepositoryCache(context.Background(), root, "service", "file://"+origin, "main", link, CloneOptions{}, procwatch.Options{}); err == nil {
		t.Fatal("symlink workspace accepted for clone")
	}
	entries, err := os.ReadDir(target)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Fatalf("clone wrote through the workspace symlink: %v", entries)
	}
}

func TestRepositoryCacheRefreshFollowsRemoteDefaultBranch(t *testing.T) {
	ctx := context.Background()
	root, origin := t.TempDir(), t.TempDir()
	cacheTestGit(t, origin, "init", "-q", "-b", "previous")
	cacheTestCommit(t, origin, "a.txt")
	remote := "file://" + origin
	clone := func(workspace string) {
		t.Helper()
		if err := CloneFromRepositoryCache(ctx, root, "service", remote, "previous", workspace, CloneOptions{}, procwatch.Options{}); err != nil {
			t.Fatal(err)
		}
	}
	clone(t.TempDir())
	cacheTestGit(t, origin, "checkout", "-q", "-b", "new-default")
	workspace := t.TempDir()
	clone(workspace)
	if head := cacheTestGit(t, workspace, "symbolic-ref", "refs/remotes/origin/HEAD"); head != "refs/remotes/origin/new-default" {
		t.Fatalf("origin/HEAD = %q, want the new default", head)
	}
}

// Cache tests invoke this binary as git so the clone hooks also run on Windows.
func init() {
	realGit := os.Getenv("LOOPFORGE_TEST_REAL_GIT")
	if realGit == "" || strings.TrimSuffix(filepath.Base(os.Args[0]), ".exe") != "git" {
		return
	}
	args := strings.Join(os.Args[1:], " ")
	if strings.Contains(args, "clone --progress") && strings.Contains(args, "--no-local --branch") {
		if len(os.Args) > 3 && os.Args[1] == "-C" && os.Args[3] == "clone" && strings.Contains(args, "--branch missing ") {
			dir := os.Args[2]
			if os.WriteFile(filepath.Join(dir, "partial"), nil, 0600) != nil {
				os.Exit(1)
			}
			if err := os.Rename(dir, dir+".moved"); err != nil {
				// Windows can deny the rename while os.Root pins the directory.
				if runtime.GOOS != "windows" || !(errors.Is(err, os.ErrPermission) || errors.Is(err, syscall.Errno(32))) {
					os.Exit(1)
				}
				if os.WriteFile(dir+".pinned", nil, 0600) != nil {
					os.Exit(1)
				}
			} else if os.Mkdir(dir, 0700) != nil || os.WriteFile(filepath.Join(dir, "marker"), []byte("keep\n"), 0600) != nil {
				os.Exit(1)
			}
			os.Exit(128)
		}
		if err := os.WriteFile(os.Getenv("LOOPFORGE_TEST_CACHE_CLONE"), nil, 0600); err != nil {
			os.Exit(1)
		}
		time.Sleep(8 * time.Second)
		os.Exit(0)
	}
	cmd := exec.Command(realGit, os.Args[1:]...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	if err := cmd.Run(); err != nil {
		os.Exit(1)
	}
	os.Exit(0)
}

func installCacheTestGit(t *testing.T) {
	t.Helper()
	git, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	bin := t.TempDir()
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	shim := "git"
	if runtime.GOOS == "windows" {
		shim += ".exe"
	}
	binary, err := os.ReadFile(self)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(bin, shim), binary, 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("LOOPFORGE_TEST_REAL_GIT", git)
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
}

func TestRepositoryCacheCheckoutUsesOneTimeout(t *testing.T) {
	ctx := context.Background()
	root, origin := t.TempDir(), t.TempDir()
	cacheTestGit(t, origin, "init", "-q", "-b", "main")
	cacheTestCommit(t, origin, "a.txt")
	remote := "file://" + origin
	if err := CloneFromRepositoryCache(ctx, root, "service", remote, "main", t.TempDir(), CloneOptions{}, procwatch.Options{}); err != nil {
		t.Fatal(err)
	}
	t.Run("waiting for lock", func(t *testing.T) {
		unlock, err := lockRepositoryCache(ctx, RepositoryCachePath(root, "service"))
		if err != nil {
			t.Fatal(err)
		}
		defer unlock()
		timed, cancel := context.WithTimeout(ctx, 5*time.Second)
		defer cancel()
		err = CloneFromRepositoryCache(timed, root, "service", remote, "main", t.TempDir(), CloneOptions{}, procwatch.Options{
			Timeout: 200 * time.Millisecond, TimeoutEnv: CloneTimeoutEnv,
		})
		if !procwatch.Stopped(err) || !strings.Contains(err.Error(), CloneTimeoutEnv) {
			t.Fatalf("cache lock exceeded the clone budget: %v", err)
		}
	})
	t.Run("copying from cache", func(t *testing.T) {
		installCacheTestGit(t)
		marker := filepath.Join(t.TempDir(), "local-clone")
		t.Setenv("LOOPFORGE_TEST_CACHE_CLONE", marker)
		err := CloneFromRepositoryCache(ctx, root, "service", remote, "main", t.TempDir(), CloneOptions{}, procwatch.Options{
			Timeout: 2 * time.Second, TimeoutEnv: CloneTimeoutEnv,
		})
		if !procwatch.Stopped(err) || !strings.Contains(err.Error(), CloneTimeoutEnv) {
			t.Fatalf("local clone exceeded the clone budget: %v", err)
		}
		if _, err := os.Stat(marker); err != nil {
			t.Fatalf("local clone did not start: %v", err)
		}
	})
}

func TestEmptyDirectoryKeepsTheDirectoryAndRemovesContents(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "a.txt"), []byte("a"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(dir, "sub"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "sub", "b.txt"), []byte("b"), 0o600); err != nil {
		t.Fatal(err)
	}
	before, err := os.Stat(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := emptyDirectory(dir); err != nil {
		t.Fatal(err)
	}
	after, err := os.Stat(dir)
	if err != nil {
		t.Fatal(err)
	}
	if !os.SameFile(before, after) {
		t.Fatal("emptyDirectory replaced the directory inode")
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Fatalf("directory still has %d entries", len(entries))
	}
}

func TestEmptyDirectoryDoesNotFollowSymlinkOutside(t *testing.T) {
	dir := t.TempDir()
	outside := t.TempDir()
	keep := filepath.Join(outside, "keep.txt")
	if err := os.WriteFile(keep, []byte("keep"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(dir, "link")); err != nil {
		t.Fatal(err)
	}
	if err := emptyDirectory(dir); err != nil {
		t.Fatal(err)
	}
	if content, err := os.ReadFile(keep); err != nil || string(content) != "keep" {
		t.Fatalf("symlink target was removed: %q %v", content, err)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Fatalf("directory still has %d entries", len(entries))
	}
}

func TestEmptyDirectoryRejectsUnsafeRoots(t *testing.T) {
	parent := t.TempDir()
	outside := filepath.Join(parent, "outside")
	workspace := filepath.Join(parent, "ws")
	if err := os.Mkdir(outside, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(workspace, 0o700); err != nil {
		t.Fatal(err)
	}
	keepOutside := filepath.Join(outside, "keep.txt")
	keepParent := filepath.Join(parent, "keep.txt")
	if err := os.WriteFile(keepOutside, []byte("outside"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(keepParent, []byte("parent"), 0o600); err != nil {
		t.Fatal(err)
	}

	cwd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chdir(cwd) })
	if err := os.Chdir(workspace); err != nil {
		t.Fatal(err)
	}

	relOutside, err := filepath.Rel(workspace, outside)
	if err != nil {
		t.Fatal(err)
	}
	for _, dir := range []string{"", ".", "..", relOutside, "relative", string(filepath.Separator)} {
		if err := emptyDirectory(dir); err == nil {
			t.Fatalf("emptyDirectory(%q) succeeded", dir)
		}
		if err := requireEmptyCloneDirectory(dir); err == nil {
			t.Fatalf("requireEmptyCloneDirectory(%q) succeeded", dir)
		}
	}
	if content, err := os.ReadFile(keepParent); err != nil || string(content) != "parent" {
		t.Fatalf("parent directory was emptied: %q %v", content, err)
	}
	if content, err := os.ReadFile(keepOutside); err != nil || string(content) != "outside" {
		t.Fatalf("escaped directory was emptied: %q %v", content, err)
	}

	file := filepath.Join(parent, "file")
	if err := os.WriteFile(file, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := emptyDirectory(file); err == nil {
		t.Fatal("emptyDirectory accepted a file")
	}

	target := filepath.Join(parent, "target")
	link := filepath.Join(parent, "link")
	if err := os.Mkdir(target, 0o700); err != nil {
		t.Fatal(err)
	}
	keepTarget := filepath.Join(target, "keep.txt")
	if err := os.WriteFile(keepTarget, []byte("target"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}
	if err := emptyDirectory(link); err == nil {
		t.Fatal("emptyDirectory accepted a symlink root")
	}
	if err := requireEmptyCloneDirectory(link); err == nil {
		t.Fatal("requireEmptyCloneDirectory accepted a symlink root")
	}
	if content, err := os.ReadFile(keepTarget); err != nil || string(content) != "target" {
		t.Fatalf("symlink target was changed: %q %v", content, err)
	}
}

func TestCloneDirectoryRejectsLeadingOrTrailingWhitespace(t *testing.T) {
	parent := t.TempDir()
	plain := filepath.Join(parent, "repo")
	spaced := filepath.Join(parent, "repo ")
	// Win32 normalizes a trailing space to the same directory.
	dirs := []string{plain}
	if runtime.GOOS != "windows" {
		dirs = append(dirs, spaced)
	}
	for _, dir := range dirs {
		if err := os.Mkdir(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "keep.txt"), []byte(filepath.Base(dir)), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	for _, dir := range []string{spaced, " " + plain, plain + "\n"} {
		if err := emptyDirectory(dir); err == nil {
			t.Fatalf("emptyDirectory(%q) succeeded", dir)
		}
		if err := requireEmptyCloneDirectory(dir); err == nil {
			t.Fatalf("requireEmptyCloneDirectory(%q) succeeded", dir)
		}
	}
	for _, dir := range dirs {
		if _, err := os.Stat(filepath.Join(dir, "keep.txt")); err != nil {
			t.Fatalf("directory %q was changed: %v", dir, err)
		}
	}
}

func TestCloneFromRepositoryCacheRollbackOnlyEmptiesPinnedDirectory(t *testing.T) {
	origin := t.TempDir()
	cacheTestGit(t, origin, "init", "-q", "-b", "main")
	cacheTestCommit(t, origin, "a.txt")
	remote := "file://" + origin
	root := filepath.Join(t.TempDir(), "cache")
	if err := CloneFromRepositoryCache(context.Background(), root, "service", remote, "main", t.TempDir(), CloneOptions{}, procwatch.Options{}); err != nil {
		t.Fatal(err)
	}

	installCacheTestGit(t)
	parent := t.TempDir()
	workspace := filepath.Join(parent, "workspace")
	if err := os.Mkdir(workspace, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := CloneFromRepositoryCache(context.Background(), root, "service", remote, "missing", workspace, CloneOptions{}, procwatch.Options{}); err == nil {
		t.Fatal("missing branch clone succeeded")
	}
	if _, err := os.Stat(workspace + ".pinned"); runtime.GOOS == "windows" && err == nil {
		if entries, err := os.ReadDir(workspace); err != nil || len(entries) != 0 {
			t.Fatalf("failed clone left data in the pinned workspace: %v %v", entries, err)
		}
		return
	}
	marker := filepath.Join(workspace, "marker")
	if content, err := os.ReadFile(marker); err != nil || string(content) != "keep\n" {
		t.Fatalf("rollback cleared the replacement workspace: %q %v", content, err)
	}
	if entries, err := os.ReadDir(workspace + ".moved"); err != nil || len(entries) != 0 {
		t.Fatalf("pinned directory was not emptied: %v %v", entries, err)
	}
}
