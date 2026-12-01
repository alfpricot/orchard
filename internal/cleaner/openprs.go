package cleaner

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"strings"

	"github.com/alfpricot/orchard/internal/ghurl"
	"github.com/alfpricot/orchard/internal/repoinfo"
)

// GHOpenPRs lists open pull request head branches with the GitHub CLI. It
// names the repository explicitly, from origin's URL, because gh would
// otherwise pick an upstream remote when one exists.
func GHOpenPRs(ctx context.Context, dir string) (map[string]bool, error) {
	raw, err := repoinfo.RemoteURL(ctx, dir)
	if err != nil {
		return nil, err
	}
	u, ok := ghurl.Parse(raw)
	if !ok {
		return nil, fmt.Errorf("origin is not a GitHub repository (%s)", raw)
	}
	if _, err := exec.LookPath("gh"); err != nil {
		return nil, errors.New("gh is not installed")
	}
	cmd := exec.CommandContext(ctx, "gh", "pr", "list", "--repo", u.Slug(), "--state", "open",
		"--limit", "1000", "--json", "headRefName", "--jq", ".[].headRefName")
	out, err := cmd.Output()
	if err != nil {
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			return nil, fmt.Errorf("gh pr list: %s", strings.TrimSpace(string(exitErr.Stderr)))
		}
		return nil, err
	}
	open := map[string]bool{}
	for line := range strings.SplitSeq(string(out), "\n") {
		if line = strings.TrimSpace(line); line != "" {
			open[line] = true
		}
	}
	return open, nil
}
