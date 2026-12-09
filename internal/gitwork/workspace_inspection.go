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
	ctx            context.Context
	root           *os.Root
	checkout       string
	metadata       checkoutMetadata
	contentOptions []string
	filterDrivers  map[string]bool
	contentDir     string
}

func (w *workspaceInspection) close() {
	w.root.Close()
	w.closeContent()
}

func (w *workspaceInspection) closeContent() {
	if w.contentDir != "" {
		os.RemoveAll(w.contentDir)
	}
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
	if err := checkWorkspaceIndex(root, metadata.dir); err != nil {
		root.Close()
		return nil, err
	}
	return &workspaceInspection{ctx: ctx, root: root, checkout: checkout, metadata: metadata}, nil
}

func checkWorkspaceIndex(root *os.Root, gitDir string) error {
	if index, err := root.Lstat(filepath.Join(gitDir, "index")); err == nil {
		if !index.Mode().IsRegular() {
			return fmt.Errorf("checkout index is not a regular file")
		}
	} else if !os.IsNotExist(err) {
		return err
	}
	return nil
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
	defer inspection.close()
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
	}
	// Listing untracked names with standard excludes reads ignore patterns,
	// without converting any content.
	if useUserConfig || (len(args) == 4 && args[0] == "ls-files" && args[1] == "-z" && args[2] == "--others" && args[3] == "--exclude-standard") {
		env = nativeWorkspaceGitEnv(env)
	} else {
		if args[0] == "diff" || args[0] == "status" || args[0] == "add" {
			if w.contentDir == "" {
				err := w.prepareContentInspection(ctx, worktree, gitDir, commonDir, env)
				if err != nil {
					return nil, err
				}
			}
			opts = append(opts, w.contentOptions...)
			env = append(env, "GIT_INDEX_FILE="+filepath.Join(gitDir, "index"), "GIT_OBJECT_DIRECTORY="+filepath.Join(commonDir, "objects"))
			gitDir, commonDir = w.contentDir, w.contentDir
		}
		env = append(env, "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL="+os.DevNull, "GIT_ATTR_NOSYSTEM=1")
	}
	env = append(env, "GIT_COMMON_DIR="+commonDir)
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

// Content-reading commands use fresh metadata so checkout-local executables
// cannot participate. Only scalar comparison policy is copied. For recovery
// we record driver presence, never its command.
func (w *workspaceInspection) prepareContentInspection(ctx context.Context, worktree, gitDir, commonDir string, env []string) (err error) {
	metadataEnv := append(nativeWorkspaceGitEnv(env), "GIT_COMMON_DIR="+commonDir)
	cmd := checkoutCommand(ctx, worktree, gitDir, "config", "--null", "--get-regexp", `^core\.(autocrlf|eol|safecrlf|filemode|symlinks|ignorecase|excludesfile|attributesfile)$|^filter\..*\.(clean|process|required)$|^extensions\.objectformat$`)
	cmd.Env = metadataEnv
	raw, err := cmd.Output()
	var exit *exec.ExitError
	if err != nil && !(errors.As(err, &exit) && exit.ExitCode() == 1) {
		return fmt.Errorf("read Git comparison settings: %w", err)
	}
	values := map[string]string{}
	for entry := range strings.SplitSeq(string(raw), "\x00") {
		if entry == "" {
			continue
		}
		key, value, explicit := strings.Cut(entry, "\n")
		if !explicit {
			value = "true"
		}
		values[key] = value
	}
	w.filterDrivers = map[string]bool{}
	for key, value := range values {
		if name, ok := strings.CutPrefix(key, "filter."); ok {
			dot := strings.LastIndexByte(name, '.')
			enabled := value != ""
			if name[dot+1:] == "required" {
				switch strings.ToLower(value) {
				case "", "0", "false", "no", "off":
					enabled = false
				default:
					enabled = true
				}
			}
			if enabled {
				w.filterDrivers[name[:dot]] = true
			}
		} else if strings.HasPrefix(key, "core.") {
			w.contentOptions = append(w.contentOptions, "-c", key+"="+value)
		}
	}
	dir, err := os.MkdirTemp("", "loopforge-inspection-")
	if err != nil {
		return err
	}
	defer func() {
		if err != nil {
			os.RemoveAll(dir)
		}
	}()
	for _, name := range []string{"refs", "objects", "info"} {
		if err := os.Mkdir(filepath.Join(dir, name), 0700); err != nil {
			return err
		}
	}
	if values["extensions.objectformat"] == "sha256" {
		if err := os.WriteFile(filepath.Join(dir, "config"), []byte("[core]\nrepositoryformatversion=1\n[extensions]\nobjectformat=sha256\n"), 0600); err != nil {
			return err
		}
	}
	head, err := readMetadataFile(w.root, filepath.Join(w.metadata.dir, "HEAD"), 8192)
	if err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(dir, "HEAD"), []byte(head), 0600); err != nil {
		return err
	}
	refs := checkoutCommand(ctx, worktree, gitDir, "for-each-ref", "--format=%(objectname) %(refname)")
	refs.Env = metadataEnv
	raw, err = refs.Output()
	if err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(dir, "packed-refs"), raw, 0600); err != nil {
		return err
	}
	common := w.metadata.common
	if common == "" {
		common = w.metadata.dir
	}
	for _, name := range []string{"attributes", "exclude"} {
		data, err := readMetadataFile(w.root, filepath.Join(common, "info", name), 4<<20)
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			return err
		}
		if err := os.WriteFile(filepath.Join(dir, "info", name), []byte(data), 0600); err != nil {
			return err
		}
	}
	w.contentDir = dir
	return nil
}

func WorkspaceHasRepoWork(ctx context.Context, dir string) bool {
	inspection, err := openWorkspaceInspection(ctx, dir)
	if err != nil {
		return false
	}
	defer inspection.close()
	baseline, err := inspection.baseline()
	if err != nil {
		return false
	}
	head, err := inspection.git(nil, "rev-parse", "HEAD")
	if err == nil && strings.TrimSpace(string(head)) != baseline {
		return true
	}
	status, err := inspection.porcelainStatus()
	return err != nil || len(status) > 0
}
