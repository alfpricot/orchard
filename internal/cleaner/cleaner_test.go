package cleaner

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/alfpricot/orchard/internal/testrepo"
	"github.com/alfpricot/orchard/internal/workspace"
)

// fixture is a clone of a dev-default remote holding one branch in each state
// clean has to tell apart.
type fixture struct {
	clone string
}

func newFixture(t *testing.T) fixture {
	t.Helper()
	testrepo.Isolate(t)
	remote := testrepo.Remote(t, "dev")
	clone := testrepo.Clone(t, remote, t.TempDir(), "app")
	git := func(args ...string) string { return testrepo.Git(t, clone, args...) }
	// mergedBranch makes a branch with one commit and lands that commit on dev.
	mergedBranch := func(name string) {
		git("switch", "--quiet", "-c", name, "origin/dev")
		testrepo.Commit(t, clone, name+" work")
		git("push", "--quiet", "origin", name+":dev")
	}

	// Merged: its commit was pushed to dev.
	mergedBranch("feat/merged")

	// Squash-merged: two commits, landed on dev as one.
	git("switch", "--quiet", "-c", "feat/squashed", "origin/dev")
	testrepo.Commit(t, clone, "squash part one")
	testrepo.Commit(t, clone, "squash part two")
	git("switch", "--quiet", "-c", "squash-landing", "origin/dev")
	git("merge", "--quiet", "--squash", "feat/squashed")
	git("commit", "--quiet", "--no-verify", "-m", "squashed")
	git("push", "--quiet", "origin", "squash-landing:dev")
	git("fetch", "--quiet", "origin")

	// Merged, but its pull request is still open.
	mergedBranch("feat/open")

	// Unmerged work.
	git("switch", "--quiet", "-c", "feat/wip", "origin/dev")
	testrepo.Commit(t, clone, "work in progress")

	// Merged branches checked out in linked worktrees, one clean, one dirty.
	mergedBranch("feat/wt-clean")
	mergedBranch("feat/wt-dirty")
	// Moves dev past the branches above. As the newest merge, its own tip
	// equals dev while it still tracks origin/dev, so it looks freshly made.
	mergedBranch("feat/latest")
	// At dev, tracking a live upstream: looks freshly created.
	git("switch", "--quiet", "-c", "feat/fresh", "origin/dev")

	// At dev, upstream deleted on the remote.
	git("switch", "--quiet", "-c", "feat/gone", "origin/dev")
	git("push", "--quiet", "-u", "origin", "feat/gone")
	git("push", "--quiet", "origin", "--delete", "feat/gone")

	git("switch", "--quiet", "--detach", "origin/dev")
	wtClean := filepath.Join(clone, ".worktrees", "feat", "wt-clean")
	wtDirty := filepath.Join(clone, ".worktrees", "wt-dirty")
	git("worktree", "add", "--quiet", wtClean, "feat/wt-clean")
	git("worktree", "add", "--quiet", wtDirty, "feat/wt-dirty")
	if err := os.WriteFile(filepath.Join(wtDirty, "notes.txt"), []byte("unsaved"), 0o600); err != nil {
		t.Fatal(err)
	}

	// A leftover folder git no longer knows about.
	if err := os.MkdirAll(filepath.Join(clone, ".worktrees", "old-checkout", "src"), 0o700); err != nil {
		t.Fatal(err)
	}

	git("switch", "--quiet", "dev")
	git("pull", "--quiet", "--ff-only")
	return fixture{clone: clone}
}

func openPRs(names ...string) OpenPRs {
	return func(context.Context, string) (map[string]bool, error) {
		m := map[string]bool{}
		for _, n := range names {
			m[n] = true
		}
		return m, nil
	}
}

func find(t *testing.T, actions []Action, kind, targetSuffix string) Action {
	t.Helper()
	for _, a := range actions {
		if a.Kind == kind && strings.HasSuffix(a.Target, targetSuffix) {
			return a
		}
	}
	t.Fatalf("no %s action for %s in %+v", kind, targetSuffix, actions)
	return Action{}
}

func absent(t *testing.T, actions []Action, targetSuffix string) {
	t.Helper()
	for _, a := range actions {
		if strings.HasSuffix(a.Target, targetSuffix) {
			t.Fatalf("unexpected action for %s: %+v", targetSuffix, a)
		}
	}
}

func TestPlanCoversEveryState(t *testing.T) {
	fx := newFixture(t)
	res := Clean(context.Background(), workspace.Repo{Name: "app", Path: fx.clone}, Options{OpenPRs: openPRs("feat/open")})
	if res.Error != "" || res.Warning != "" {
		t.Fatalf("result = %+v", res)
	}
	a := res.Actions

	if got := find(t, a, DeleteBranch, "feat/merged").Reason; !strings.Contains(got, "merged into") {
		t.Errorf("feat/merged reason = %q", got)
	}
	if got := find(t, a, DeleteBranch, "feat/squashed").Reason; !strings.Contains(got, "squash-merged") {
		t.Errorf("feat/squashed reason = %q", got)
	}
	if got := find(t, a, DeleteBranch, "feat/gone").Reason; !strings.Contains(got, "upstream gone") {
		t.Errorf("feat/gone reason = %q", got)
	}
	find(t, a, Keep, "feat/open")
	absent(t, a, "feat/wip")
	absent(t, a, "feat/fresh")
	absent(t, a, "feat/latest")
	find(t, a, DeleteBranch, "squash-landing")

	find(t, a, RemoveWorktree, filepath.Join("feat", "wt-clean"))
	find(t, a, DeleteBranch, "feat/wt-clean")
	find(t, a, Keep, "wt-dirty")
	absent(t, a, "feat/wt-dirty")

	find(t, a, PurgeOrphan, "old-checkout")
	absent(t, a, filepath.Join(".worktrees", "feat"))

	// Nothing moved in a plan-only run.
	if out := testrepo.Git(t, fx.clone, "branch", "--list", "feat/merged"); out == "" {
		t.Fatal("plan-only run deleted a branch")
	}
	if _, err := os.Stat(filepath.Join(fx.clone, ".worktrees", "old-checkout")); err != nil {
		t.Fatal("plan-only run deleted a folder")
	}
}

func TestApplyRemovesWhatThePlanListed(t *testing.T) {
	fx := newFixture(t)
	res := Clean(context.Background(), workspace.Repo{Name: "app", Path: fx.clone}, Options{Apply: true, OpenPRs: openPRs("feat/open")})
	for _, a := range res.Actions {
		if a.Error != "" {
			t.Fatalf("action failed: %+v", a)
		}
	}
	branches := testrepo.Git(t, fx.clone, "branch", "--format=%(refname:short)")
	for _, gone := range []string{"feat/merged", "feat/squashed", "feat/gone", "feat/wt-clean"} {
		if strings.Contains(branches+"\n", gone+"\n") {
			t.Errorf("%s still exists", gone)
		}
	}
	for _, kept := range []string{"dev", "feat/open", "feat/wip", "feat/fresh", "feat/wt-dirty"} {
		if !strings.Contains(branches+"\n", kept+"\n") {
			t.Errorf("%s was deleted", kept)
		}
	}
	if _, err := os.Stat(filepath.Join(fx.clone, ".worktrees", "feat", "wt-clean")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("clean worktree still exists: %v", err)
	}
	if _, err := os.Stat(filepath.Join(fx.clone, ".worktrees", "wt-dirty", "notes.txt")); err != nil {
		t.Errorf("dirty worktree was touched: %v", err)
	}
	if _, err := os.Stat(filepath.Join(fx.clone, ".worktrees", "old-checkout")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("leftover folder still exists: %v", err)
	}
}

func TestNoOpenPRListKeepsEverything(t *testing.T) {
	fx := newFixture(t)
	failing := func(context.Context, string) (map[string]bool, error) { return nil, errors.New("gh is not installed") }
	res := Clean(context.Background(), workspace.Repo{Name: "app", Path: fx.clone}, Options{Apply: true, OpenPRs: failing})
	if len(res.Actions) != 0 || !strings.Contains(res.Warning, "gh is not installed") {
		t.Fatalf("result = %+v, want no actions and a warning", res)
	}
	if out := testrepo.Git(t, fx.clone, "branch", "--list", "feat/merged"); out == "" {
		t.Fatal("a branch was deleted without the open pull request list")
	}
	if _, err := os.Stat(filepath.Join(fx.clone, ".worktrees", "old-checkout")); err != nil {
		t.Fatal("a leftover folder was deleted without the open pull request list")
	}
}

func TestLeftoverWorktreeWithChangesIsKept(t *testing.T) {
	testrepo.Isolate(t)
	remote := testrepo.Remote(t, "dev")
	clone := testrepo.Clone(t, remote, t.TempDir(), "app")
	if err := os.Mkdir(filepath.Join(clone, ".worktrees"), 0o700); err != nil {
		t.Fatal(err)
	}
	// A real checkout under .worktrees that git no longer has registered.
	stray := testrepo.Clone(t, remote, filepath.Join(clone, ".worktrees"), "stray")
	if err := os.WriteFile(filepath.Join(stray, "unsaved.txt"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	res := Clean(context.Background(), workspace.Repo{Name: "app", Path: clone}, Options{Apply: true, OpenPRs: openPRs()})
	find(t, res.Actions, Keep, "stray")
	if _, err := os.Stat(filepath.Join(stray, "unsaved.txt")); err != nil {
		t.Fatal("leftover checkout with changes was deleted")
	}
}
