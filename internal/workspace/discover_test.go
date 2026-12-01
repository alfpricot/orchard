package workspace

import (
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"testing"
)

func TestDiscover(t *testing.T) {
	root := t.TempDir()
	mk := func(rel string, gitDir bool) {
		dir := filepath.Join(root, rel)
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		if gitDir {
			if err := os.Mkdir(filepath.Join(dir, ".git"), 0o700); err != nil {
				t.Fatal(err)
			}
		}
	}
	mk("b-repo", true)
	mk("a-repo", true)
	mk("not-a-repo", false)
	mk(".github", true)
	mk(".hidden", true)
	mk("node_modules", true)
	mk("custom-skip", true)
	// A linked worktree or submodule has a .git file, not a directory.
	mk("worktree", false)
	if err := os.WriteFile(filepath.Join(root, "worktree", ".git"), []byte("gitdir: elsewhere\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	repos, err := Discover(root, slices.Concat(DefaultSkip, []string{"custom-skip"}))
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, r := range repos {
		names = append(names, r.Name)
	}
	want := []string{".github", "a-repo", "b-repo", "worktree"}
	if !reflect.DeepEqual(names, want) {
		t.Fatalf("names = %v, want %v", names, want)
	}

	if got := Filter(repos, []string{"b-repo"}); len(got) != 1 || got[0].Name != "b-repo" {
		t.Fatalf("Filter = %v, want only b-repo", got)
	}
}
