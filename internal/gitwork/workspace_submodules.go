package gitwork

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// ReadWorkspaceStatus returns the porcelain v1 NUL format consumed by both
// workspace browsers, using the sandbox executor when one is present.
func ReadWorkspaceStatus(ctx context.Context, dir string) ([]byte, error) {
	if HasWorkspaceExecutor(ctx) {
		return ReadWorkspaceGit(ctx, dir, "status", "--porcelain=v1", "-z", "--untracked-files=all")
	}
	inspection, err := openWorkspaceInspection(ctx, dir)
	if err != nil {
		return nil, err
	}
	defer inspection.close()
	return inspection.porcelainStatus()
}

// porcelainStatus inspects initialized submodules under the same boundary
// and configuration isolation as their parent. Letting the parent Git start
// a child Git directly would reload the submodule's local configuration.
func (w *workspaceInspection) porcelainStatus() ([]byte, error) {
	status, err := w.git(nil, "status", "--porcelain=v1", "-z", "--untracked-files=all")
	if err != nil {
		return nil, err
	}
	dirty, err := w.dirtySubmodules()
	if err != nil {
		return nil, err
	}
	records := make(map[string][]byte)
	skipSource := false
	for record := range bytes.SplitSeq(status, []byte{0}) {
		if skipSource || len(record) < 4 {
			skipSource = false
			continue
		}
		records[string(record[3:])] = record
		skipSource = record[0] == 'R' || record[0] == 'C' || record[1] == 'R' || record[1] == 'C'
	}
	var extra bytes.Buffer
	for _, name := range dirty {
		if record := records[name]; record != nil {
			if record[1] == ' ' {
				record[1] = 'M'
			}
		} else {
			extra.WriteString(" M ")
			extra.WriteString(name)
			extra.WriteByte(0)
		}
	}
	return append(status, extra.Bytes()...), nil
}

// Paths are relative to the parent checkout. Use the same exclusions as the
// parent diff when building an inventory or checking terminal recovery.
func (w *workspaceInspection) dirtySubmodules(excludes ...string) ([]string, error) {
	index, err := w.git(nil, append([]string{"ls-files", "--stage", "-z", "--", "."}, excludes...)...)
	if err != nil {
		return nil, err
	}
	var names []string
	for entry := range bytes.SplitSeq(index, []byte{0}) {
		meta, path, ok := bytes.Cut(entry, []byte{'\t'})
		if !ok || !bytes.HasPrefix(meta, []byte("160000 ")) || !bytes.HasSuffix(meta, []byte(" 0")) {
			continue
		}
		name := string(path)
		dirty, err := w.submoduleDirty(name)
		if err != nil {
			return nil, fmt.Errorf("inspect submodule %q: %w", name, err)
		}
		if dirty {
			names = append(names, name)
		}
	}
	return names, nil
}

func (w *workspaceInspection) submoduleDirty(path string) (bool, error) {
	rel := filepath.FromSlash(path)
	if !filepath.IsLocal(rel) || filepath.Clean(rel) != rel || rel == "." {
		return false, fmt.Errorf("invalid submodule path")
	}
	checkout := filepath.Join(w.checkout, rel)
	entry, err := w.root.Lstat(checkout)
	if os.IsNotExist(err) || err == nil && !entry.IsDir() {
		return false, nil // Git reports deleted or replaced gitlinks in the parent diff.
	}
	if err != nil {
		return false, err
	}
	record := filepath.Join(checkout, ".git")
	info, err := w.root.Lstat(record)
	if os.IsNotExist(err) {
		return false, nil // An uninitialized submodule has no checkout.
	}
	if err != nil {
		return false, err
	}
	if err := realWorkspaceDirectory(w.root, checkout); err != nil {
		return false, err
	}
	gitDir := record
	if !info.IsDir() {
		gitDir, err = recordedWorkspacePath(w.root, record, "gitdir:")
		if err != nil {
			return false, err
		}
		inModules := func(parent string) bool {
			return parent != "" && strings.HasPrefix(gitDir, filepath.Join(parent, "modules")+string(filepath.Separator))
		}
		if !inModules(w.metadata.dir) && !inModules(w.metadata.common) {
			return false, fmt.Errorf("submodule metadata outside parent registration")
		}
	}
	if err := realWorkspaceDirectory(w.root, gitDir); err != nil {
		return false, err
	}
	if err := checkWorkspaceIndex(w.root, gitDir); err != nil {
		return false, err
	}
	child := &workspaceInspection{ctx: w.ctx, root: w.root, checkout: checkout, metadata: checkoutMetadata{dir: gitDir}}
	defer child.closeContent()
	status, err := child.porcelainStatus()
	return len(status) != 0, err
}
