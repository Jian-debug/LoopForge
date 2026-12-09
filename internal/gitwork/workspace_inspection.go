package gitwork

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

type workspaceInspection struct {
	ctx        context.Context
	root       *os.Root
	checkout   string
	metadata   checkoutMetadata
	eolOptions []string
}

func openWorkspaceInspection(ctx context.Context, dir string) (*workspaceInspection, error) {
	root, checkout, err := openCheckoutWorkspace(ctx, dir)
	if err != nil {
		return nil, err
	}
	metadata, err := workspaceCheckoutMetadata(root, checkout)
	if err != nil {
		root.Close()
		return nil, err
	}
	if err := realWorkspaceDirectory(root, checkout); err != nil {
		root.Close()
		return nil, err
	}
	if index, err := root.Lstat(filepath.Join(metadata.dir, "index")); err == nil {
		if !index.Mode().IsRegular() {
			root.Close()
			return nil, fmt.Errorf("checkout index is not a regular file")
		}
	} else if !os.IsNotExist(err) {
		root.Close()
		return nil, err
	}
	return &workspaceInspection{ctx: ctx, root: root, checkout: checkout, metadata: metadata}, nil
}

func (w *workspaceInspection) baseline() (string, error) {
	raw, err := readMetadataFile(w.root, filepath.Join(w.metadata.dir, baselineName), 80)
	return strings.TrimSpace(raw), err
}

// RunOfflineWorkspaceGit runs a local workspace operation without inheriting
// Git settings or credentials from the platform or Runner.
func RunOfflineWorkspaceGit(ctx context.Context, dir string, args ...string) ([]byte, error) {
	inspection, err := openWorkspaceInspection(ctx, dir)
	if err != nil {
		return nil, err
	}
	defer inspection.root.Close()
	return inspection.git(nil, args...)
}

func (w *workspaceInspection) git(input io.Reader, args ...string) ([]byte, error) {
	return w.localGit(false, input, args...)
}

// stageForCommit uses the execution environment of the subsequent commit,
// so an accepted change goes through the checkout's normal content filters.
func (w *workspaceInspection) stageForCommit(input io.Reader, args ...string) ([]byte, error) {
	if run := workspaceExecutor(w.ctx); run != nil {
		out, err := run(w.ctx, filepath.Join(w.root.Name(), w.checkout), WorkspaceCommand{Args: args, Stdin: input, StdoutOnly: true})
		return []byte(out), err
	}
	return w.localGit(true, input, args...)
}

func (w *workspaceInspection) localGit(useUserConfig bool, input io.Reader, args ...string) ([]byte, error) {
	if len(args) == 0 {
		return nil, fmt.Errorf("missing Git command")
	}
	ctx, cancel := context.WithTimeout(w.ctx, 30*time.Second)
	defer cancel()
	if args[0] == "diff" {
		args = append([]string{"diff", "--no-ext-diff", "--no-textconv", "--ignore-submodules=dirty"}, args[1:]...)
	} else if args[0] == "status" {
		args = append([]string{"status", "--ignore-submodules=dirty"}, args[1:]...)
	}
	worktree := filepath.Join(w.root.Name(), w.checkout)
	gitDir := filepath.Join(w.root.Name(), w.metadata.dir)
	commonDir := gitDir
	if w.metadata.common != "" {
		commonDir = filepath.Join(w.root.Name(), w.metadata.common)
	}
	opts := []string{"-c", "safe.directory=", "-c", "maintenance.auto=false", "-c", "gc.auto=0"}
	env := []string{
		"PATH=" + os.Getenv("PATH"), "LC_ALL=C",
		"GIT_OPTIONAL_LOCKS=0", "GIT_TERMINAL_PROMPT=0",
		"GIT_ALLOW_PROTOCOL=", "GIT_NO_LAZY_FETCH=1",
		"GIT_COMMON_DIR=" + commonDir,
	}
	// Listing untracked names with standard excludes reads ignore patterns,
	// without converting any content.
	if useUserConfig || (len(args) == 4 && args[0] == "ls-files" && args[1] == "-z" && args[2] == "--others" && args[3] == "--exclude-standard") {
		env = nativeWorkspaceGitEnv(env)
	} else {
		if args[0] == "diff" || args[0] == "status" || args[0] == "add" {
			if w.eolOptions == nil {
				options, err := workspaceEOLOptions(ctx, worktree, gitDir, env)
				if err != nil {
					return nil, err
				}
				w.eolOptions = options
			}
			opts = append(opts, w.eolOptions...)
		}
		env = append(env, "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL="+os.DevNull, "GIT_ATTR_NOSYSTEM=1")
	}
	cmd := checkoutCommand(ctx, worktree, gitDir, append(opts, args...)...)
	cmd.Env = env
	cmd.Stdin = input
	cmd.WaitDelay = time.Second
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return out, fmt.Errorf("git %s: %w: %s", args[0], err, strings.TrimSpace(stderr.String()))
	}
	return out, nil
}

func nativeWorkspaceGitEnv(env []string) []string {
	for _, key := range []string{"HOME", "USERPROFILE", "HOMEDRIVE", "HOMEPATH", "XDG_CONFIG_HOME", "SystemRoot", "TMP", "TEMP", "TMPDIR", "GIT_CONFIG_GLOBAL", "GIT_CONFIG_SYSTEM", "GIT_CONFIG_NOSYSTEM", "GIT_ATTR_NOSYSTEM"} {
		if value, ok := os.LookupEnv(key); ok {
			env = append(env, key+"="+value)
		}
	}
	return env
}

// Read only Git's scalar line-ending policy. The inspection itself keeps
// credential helpers, hooks and executable conversion drivers isolated.
func workspaceEOLOptions(ctx context.Context, worktree, gitDir string, env []string) ([]string, error) {
	cmd := checkoutCommand(ctx, worktree, gitDir, "config", "--null", "--get-regexp", `^core\.(autocrlf|eol|safecrlf)$`)
	cmd.Env = nativeWorkspaceGitEnv(env)
	raw, err := cmd.Output()
	var exit *exec.ExitError
	if err != nil && !(errors.As(err, &exit) && exit.ExitCode() == 1) {
		return nil, fmt.Errorf("read Git line-ending policy: %w", err)
	}
	options := []string{}
	for _, entry := range strings.Split(string(raw), "\x00") {
		if key, value, ok := strings.Cut(entry, "\n"); ok {
			options = append(options, "-c", key+"="+value)
		}
	}
	return options, nil
}

func WorkspaceHasRepoWork(ctx context.Context, dir string) bool {
	inspection, err := openWorkspaceInspection(ctx, dir)
	if err != nil {
		return false
	}
	defer inspection.root.Close()
	baseline, err := inspection.baseline()
	if err != nil {
		return false
	}
	head, err := inspection.git(nil, "rev-parse", "HEAD")
	if err == nil && strings.TrimSpace(string(head)) != baseline {
		return true
	}
	status, err := inspection.git(nil, "status", "--porcelain")
	return err == nil && len(bytes.TrimSpace(status)) > 0
}
