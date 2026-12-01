// Package doctor checks each checkout for problems that make later git and
// GitHub commands misbehave, and says how to fix each one.
package doctor

import (
	"context"
	"fmt"
	"strings"

	"github.com/alfpricot/orchard/internal/gitx"
	"github.com/alfpricot/orchard/internal/repoinfo"
	"github.com/alfpricot/orchard/internal/workspace"
)

// Severity levels. Only Warn findings make doctor exit non-zero.
const (
	Warn = "warn"
	Info = "info"
)

// Check names.
const (
	CheckRemote      = "remote-unreachable"
	CheckRemoteURL   = "remote-url"
	CheckOriginHead  = "origin-head"
	CheckMerged      = "merged-branch"
	CheckUpstream    = "upstream-gone"
	CheckHusky       = "husky-hooks"
	CheckPreCommit   = "pre-commit-hooks"
	CheckNpmScope    = "npm-scope"
	CheckGitHubLooks = "github-lookup"
)

// Finding is one problem in one repository.
type Finding struct {
	Repo     string `json:"repo"`
	Check    string `json:"check"`
	Severity string `json:"severity"`
	Message  string `json:"message"`
	// Fix is a command that repairs the problem, run from the repository.
	Fix string `json:"fix,omitempty"`
	// Fixable marks findings that `doctor --fix` applies by itself. Only
	// metadata repairs qualify; nothing that touches branches or files.
	Fixable bool `json:"fixable,omitempty"`
	fixArgs []string
}

// Options control which checks run and how.
type Options struct {
	// NpmScopes maps an npm scope to the registry URL its .npmrc line needs.
	NpmScopes map[string]string
	// Lookup resolves a GitHub repository's current owner/name. Nil skips
	// the remote-url check.
	Lookup Lookup
	// Fix applies the fixable findings and reports them as fixed.
	Fix bool
}

// Report is the outcome for one repository.
type Report struct {
	Repo     string    `json:"repo"`
	Findings []Finding `json:"findings"`
	Fixed    []Finding `json:"fixed,omitempty"`
}

// Run checks one repository.
func Run(ctx context.Context, r workspace.Repo, opts Options) Report {
	rep := Report{Repo: r.Name}
	add := func(f Finding) {
		f.Repo = r.Name
		rep.Findings = append(rep.Findings, f)
	}
	for _, f := range checkRemoteURL(ctx, r, opts.Lookup) {
		add(f)
	}

	def, err := repoinfo.RemoteDefault(ctx, r.Path)
	if err != nil {
		add(Finding{Check: CheckRemote, Severity: Warn, Message: "cannot read the remote's default branch: " + err.Error()})
	} else {
		for _, f := range checkBranches(ctx, r, def) {
			add(f)
		}
	}
	for _, f := range checkHooks(ctx, r) {
		add(f)
	}
	for _, f := range checkNpmScopes(r, opts.NpmScopes) {
		add(f)
	}
	if opts.Fix {
		rep = applyFixes(ctx, r, rep)
	}
	return rep
}

func applyFixes(ctx context.Context, r workspace.Repo, rep Report) Report {
	var left []Finding
	for _, f := range rep.Findings {
		if !f.Fixable {
			left = append(left, f)
			continue
		}
		if _, err := gitx.Run(ctx, r.Path, f.fixArgs...); err != nil {
			f.Message += fmt.Sprintf(" (fix failed: %v)", err)
			left = append(left, f)
			continue
		}
		rep.Fixed = append(rep.Fixed, f)
	}
	rep.Findings = left
	return rep
}

// checkBranches covers the cached origin/HEAD, a checkout parked on a branch
// that is already merged, and a branch whose upstream was deleted.
func checkBranches(ctx context.Context, r workspace.Repo, def string) []Finding {
	var out []Finding
	cached, err := repoinfo.CachedDefault(ctx, r.Path)
	if err == nil && cached != def {
		was := cached
		if was == "" {
			was = "unset"
		}
		args := []string{"remote", "set-head", repoinfo.Remote, def}
		out = append(out, Finding{
			Check:    CheckOriginHead,
			Severity: Warn,
			Message:  fmt.Sprintf("refs/remotes/origin/HEAD is %s, but the remote's default branch is %s", was, def),
			Fix:      "git " + strings.Join(args, " "),
			Fixable:  true,
			fixArgs:  args,
		})
	}

	current, err := repoinfo.CurrentBranch(ctx, r.Path)
	if err != nil || current == "" || current == def {
		return out
	}
	remoteDef := "refs/remotes/" + repoinfo.Remote + "/" + def
	if ok, _ := repoinfo.RefExists(ctx, r.Path, remoteDef); ok {
		if merged, _ := repoinfo.IsAncestor(ctx, r.Path, "refs/heads/"+current, remoteDef); merged {
			out = append(out, Finding{
				Check:    CheckMerged,
				Severity: Warn,
				Message:  fmt.Sprintf("checked out on %s, which is already merged into %s", current, def),
				Fix:      "git switch " + def,
			})
			return out
		}
	}
	upstream, err := repoinfo.Upstream(ctx, r.Path, current)
	if err == nil && upstream != "" {
		if ok, _ := repoinfo.RefExists(ctx, r.Path, upstream); !ok {
			out = append(out, Finding{
				Check:    CheckUpstream,
				Severity: Warn,
				Message:  fmt.Sprintf("checked out on %s, whose upstream %s no longer exists (often deleted after a squash merge)", current, strings.TrimPrefix(upstream, "refs/remotes/")),
				Fix:      "git switch " + def,
			})
		}
	}
	return out
}
