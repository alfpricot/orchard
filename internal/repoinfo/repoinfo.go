// Package repoinfo reads the facts about one checkout that every command needs.
package repoinfo

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/alfpricot/orchard/internal/gitx"
)

// Remote is the remote orchard works against.
const Remote = "origin"

// ErrNoDefault means the remote did not report a default branch.
var ErrNoDefault = errors.New("remote reports no default branch")

// CurrentBranch returns the checked-out branch, or "" for a detached HEAD.
func CurrentBranch(ctx context.Context, dir string) (string, error) {
	out, err := gitx.Run(ctx, dir, "symbolic-ref", "--quiet", "--short", "HEAD")
	if err != nil {
		if gitx.ExitCode(err) == 1 {
			return "", nil
		}
		return "", err
	}
	return out, nil
}

// Dirty reports whether the working tree has staged, unstaged, or untracked
// changes. Ignored files do not count.
func Dirty(ctx context.Context, dir string) (bool, error) {
	out, err := gitx.Run(ctx, dir, "status", "--porcelain", "--untracked-files=normal")
	if err != nil {
		return false, err
	}
	return out != "", nil
}

// RemoteDefault asks the remote which branch its HEAD points at. This is the
// live answer: refs/remotes/origin/HEAD is only a copy taken at clone time
// (or the last `git remote set-head`), and git fetch never refreshes it.
func RemoteDefault(ctx context.Context, dir string) (string, error) {
	out, err := gitx.Run(ctx, dir, "ls-remote", "--symref", Remote, "HEAD")
	if err != nil {
		return "", err
	}
	return parseSymref(out)
}

func parseSymref(out string) (string, error) {
	sc := bufio.NewScanner(strings.NewReader(out))
	for sc.Scan() {
		line := sc.Text()
		rest, ok := strings.CutPrefix(line, "ref: ")
		if !ok {
			continue
		}
		ref, _, _ := strings.Cut(rest, "\t")
		if branch, ok := strings.CutPrefix(ref, "refs/heads/"); ok && branch != "" {
			return branch, nil
		}
	}
	return "", ErrNoDefault
}

// CachedDefault returns the branch refs/remotes/origin/HEAD points at, or ""
// when the clone has no such ref.
func CachedDefault(ctx context.Context, dir string) (string, error) {
	out, err := gitx.Run(ctx, dir, "symbolic-ref", "--quiet", "--short", "refs/remotes/"+Remote+"/HEAD")
	if err != nil {
		if gitx.ExitCode(err) > 0 {
			return "", nil
		}
		return "", err
	}
	return strings.TrimPrefix(out, Remote+"/"), nil
}

// RefExists reports whether ref resolves to a commit.
func RefExists(ctx context.Context, dir, ref string) (bool, error) {
	return gitx.Succeeds(ctx, dir, "rev-parse", "--verify", "--quiet", ref+"^{commit}")
}

// AheadBehind counts the commits in left that are not in right (ahead) and
// the commits in right that are not in left (behind).
func AheadBehind(ctx context.Context, dir, left, right string) (ahead, behind int, err error) {
	out, err := gitx.Run(ctx, dir, "rev-list", "--left-right", "--count", left+"..."+right)
	if err != nil {
		return 0, 0, err
	}
	fields := strings.Fields(out)
	if len(fields) != 2 {
		return 0, 0, fmt.Errorf("unexpected rev-list output %q", out)
	}
	if ahead, err = strconv.Atoi(fields[0]); err != nil {
		return 0, 0, err
	}
	if behind, err = strconv.Atoi(fields[1]); err != nil {
		return 0, 0, err
	}
	return ahead, behind, nil
}

// IsAncestor reports whether a is an ancestor of (or equal to) b.
func IsAncestor(ctx context.Context, dir, a, b string) (bool, error) {
	return gitx.Succeeds(ctx, dir, "merge-base", "--is-ancestor", a, b)
}

// RemoteURL returns the fetch URL of the remote.
func RemoteURL(ctx context.Context, dir string) (string, error) {
	return gitx.Run(ctx, dir, "remote", "get-url", Remote)
}

// Upstream returns the upstream ref configured for branch (for example
// "refs/remotes/origin/feat/x"), or "" when none is set.
func Upstream(ctx context.Context, dir, branch string) (string, error) {
	out, err := gitx.Run(ctx, dir, "for-each-ref", "--format=%(upstream)", "refs/heads/"+branch)
	if err != nil {
		return "", err
	}
	return out, nil
}

// WorktreeFor returns the path of another worktree that has branch checked
// out, or "" when no other worktree does. self is this checkout's path.
func WorktreeFor(ctx context.Context, dir, branch, self string) (string, error) {
	out, err := gitx.Run(ctx, dir, "worktree", "list", "--porcelain")
	if err != nil {
		return "", err
	}
	var path string
	for line := range strings.SplitSeq(out, "\n") {
		if p, ok := strings.CutPrefix(line, "worktree "); ok {
			path = p
			continue
		}
		if b, ok := strings.CutPrefix(line, "branch "); ok && b == "refs/heads/"+branch && !samePath(path, self) {
			return path, nil
		}
	}
	return "", nil
}
