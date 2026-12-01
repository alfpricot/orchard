// Package workspace finds the git repositories directly under a workspace root.
package workspace

import (
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// DefaultSkip lists directory names that hold tooling or scratch state
// rather than repositories.
var DefaultSkip = []string{
	".git", ".cursor", ".worktrees", ".vscode", ".claude", ".agents", ".codex",
	".impeccable", ".issue-bodies", "node_modules", "backups", "deploy",
	"scripts", "docs", "schema",
}

// Repo is one repository checkout under the workspace root.
type Repo struct {
	Name string // directory name
	Path string // absolute path
}

// Discover lists every direct child of root that holds a .git entry (a
// directory for a normal clone, a file for a linked worktree or submodule).
// Directories named in skip are left out. Hidden directories are left out
// too, except ".github", which is commonly a repository of its own. The
// result is sorted by name.
func Discover(root string, skip []string) ([]Repo, error) {
	abs, err := filepath.Abs(root)
	if err != nil {
		return nil, err
	}
	entries, err := os.ReadDir(abs)
	if err != nil {
		return nil, err
	}
	skipSet := make(map[string]bool, len(skip))
	for _, s := range skip {
		skipSet[s] = true
	}
	var repos []Repo
	for _, e := range entries {
		name := e.Name()
		if !isDir(abs, e) || skipSet[name] {
			continue
		}
		if strings.HasPrefix(name, ".") && name != ".github" {
			continue
		}
		dir := filepath.Join(abs, name)
		if _, err := os.Stat(filepath.Join(dir, ".git")); err != nil {
			continue
		}
		repos = append(repos, Repo{Name: name, Path: dir})
	}
	sort.Slice(repos, func(i, j int) bool { return repos[i].Name < repos[j].Name })
	return repos, nil
}

// isDir follows a symlinked entry, so a workspace that links a checkout in
// from elsewhere still lists it.
func isDir(root string, e os.DirEntry) bool {
	if e.IsDir() {
		return true
	}
	if e.Type()&os.ModeSymlink == 0 {
		return false
	}
	info, err := os.Stat(filepath.Join(root, e.Name()))
	return err == nil && info.IsDir()
}

// Filter keeps the repos whose names are in only. An empty only keeps all.
func Filter(repos []Repo, only []string) []Repo {
	if len(only) == 0 {
		return repos
	}
	want := make(map[string]bool, len(only))
	for _, o := range only {
		want[o] = true
	}
	var out []Repo
	for _, r := range repos {
		if want[r.Name] {
			out = append(out, r)
		}
	}
	return out
}
