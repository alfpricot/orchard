// Package testrepo builds throwaway git remotes and clones for tests.
package testrepo

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// Isolate points git at an empty global config and turns off the system
// config, so a developer's signing, hooks, or aliases cannot change a test.
func Isolate(t *testing.T) {
	t.Helper()
	dir := t.TempDir()
	global := filepath.Join(dir, "gitconfig")
	if err := os.WriteFile(global, []byte("[init]\n\tdefaultBranch = main\n[protocol \"file\"]\n\tallow = always\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GIT_CONFIG_GLOBAL", global)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	t.Setenv("GIT_AUTHOR_NAME", "Test")
	t.Setenv("GIT_AUTHOR_EMAIL", "test@example.com")
	t.Setenv("GIT_COMMITTER_NAME", "Test")
	t.Setenv("GIT_COMMITTER_EMAIL", "test@example.com")
	for _, v := range []string{"GIT_DIR", "GIT_WORK_TREE", "GIT_INDEX_FILE"} {
		t.Setenv(v, "")
		_ = os.Unsetenv(v)
	}
}

// Git runs git in dir and fails the test on error.
func Git(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %s in %s: %v\n%s", strings.Join(args, " "), dir, err, out)
	}
	return strings.TrimSpace(string(out))
}

// Remote creates a bare repository whose HEAD names defaultBranch, with one
// commit on that branch, and returns its path.
func Remote(t *testing.T, defaultBranch string) string {
	t.Helper()
	base := t.TempDir()
	bare := filepath.Join(base, "remote.git")
	Git(t, base, "init", "--quiet", "--bare", bare)
	Git(t, bare, "symbolic-ref", "HEAD", "refs/heads/"+defaultBranch)
	seed := filepath.Join(base, "seed")
	Git(t, base, "clone", "--quiet", bare, seed)
	Git(t, seed, "switch", "--quiet", "-c", defaultBranch)
	Commit(t, seed, "seed")
	Git(t, seed, "push", "--quiet", "origin", defaultBranch)
	return bare
}

// Clone clones remote into parent/name and returns the clone's path.
func Clone(t *testing.T, remote, parent, name string) string {
	t.Helper()
	dir := filepath.Join(parent, name)
	Git(t, parent, "clone", "--quiet", remote, dir)
	return dir
}

// Commit adds a file named after msg and commits it.
func Commit(t *testing.T, dir, msg string) string {
	t.Helper()
	name := strings.NewReplacer(" ", "-", "/", "-").Replace(msg) + ".txt"
	if err := os.WriteFile(filepath.Join(dir, name), []byte(msg+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	Git(t, dir, "add", name)
	Git(t, dir, "commit", "--quiet", "--no-verify", "-m", msg)
	return Git(t, dir, "rev-parse", "HEAD")
}

// PushFrom commits msg in a fresh clone of remote on branch and pushes it,
// moving the remote ahead of every existing clone.
func PushFrom(t *testing.T, remote, branch, msg string) string {
	t.Helper()
	tmp := t.TempDir()
	dir := Clone(t, remote, tmp, "pusher")
	Git(t, dir, "switch", "--quiet", branch)
	sha := Commit(t, dir, msg)
	Git(t, dir, "push", "--quiet", "origin", branch)
	return sha
}
