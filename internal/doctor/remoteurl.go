package doctor

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"regexp"
	"strings"

	"github.com/alfpricot/orchard/internal/repoinfo"
	"github.com/alfpricot/orchard/internal/workspace"
)

// Lookup returns the current "owner/name" GitHub reports for owner/name.
// GitHub keeps redirecting a renamed or transferred repository, so asking
// for the old name answers with the new one.
type Lookup func(ctx context.Context, owner, name string) (string, error)

// ErrNoGH means the GitHub CLI is not installed.
var ErrNoGH = errors.New("gh is not installed")

// GHLookup asks the GitHub CLI.
func GHLookup(ctx context.Context, owner, name string) (string, error) {
	if _, err := exec.LookPath("gh"); err != nil {
		return "", ErrNoGH
	}
	out, err := exec.CommandContext(ctx, "gh", "api", "repos/"+owner+"/"+name, "--jq", ".full_name").Output()
	if err != nil {
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			return "", fmt.Errorf("gh api: %s", strings.TrimSpace(string(exitErr.Stderr)))
		}
		return "", err
	}
	return strings.TrimSpace(string(out)), nil
}

// githubURL is a parsed GitHub remote URL, keeping its form so a rewrite
// uses the same transport.
type githubURL struct {
	prefix string // everything before owner/name
	owner  string
	name   string
	suffix string // ".git" or ""
}

var githubURLPattern = regexp.MustCompile(`^((?:https?://(?:[^@/]+@)?github\.com/)|(?:ssh://git@github\.com/)|(?:git@github\.com:))([^/]+)/([^/]+?)(\.git)?/?$`)

func parseGitHubURL(raw string) (githubURL, bool) {
	m := githubURLPattern.FindStringSubmatch(strings.TrimSpace(raw))
	if m == nil {
		return githubURL{}, false
	}
	return githubURL{prefix: m[1], owner: m[2], name: m[3], suffix: m[4]}, true
}

func (u githubURL) with(fullName string) string {
	return u.prefix + fullName + u.suffix
}

func checkRemoteURL(ctx context.Context, r workspace.Repo, lookup Lookup) []Finding {
	if lookup == nil {
		return nil
	}
	raw, err := repoinfo.RemoteURL(ctx, r.Path)
	if err != nil {
		return []Finding{{Check: CheckRemote, Severity: Warn, Message: "no origin remote: " + err.Error()}}
	}
	u, ok := parseGitHubURL(raw)
	if !ok {
		return nil
	}
	current, err := lookup(ctx, u.owner, u.name)
	if err != nil {
		return []Finding{{Check: CheckGitHubLooks, Severity: Info, Message: "skipped the remote-url check: " + err.Error()}}
	}
	have := u.owner + "/" + u.name
	if current == "" || current == have {
		return nil
	}
	args := []string{"remote", "set-url", repoinfo.Remote, u.with(current)}
	f := Finding{
		Check:   CheckRemoteURL,
		Fix:     "git " + strings.Join(args, " "),
		Fixable: true,
		fixArgs: args,
	}
	if strings.EqualFold(current, have) {
		f.Severity = Info
		f.Message = fmt.Sprintf("origin says %s; GitHub spells it %s", have, current)
	} else {
		f.Severity = Warn
		f.Message = fmt.Sprintf("origin points at %s, which GitHub now redirects to %s", have, current)
	}
	return []Finding{f}
}
