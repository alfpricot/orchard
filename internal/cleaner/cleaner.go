// Package cleaner finds and removes local branches and worktrees whose work
// is already on the remote's default branch.
package cleaner

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/alfpricot/orchard/internal/gitx"
	"github.com/alfpricot/orchard/internal/repoinfo"
	"github.com/alfpricot/orchard/internal/workspace"
)

// Action kinds.
const (
	DeleteBranch   = "delete-branch"
	RemoveWorktree = "remove-worktree"
	PurgeOrphan    = "purge-orphan"
	Keep           = "keep"
)

// Action is one thing clean did, or would do.
type Action struct {
	Kind   string `json:"kind"`
	Target string `json:"target"` // branch name or path
	Reason string `json:"reason"`
	Error  string `json:"error,omitempty"`
}

// Result is what clean found in one repository.
type Result struct {
	Repo    string   `json:"repo"`
	Default string   `json:"default,omitempty"`
	Applied bool     `json:"applied"`
	Actions []Action `json:"actions"`
	// Warning explains why nothing was removed, when clean failed closed.
	Warning string `json:"warning,omitempty"`
	Error   string `json:"error,omitempty"`
}

// OpenPRs returns the head branch of every open pull request for the
// repository at dir. An error makes clean keep everything in that repository.
type OpenPRs func(ctx context.Context, dir string) (map[string]bool, error)

// Options control a clean run.
type Options struct {
	// Apply carries the plan out. Without it clean only reports.
	Apply bool
	// OpenPRs looks up open pull requests. Required.
	OpenPRs OpenPRs
}

// protected names are never deleted, whatever their state.
var protected = map[string]bool{"main": true, "dev": true, "test": true}

// Clean plans, and with Apply performs, the cleanup of one repository:
//
//   - A local branch is done when its tip is on the remote default branch,
//     when its whole diff is already there (a squash merge), or when it sits
//     exactly at the default branch and its upstream was deleted. A branch
//     that merely lost its upstream but holds unmerged work is kept.
//   - The default branch, main, dev, test, the checked-out branch, and any
//     branch with an open pull request are never deleted.
//   - A done branch checked out in a linked worktree is removed together
//     with the worktree, but only when that worktree has no changes.
//   - Directories under .worktrees that git no longer has registered are
//     deleted, unless one still holds uncommitted changes or names a branch
//     with an open pull request.
//
// Without the open pull request list nothing is removed: an unmerged
// branch and a merged one look the same without it.
func Clean(ctx context.Context, r workspace.Repo, opts Options) Result {
	res := Result{Repo: r.Name, Applied: opts.Apply}
	fail := func(err error) Result {
		res.Error = err.Error()
		return res
	}
	if _, err := gitx.Run(ctx, r.Path, "fetch", "--prune", "--quiet", repoinfo.Remote); err != nil {
		return fail(err)
	}
	def, err := repoinfo.RemoteDefault(ctx, r.Path)
	if err != nil {
		return fail(err)
	}
	res.Default = def
	openPRs, err := opts.OpenPRs(ctx, r.Path)
	if err != nil {
		res.Warning = "cannot list open pull requests (" + err.Error() + "); keeping every branch and worktree"
		return res
	}

	current, err := repoinfo.CurrentBranch(ctx, r.Path)
	if err != nil {
		return fail(err)
	}
	trees, err := listWorktrees(ctx, r.Path)
	if err != nil {
		return fail(err)
	}
	branches, err := localBranches(ctx, r.Path)
	if err != nil {
		return fail(err)
	}

	removedTree := false
	for _, b := range branches {
		if b.name == def || protected[b.name] || b.name == current {
			continue
		}
		reason, done, err := branchDone(ctx, r.Path, def, b)
		if err != nil {
			res.Actions = append(res.Actions, Action{Kind: Keep, Target: b.name, Reason: "could not decide", Error: err.Error()})
			continue
		}
		if !done {
			continue
		}
		if openPRs[b.name] {
			res.Actions = append(res.Actions, Action{Kind: Keep, Target: b.name, Reason: "open pull request"})
			continue
		}
		if path, ok := trees.linked[b.name]; ok {
			act, removed := removeWorktree(ctx, r.Path, path, opts.Apply)
			res.Actions = append(res.Actions, act)
			if !removed {
				continue
			}
			removedTree = true
		}
		act := Action{Kind: DeleteBranch, Target: b.name, Reason: reason}
		if opts.Apply {
			if _, err := gitx.Run(ctx, r.Path, "branch", "-D", b.name); err != nil {
				act.Error = err.Error()
			}
		}
		res.Actions = append(res.Actions, act)
	}

	if opts.Apply && removedTree {
		if _, err := gitx.Run(ctx, r.Path, "worktree", "prune"); err != nil {
			return fail(err)
		}
	}
	orphans, err := purgeOrphans(ctx, r.Path, trees.main, openPRs, opts.Apply)
	if err != nil {
		return fail(err)
	}
	res.Actions = append(res.Actions, orphans...)
	return res
}

type branch struct {
	name string
	gone bool // its upstream was deleted on the remote
}

func localBranches(ctx context.Context, dir string) ([]branch, error) {
	out, err := gitx.Run(ctx, dir, "for-each-ref", "--format=%(refname:short)%09%(upstream:track)", "refs/heads")
	if err != nil {
		return nil, err
	}
	var bs []branch
	for line := range strings.SplitSeq(out, "\n") {
		if line == "" {
			continue
		}
		name, track, _ := strings.Cut(line, "\t")
		bs = append(bs, branch{name: name, gone: track == "[gone]"})
	}
	return bs, nil
}

// branchDone reports whether b's work is already on the remote default
// branch, and why.
func branchDone(ctx context.Context, dir, def string, b branch) (string, bool, error) {
	remoteDef := "refs/remotes/" + repoinfo.Remote + "/" + def
	tip, err := gitx.Run(ctx, dir, "rev-parse", "refs/heads/"+b.name)
	if err != nil {
		return "", false, err
	}
	defTip, err := gitx.Run(ctx, dir, "rev-parse", remoteDef)
	if err != nil {
		return "", false, err
	}
	if tip == defTip {
		// A branch created a moment ago looks the same; only a deleted
		// upstream says it was finished.
		if b.gone {
			return "at " + repoinfo.Remote + "/" + def + ", upstream gone", true, nil
		}
		return "", false, nil
	}
	merged, err := repoinfo.IsAncestor(ctx, dir, tip, remoteDef)
	if err != nil {
		return "", false, err
	}
	if merged {
		return "merged into " + repoinfo.Remote + "/" + def, true, nil
	}
	squashed, err := squashMerged(ctx, dir, remoteDef, tip)
	if err != nil {
		return "", false, err
	}
	if squashed {
		return "squash-merged into " + repoinfo.Remote + "/" + def, true, nil
	}
	return "", false, nil
}

// squashMerged reports whether the branch's whole change since it left the
// default branch already exists there as one commit's worth of diff. It
// builds a throwaway commit holding the branch's tree on top of the merge
// base and asks git cherry whether an equivalent patch is upstream. The
// commit is an unreferenced object that git's normal garbage collection
// removes.
func squashMerged(ctx context.Context, dir, remoteDef, tip string) (bool, error) {
	base, err := gitx.Run(ctx, dir, "merge-base", remoteDef, tip)
	if err != nil {
		if gitx.ExitCode(err) == 1 {
			return false, nil // no common history
		}
		return false, err
	}
	identity := []string{
		"GIT_AUTHOR_NAME=orchard", "GIT_AUTHOR_EMAIL=orchard@localhost",
		"GIT_COMMITTER_NAME=orchard", "GIT_COMMITTER_EMAIL=orchard@localhost",
	}
	probe, err := gitx.RunEnv(ctx, dir, identity, "commit-tree", tip+"^{tree}", "-p", base, "-m", "orchard squash check")
	if err != nil {
		return false, err
	}
	out, err := gitx.Run(ctx, dir, "cherry", remoteDef, probe)
	if err != nil {
		return false, err
	}
	return strings.HasPrefix(out, "-"), nil
}

type worktrees struct {
	main   string            // the main checkout's path
	linked map[string]string // branch -> linked worktree path
	all    []string          // every registered worktree path
}

func listWorktrees(ctx context.Context, dir string) (worktrees, error) {
	out, err := gitx.Run(ctx, dir, "worktree", "list", "--porcelain")
	if err != nil {
		return worktrees{}, err
	}
	wt := worktrees{linked: map[string]string{}}
	var path string
	for line := range strings.SplitSeq(out+"\n", "\n") {
		switch {
		case strings.HasPrefix(line, "worktree "):
			path = strings.TrimPrefix(line, "worktree ")
			if wt.main == "" {
				wt.main = path
			}
			wt.all = append(wt.all, path)
		case strings.HasPrefix(line, "branch refs/heads/"):
			if path != wt.main {
				wt.linked[strings.TrimPrefix(line, "branch refs/heads/")] = path
			}
		}
	}
	if wt.main == "" {
		return wt, errors.New("git worktree list reported no main checkout")
	}
	return wt, nil
}

// removeWorktree removes a clean linked worktree. A node_modules symlink,
// which worktrees often carry to share the main checkout's packages, is
// removed first and does not count as a change.
func removeWorktree(ctx context.Context, repo, path string, apply bool) (Action, bool) {
	dirty, err := worktreeDirty(ctx, path)
	if err != nil {
		return Action{Kind: Keep, Target: path, Reason: "cannot read worktree status", Error: err.Error()}, false
	}
	if dirty {
		return Action{Kind: Keep, Target: path, Reason: "worktree has uncommitted changes"}, false
	}
	act := Action{Kind: RemoveWorktree, Target: path, Reason: "its branch is done"}
	if !apply {
		return act, true
	}
	nm := filepath.Join(path, "node_modules")
	if info, err := os.Lstat(nm); err == nil && info.Mode()&os.ModeSymlink != 0 {
		if err := os.Remove(nm); err != nil {
			act.Error = err.Error()
			return act, false
		}
	}
	if _, err := gitx.Run(ctx, repo, "worktree", "remove", path); err != nil {
		act.Error = err.Error()
		return act, false
	}
	return act, true
}

func worktreeDirty(ctx context.Context, path string) (bool, error) {
	out, err := gitx.Run(ctx, path, "status", "--porcelain", "--untracked-files=all")
	if err != nil {
		return false, err
	}
	for line := range strings.SplitSeq(out, "\n") {
		if line != "" && line != "?? node_modules" {
			return true, nil
		}
	}
	return false, nil
}

// purgeOrphans walks <main>/.worktrees and deletes directories git does not
// have registered as a worktree. Registered worktrees are never entered, a
// directory with a registered worktree below it is searched rather than
// deleted (repositories often park worktrees one level down, as in
// .worktrees/feat/<name>), and an orphan that git can still read is kept
// when it has uncommitted changes or its branch has an open pull request.
func purgeOrphans(ctx context.Context, repo, main string, openPRs map[string]bool, apply bool) ([]Action, error) {
	root := filepath.Join(main, ".worktrees")
	if info, err := os.Stat(root); err != nil || !info.IsDir() {
		return nil, nil
	}
	trees, err := listWorktrees(ctx, repo)
	if err != nil {
		return nil, err
	}
	registered := make([]string, 0, len(trees.all))
	for _, p := range trees.all {
		registered = append(registered, canon(p))
	}
	var actions []Action
	queue := []string{root}
	for len(queue) > 0 {
		dir := queue[0]
		queue = queue[1:]
		entries, err := os.ReadDir(dir)
		if err != nil {
			return actions, err
		}
		sort.Slice(entries, func(i, j int) bool { return entries[i].Name() < entries[j].Name() })
		for _, e := range entries {
			if !e.IsDir() {
				continue
			}
			child := filepath.Join(dir, e.Name())
			key := canon(child)
			if contains(registered, key) {
				continue
			}
			if holdsAny(registered, key) {
				queue = append(queue, child)
				continue
			}
			if keep, why := keepOrphan(ctx, child, openPRs); keep {
				actions = append(actions, Action{Kind: Keep, Target: child, Reason: why})
				continue
			}
			act := Action{Kind: PurgeOrphan, Target: child, Reason: "not a registered worktree"}
			if apply {
				// The path as found: RemoveAll on a symlink removes the link,
				// never the directory it points at.
				if err := os.RemoveAll(child); err != nil {
					act.Error = err.Error()
				}
			}
			actions = append(actions, act)
		}
	}
	return actions, nil
}

func keepOrphan(ctx context.Context, dir string, openPRs map[string]bool) (bool, string) {
	if _, err := os.Stat(filepath.Join(dir, ".git")); err != nil {
		return false, ""
	}
	if dirty, err := worktreeDirty(ctx, dir); err == nil && dirty {
		return true, "leftover worktree with uncommitted changes"
	}
	if b, err := repoinfo.CurrentBranch(ctx, dir); err == nil && b != "" && openPRs[b] {
		return true, fmt.Sprintf("leftover worktree on %s, which has an open pull request", b)
	}
	return false, ""
}

func canon(p string) string {
	if r, err := filepath.EvalSymlinks(p); err == nil {
		p = r
	}
	return filepath.Clean(p)
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

func holdsAny(list []string, dir string) bool {
	prefix := dir + string(filepath.Separator)
	for _, x := range list {
		if strings.HasPrefix(x, prefix) {
			return true
		}
	}
	return false
}
