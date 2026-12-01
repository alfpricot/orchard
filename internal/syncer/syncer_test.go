package syncer

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/alfpricot/orchard/internal/testrepo"
	"github.com/alfpricot/orchard/internal/workspace"
)

func setup(t *testing.T, def string) (remote, clone string) {
	t.Helper()
	testrepo.Isolate(t)
	remote = testrepo.Remote(t, def)
	clone = testrepo.Clone(t, remote, t.TempDir(), "app")
	return remote, clone
}

func repo(dir string) workspace.Repo { return workspace.Repo{Name: filepath.Base(dir), Path: dir} }

func TestFastForwardsCheckedOutDefault(t *testing.T) {
	remote, clone := setup(t, "dev")
	want := testrepo.PushFrom(t, remote, "dev", "remote work")

	res := Sync(context.Background(), repo(clone), Options{})
	if res.Outcome != Updated {
		t.Fatalf("outcome = %s (%s), want updated", res.Outcome, res.Detail)
	}
	if got := testrepo.Git(t, clone, "rev-parse", "HEAD"); got != want {
		t.Fatalf("HEAD = %s, want %s", got, want)
	}
}

func TestMovesDefaultRefWithoutSwitchingBranch(t *testing.T) {
	remote, clone := setup(t, "dev")
	testrepo.Git(t, clone, "switch", "--quiet", "-c", "feat/x")
	want := testrepo.PushFrom(t, remote, "dev", "remote work")

	res := Sync(context.Background(), repo(clone), Options{})
	if res.Outcome != Updated {
		t.Fatalf("outcome = %s (%s), want updated", res.Outcome, res.Detail)
	}
	if got := testrepo.Git(t, clone, "rev-parse", "refs/heads/dev"); got != want {
		t.Fatalf("dev = %s, want %s", got, want)
	}
	if got := testrepo.Git(t, clone, "branch", "--show-current"); got != "feat/x" {
		t.Fatalf("current branch = %s, want feat/x", got)
	}
}

func TestSkipsDirtyCheckedOutDefault(t *testing.T) {
	remote, clone := setup(t, "dev")
	testrepo.PushFrom(t, remote, "dev", "remote work")
	if err := os.WriteFile(filepath.Join(clone, "wip.txt"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	before := testrepo.Git(t, clone, "rev-parse", "HEAD")

	res := Sync(context.Background(), repo(clone), Options{})
	if res.Outcome != Skipped || !strings.Contains(res.Detail, "uncommitted") {
		t.Fatalf("outcome = %s (%s), want skipped for uncommitted changes", res.Outcome, res.Detail)
	}
	if got := testrepo.Git(t, clone, "rev-parse", "HEAD"); got != before {
		t.Fatal("HEAD moved on a dirty checkout")
	}
}

func TestNeverRewritesDivergedDefault(t *testing.T) {
	remote, clone := setup(t, "dev")
	local := testrepo.Commit(t, clone, "local only")
	testrepo.PushFrom(t, remote, "dev", "remote work")

	res := Sync(context.Background(), repo(clone), Options{})
	if res.Outcome != Skipped || !strings.Contains(res.Detail, "1 commit") {
		t.Fatalf("outcome = %s (%s), want skipped for a diverged branch", res.Outcome, res.Detail)
	}
	if got := testrepo.Git(t, clone, "rev-parse", "HEAD"); got != local {
		t.Fatal("diverged local branch was moved")
	}
}

func TestDryRunMovesNothing(t *testing.T) {
	remote, clone := setup(t, "dev")
	before := testrepo.Git(t, clone, "rev-parse", "HEAD")
	testrepo.PushFrom(t, remote, "dev", "remote work")

	res := Sync(context.Background(), repo(clone), Options{DryRun: true})
	if res.Outcome != Updated {
		t.Fatalf("outcome = %s (%s), want updated (planned)", res.Outcome, res.Detail)
	}
	if got := testrepo.Git(t, clone, "rev-parse", "HEAD"); got != before {
		t.Fatal("dry run moved HEAD")
	}
}

func TestFollowsChangedRemoteDefaultAndFixesOriginHead(t *testing.T) {
	remote, clone := setup(t, "main")
	// The remote's default changes after the clone was made; the cached
	// origin/HEAD still says main.
	testrepo.PushFrom(t, remote, "main", "base")
	seed := testrepo.Clone(t, remote, t.TempDir(), "brancher")
	testrepo.Git(t, seed, "switch", "--quiet", "-c", "dev")
	testrepo.Git(t, seed, "push", "--quiet", "origin", "dev")
	testrepo.Git(t, remote, "symbolic-ref", "HEAD", "refs/heads/dev")

	res := Sync(context.Background(), repo(clone), Options{})
	if res.Default != "dev" {
		t.Fatalf("default = %q, want dev", res.Default)
	}
	if res.HeadFixed != "main" {
		t.Fatalf("headFixed = %q, want main", res.HeadFixed)
	}
	if got := testrepo.Git(t, clone, "symbolic-ref", "--short", "refs/remotes/origin/HEAD"); got != "origin/dev" {
		t.Fatalf("origin/HEAD = %s, want origin/dev", got)
	}
	if res.Outcome != Skipped || !strings.Contains(res.Detail, "no local dev") {
		t.Fatalf("outcome = %s (%s), want skipped: no local dev branch", res.Outcome, res.Detail)
	}
}

func TestSkipsDefaultCheckedOutInAnotherWorktree(t *testing.T) {
	remote, clone := setup(t, "dev")
	testrepo.Git(t, clone, "switch", "--quiet", "-c", "feat/x")
	wt := filepath.Join(t.TempDir(), "wt")
	testrepo.Git(t, clone, "worktree", "add", "--quiet", wt, "dev")
	testrepo.PushFrom(t, remote, "dev", "remote work")

	res := Sync(context.Background(), repo(clone), Options{})
	if res.Outcome != Skipped || !strings.Contains(res.Detail, "worktree") {
		t.Fatalf("outcome = %s (%s), want skipped for another worktree", res.Outcome, res.Detail)
	}
}

func TestUpToDate(t *testing.T) {
	_, clone := setup(t, "dev")
	res := Sync(context.Background(), repo(clone), Options{})
	if res.Outcome != UpToDate {
		t.Fatalf("outcome = %s (%s), want up-to-date", res.Outcome, res.Detail)
	}
}
