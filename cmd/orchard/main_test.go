package main

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/alfpricot/orchard/internal/testrepo"
)

func workspaceWithTwoRepos(t *testing.T) string {
	t.Helper()
	testrepo.Isolate(t)
	root := t.TempDir()
	testrepo.Clone(t, testrepo.Remote(t, "dev"), root, "alpha")
	beta := testrepo.Clone(t, testrepo.Remote(t, "main"), root, "beta")
	testrepo.Git(t, beta, "switch", "--quiet", "-c", "feat/y")
	return root
}

func runCLI(t *testing.T, args ...string) (int, string, string) {
	t.Helper()
	var out, errOut bytes.Buffer
	code := run(context.Background(), args, &out, &errOut)
	return code, out.String(), errOut.String()
}

func TestStatusJSON(t *testing.T) {
	root := workspaceWithTwoRepos(t)
	code, out, errOut := runCLI(t, "status", "--root", root, "--json")
	if code != exitOK {
		t.Fatalf("exit = %d, stderr = %s", code, errOut)
	}
	var rows []struct{ Repo, Branch, Default string }
	if err := json.Unmarshal([]byte(out), &rows); err != nil {
		t.Fatalf("output is not JSON: %v\n%s", err, out)
	}
	if len(rows) != 2 || rows[0].Repo != "alpha" || rows[0].Default != "dev" || rows[1].Branch != "feat/y" {
		t.Fatalf("rows = %+v", rows)
	}
}

func TestDoctorWarnsAndExitsOne(t *testing.T) {
	root := workspaceWithTwoRepos(t)
	code, out, _ := runCLI(t, "doctor", "--root", root, "--no-github")
	if code != exitProblems {
		t.Fatalf("exit = %d, want %d (beta is parked on a merged branch)\n%s", code, exitProblems, out)
	}
	if !strings.Contains(out, "merged-branch") || !strings.Contains(out, "beta") {
		t.Fatalf("output does not name the finding:\n%s", out)
	}
}

func TestSyncTable(t *testing.T) {
	root := workspaceWithTwoRepos(t)
	code, out, errOut := runCLI(t, "sync", "--root", root, "--repo", "alpha")
	if code != exitOK {
		t.Fatalf("exit = %d, stderr = %s", code, errOut)
	}
	if !strings.Contains(out, "up-to-date") || strings.Contains(out, "beta") {
		t.Fatalf("unexpected output:\n%s", out)
	}
}

func TestUsageErrors(t *testing.T) {
	root := workspaceWithTwoRepos(t)
	cases := [][]string{
		{},
		{"frobnicate"},
		{"status", "--dry-run", "--root", root},
		{"sync", "--root", root, "--repo", "missing"},
		{"status", "--root", root, "extra"},
	}
	for _, args := range cases {
		if code, _, _ := runCLI(t, args...); code != exitUsage {
			t.Errorf("orchard %v exit = %d, want %d", args, code, exitUsage)
		}
	}
}

func TestResolveRootFromInsideRepoAndWorktree(t *testing.T) {
	root := workspaceWithTwoRepos(t)
	alpha := filepath.Join(root, "alpha")
	wt := filepath.Join(alpha, ".worktrees", "feat")
	testrepo.Git(t, alpha, "worktree", "add", "--quiet", "-b", "feat/wt", wt)

	for _, dir := range []string{alpha, filepath.Join(alpha, "sub"), wt} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		t.Chdir(dir)
		got, err := resolveRoot(context.Background(), "")
		if err != nil {
			t.Fatal(err)
		}
		if !samePath(t, got, root) {
			t.Errorf("from %s: root = %s, want %s", dir, got, root)
		}
	}
}

func samePath(t *testing.T, a, b string) bool {
	t.Helper()
	ra, errA := filepath.EvalSymlinks(a)
	rb, errB := filepath.EvalSymlinks(b)
	return errA == nil && errB == nil && ra == rb
}

func TestExec(t *testing.T) {
	root := workspaceWithTwoRepos(t)
	code, out, errOut := runCLI(t, "exec", "--root", root, "--", "git", "branch", "--show-current")
	if code != exitOK {
		t.Fatalf("exit = %d, stderr = %s", code, errOut)
	}
	if !strings.Contains(out, "==> alpha (ok)\ndev\n") || !strings.Contains(out, "==> beta (ok)\nfeat/y\n") {
		t.Fatalf("unexpected output:\n%s", out)
	}

	code, out, _ = runCLI(t, "exec", "--root", root, "--jobs", "2", "--json", "--", "git", "rev-parse", "--verify", "refs/heads/feat/y")
	if code != exitProblems {
		t.Fatalf("exit = %d, want %d when a repository's command fails\n%s", code, exitProblems, out)
	}
	var results []struct {
		Repo     string
		ExitCode int
	}
	if err := json.Unmarshal([]byte(out), &results); err != nil || len(results) != 2 || results[0].ExitCode == 0 || results[1].ExitCode != 0 {
		t.Fatalf("results = %+v (%v)", results, err)
	}

	if code, _, _ := runCLI(t, "exec", "--root", root); code != exitUsage {
		t.Fatalf("exec with no command: exit = %d, want %d", code, exitUsage)
	}
}

func TestCleanFailsClosedWithoutGitHub(t *testing.T) {
	root := workspaceWithTwoRepos(t)
	// The test remotes are local folders, so the open pull request lookup
	// cannot run and clean must keep everything.
	code, out, errOut := runCLI(t, "clean", "--root", root, "--apply")
	if code != exitOK {
		t.Fatalf("exit = %d, stderr = %s", code, errOut)
	}
	if !strings.Contains(out, "keeping every branch and worktree") {
		t.Fatalf("missing fail-closed warning:\n%s", out)
	}
	if code, _, _ := runCLI(t, "status", "--root", root, "--apply"); code != exitUsage {
		t.Fatalf("--apply on status: exit = %d, want %d", code, exitUsage)
	}
}
