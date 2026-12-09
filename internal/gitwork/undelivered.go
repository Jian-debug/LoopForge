package gitwork

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"slices"
	"strconv"
	"strings"
)

// UndeliveredWork is checkout content that exists only in the workspace:
// uncommitted edits (untracked source files included) and local commits that
// no remote-tracking ref contains. Diff is a binary-safe `git apply` patch of
// all of it against Base, a commit the remotes already have (or the empty
// tree when HEAD shares no history with any remote). BaseCommit is that
// commit for a checkout before applying, empty for the empty tree; BaseRef
// names a remote-tracking branch that contains it.
type UndeliveredWork struct {
	Files           []PatchFileSummary
	UnpushedCommits int
	Base            string
	BaseCommit      string
	BaseRef         string
	Diff            []byte
	// Paths with working content that the parent repository patch cannot preserve.
	UncertainPaths []string
}

func (w UndeliveredWork) Empty() bool {
	return len(w.Files) == 0 && w.UnpushedCommits == 0
}

// DetectUndeliveredWork inspects one checkout. A directory that is not a git
// checkout has nothing to deliver. Excluded paths (LOOP deliverables,
// dependencies, credentials) are left out like in PatchInventory.
func DetectUndeliveredWork(workspace string) (UndeliveredWork, error) {
	return DetectUndeliveredWorkContext(context.Background(), workspace)
}

func DetectUndeliveredWorkContext(ctx context.Context, workspace string) (UndeliveredWork, error) {
	unlock := lockPatchWorkspace(workspace)
	defer unlock()
	inspection, err := openWorkspaceInspection(ctx, workspace)
	if err != nil {
		if os.IsNotExist(err) {
			return UndeliveredWork{}, nil
		}
		return UndeliveredWork{}, err
	}
	defer inspection.close()
	var work UndeliveredWork
	if _, err := inspection.git(nil, "rev-parse", "--verify", "HEAD^{commit}"); err == nil {
		unpushed, err := inspection.git(nil, "rev-list", "--count", "HEAD", "--not", "--remotes")
		if err != nil {
			return UndeliveredWork{}, err
		}
		work.UnpushedCommits, _ = strconv.Atoi(string(bytes.TrimSpace(unpushed)))
		if work.UnpushedCommits > 0 {
			work.Base, work.BaseCommit = inspection.deliveredBase()
		} else if head, err := inspection.git(nil, "rev-parse", "HEAD"); err == nil {
			work.Base = strings.TrimSpace(string(head))
			work.BaseCommit = work.Base
		}
	} else {
		work.Base = inspection.emptyTree()
	}
	if work.Base == "" {
		return UndeliveredWork{}, fmt.Errorf("resolve delivered base of %s", workspace)
	}
	if work.BaseCommit != "" {
		work.BaseRef = inspection.remoteRefContaining(work.BaseCommit)
	}
	if err := inspection.stageUntracked(); err != nil {
		return UndeliveredWork{}, err
	}
	filtered, uncertain, err := inspection.recoveryFilteredPaths(work.Base)
	if err != nil {
		return UndeliveredWork{}, err
	}
	submodules, err := inspection.dirtySubmodules(ExcludePathspecs...)
	if err != nil {
		return UndeliveredWork{}, err
	}
	work.UncertainPaths = append(uncertain, submodules...)
	paths := append([]string{"."}, ExcludePathspecs...)
	var indexPaths []string
	for _, name := range filtered {
		paths = append(paths, ":(exclude,literal)"+name)
		indexPaths = append(indexPaths, ":(literal)"+name)
	}
	// The two patches have disjoint paths. Filtered content already in the
	// index (including unpushed commits) is fully normalized and recoverable.
	collect := func(paths []string, cached bool) error {
		diff := func(format string) ([]byte, error) {
			args := []string{"diff", format}
			if len(filtered) > 0 {
				args = append(args, "--no-renames")
			}
			if cached {
				args = append(args, "--cached", "--ita-invisible-in-index")
			}
			args = append(args, work.Base, "--")
			return inspection.git(nil, append(args, paths...)...)
		}
		status, err := diff("--name-status")
		if err != nil || len(status) == 0 {
			return err
		}
		stats, err := diff("--numstat")
		if err != nil {
			return err
		}
		patch, err := diff("--binary")
		if err != nil {
			return err
		}
		work.Files = append(work.Files, ParseNameStatusNumstat(status, stats)...)
		work.Diff = append(work.Diff, patch...)
		return nil
	}
	if err := collect(paths, false); err != nil {
		return UndeliveredWork{}, err
	}
	if len(indexPaths) > 0 {
		if err := collect(indexPaths, true); err != nil {
			return UndeliveredWork{}, err
		}
	}
	if work.Empty() && len(work.UncertainPaths) == 0 {
		return UndeliveredWork{}, nil
	}
	return work, nil
}

// Identify external content filters without executing them. Only working
// changes beyond the index have uncertain content.
func (w *workspaceInspection) recoveryFilteredPaths(base string) (filtered, uncertain []string, err error) {
	changed := make(map[string]bool)
	for _, cached := range []bool{true, false} {
		args := []string{"diff", "--name-status", "--no-renames", "-z"}
		if cached {
			args = append(args, "--cached", "--ita-invisible-in-index", base)
		}
		args = append(args, "--", ".")
		raw, err := w.git(nil, append(args, ExcludePathspecs...)...)
		if err != nil {
			return nil, nil, err
		}
		entries := strings.Split(string(raw), "\x00")
		for i := 0; i+1 < len(entries); i += 2 {
			status, path := entries[i], entries[i+1]
			// A working-tree deletion has no bytes to convert. Archive
			// the actual deletion even if the index contains earlier edits.
			if !cached && status == "D" {
				delete(changed, path)
				continue
			}
			changed[path] = !cached
		}
	}
	if len(changed) == 0 {
		return nil, nil, nil
	}
	var names strings.Builder
	for path := range changed {
		names.WriteString(path)
		names.WriteByte(0)
	}
	raw, err := w.localGit(true, strings.NewReader(names.String()), "check-attr", "-z", "--stdin", "filter")
	if err != nil {
		return nil, nil, err
	}
	fields := bytes.Split(bytes.TrimSuffix(raw, []byte{0}), []byte{0})
	for i := 0; i+2 < len(fields); i += 3 {
		path, value := string(fields[i]), string(fields[i+2])
		if w.filterDrivers[value] {
			filtered = append(filtered, path)
			if changed[path] {
				uncertain = append(uncertain, path)
			}
		}
	}
	slices.Sort(filtered)
	slices.Sort(uncertain)
	return filtered, uncertain, nil
}

// deliveredBase is a remote-known commit under HEAD that the patch is cut
// against: a boundary of the unpushed commits, returned as both the diff base
// and the commit to check out. HEAD sharing no history with any remote gives
// the empty tree and no commit.
func (w *workspaceInspection) deliveredBase() (base, commit string) {
	out, err := w.git(nil, "rev-list", "--boundary", "HEAD", "--not", "--remotes")
	if err != nil {
		return "", ""
	}
	var boundary []string
	for _, line := range strings.Split(string(out), "\n") {
		if sha, ok := strings.CutPrefix(strings.TrimSpace(line), "-"); ok && sha != "" {
			boundary = append(boundary, sha)
		}
	}
	if len(boundary) == 0 {
		return w.emptyTree(), ""
	}
	// After merging a newer remote tip, the old fork point is also a boundary.
	// Basing the patch on it would carry changes the remote already has.
	if len(boundary) > 1 {
		if out, err := w.git(nil, append([]string{"merge-base", "--independent"}, boundary...)...); err == nil {
			if independent := strings.Fields(string(out)); len(independent) > 0 {
				boundary = independent
			}
		}
	}
	// Boundaries that remain reach no common commit newer than their fork
	// point, and a patch against that fork point fails on every remote branch
	// that moved on. Cut it against one boundary a checkout can reproduce
	// instead, preferring the branch's own upstream.
	b := w.preferredBoundary(boundary)
	return b, b
}

func (w *workspaceInspection) preferredBoundary(boundary []string) string {
	if len(boundary) == 1 {
		return boundary[0]
	}
	if upstream, err := w.git(nil, "rev-parse", "--verify", "--quiet", "@{upstream}"); err == nil {
		tip := strings.TrimSpace(string(upstream))
		for _, b := range boundary {
			if _, err := w.git(nil, "merge-base", "--is-ancestor", b, tip); err == nil {
				return b
			}
		}
	}
	// --no-walk lists the commits newest first.
	if out, err := w.git(nil, append([]string{"rev-list", "--no-walk"}, boundary...)...); err == nil {
		if newest := strings.Fields(string(out)); len(newest) > 0 {
			return newest[0]
		}
	}
	return boundary[0]
}

// remoteRefContaining names a remote-tracking branch that contains commit,
// preferring the checkout's upstream.
func (w *workspaceInspection) remoteRefContaining(commit string) string {
	if out, err := w.git(nil, "rev-parse", "--abbrev-ref", "--symbolic-full-name", "@{upstream}"); err == nil {
		upstream := strings.TrimSpace(string(out))
		if _, err := w.git(nil, "merge-base", "--is-ancestor", commit, upstream); err == nil {
			return upstream
		}
	}
	out, err := w.git(nil, "for-each-ref", "--contains", commit, "--format=%(refname:short)", "refs/remotes")
	if err != nil {
		return ""
	}
	for _, ref := range strings.Fields(string(out)) {
		if !strings.HasSuffix(ref, "/HEAD") {
			return ref
		}
	}
	return ""
}

func (w *workspaceInspection) emptyTree() string {
	out, err := w.git(nil, "hash-object", "-t", "tree", os.DevNull)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}
