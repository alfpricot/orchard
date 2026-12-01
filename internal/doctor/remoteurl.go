package doctor

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"strings"

	"github.com/alfpricot/orchard/internal/ghurl"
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

func checkRemoteURL(ctx context.Context, r workspace.Repo, lookup Lookup) []Finding {
	if lookup == nil {
		return nil
	}
	raw, err := repoinfo.RemoteURL(ctx, r.Path)
	if err != nil {
		return []Finding{{Check: CheckRemote, Severity: Warn, Message: "no origin remote: " + err.Error()}}
	}
	u, ok := ghurl.Parse(raw)
	if !ok {
		return nil
	}
	current, err := lookup(ctx, u.Owner, u.Name)
	if err != nil {
		return []Finding{{Check: CheckGitHubLooks, Severity: Info, Message: "skipped the remote-url check: " + err.Error()}}
	}
	have := u.Slug()
	if current == "" || current == have {
		return nil
	}
	args := []string{"remote", "set-url", repoinfo.Remote, u.With(current)}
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
