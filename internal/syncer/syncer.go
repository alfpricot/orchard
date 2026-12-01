// Package syncer fast-forwards each checkout's local default branch to the
// remote's, without ever switching branches.
package syncer

import (
	"context"
	"fmt"

	"github.com/alfpricot/orchard/internal/gitx"
	"github.com/alfpricot/orchard/internal/repoinfo"
	"github.com/alfpricot/orchard/internal/workspace"
)

// Outcome values a sync can end in.
const (
	Updated  = "updated"    // the local default branch moved forward
	UpToDate = "up-to-date" // nothing to do
	Skipped  = "skipped"    // left alone on purpose; Detail says why
	Failed   = "failed"     // an error stopped this repository
)

// Result is what happened in one repository.
type Result struct {
	Repo    string `json:"repo"`
	Default string `json:"default"`
	Outcome string `json:"outcome"`
	Detail  string `json:"detail,omitempty"`
	From    string `json:"from,omitempty"`
	To      string `json:"to,omitempty"`
	// HeadFixed is set when refs/remotes/origin/HEAD named a stale branch and
	// was repointed at the remote's real default.
	HeadFixed string `json:"headFixed,omitempty"`
}

// Options control a sync run.
type Options struct {
	// DryRun fetches and decides, but moves no local refs.
	DryRun bool
}

// Sync fetches the remote, resolves the remote's live default branch, and
// fast-forwards the local branch of that name. Rules:
//
//   - The checked-out branch is never switched.
//   - When the default branch is checked out here, it is fast-forwarded with
//     merge --ff-only, and only when the working tree is clean.
//   - When it is checked out in another worktree, it is left alone, since
//     moving the ref would leave that worktree's files out of step.
//   - Otherwise the local branch ref moves only when the move is a fast
//     forward, using a compare-and-swap update so a concurrent change wins.
//   - A local default branch that has diverged is never rewritten.
func Sync(ctx context.Context, r workspace.Repo, opts Options) Result {
	res := Result{Repo: r.Name}
	fail := func(err error) Result {
		res.Outcome = Failed
		res.Detail = err.Error()
		return res
	}
	if _, err := gitx.Run(ctx, r.Path, "fetch", "--prune", "--quiet", repoinfo.Remote); err != nil {
		return fail(err)
	}
	def, err := repoinfo.RemoteDefault(ctx, r.Path)
	if err != nil {
		return fail(err)
	}
	res.Default = def

	if res.HeadFixed, err = fixCachedHead(ctx, r.Path, def, opts.DryRun); err != nil {
		return fail(err)
	}

	remoteRef := "refs/remotes/" + repoinfo.Remote + "/" + def
	localRef := "refs/heads/" + def
	hasLocal, err := repoinfo.RefExists(ctx, r.Path, localRef)
	if err != nil {
		return fail(err)
	}
	if !hasLocal {
		return skip(res, "no local "+def+" branch")
	}
	from, err := gitx.Run(ctx, r.Path, "rev-parse", localRef)
	if err != nil {
		return fail(err)
	}
	to, err := gitx.Run(ctx, r.Path, "rev-parse", remoteRef)
	if err != nil {
		return fail(err)
	}
	if from == to {
		res.Outcome = UpToDate
		return res
	}
	ff, err := repoinfo.IsAncestor(ctx, r.Path, localRef, remoteRef)
	if err != nil {
		return fail(err)
	}
	if !ff {
		ahead, _, err := repoinfo.AheadBehind(ctx, r.Path, localRef, remoteRef)
		if err != nil {
			return fail(err)
		}
		if ahead > 0 {
			return skip(res, fmt.Sprintf("local %s has %d commit(s) not on %s/%s", def, ahead, repoinfo.Remote, def))
		}
		return skip(res, "local "+def+" is not behind "+repoinfo.Remote+"/"+def)
	}

	current, err := repoinfo.CurrentBranch(ctx, r.Path)
	if err != nil {
		return fail(err)
	}
	if current == def {
		dirty, err := repoinfo.Dirty(ctx, r.Path)
		if err != nil {
			return fail(err)
		}
		if dirty {
			return skip(res, def+" is checked out with uncommitted changes")
		}
		if !opts.DryRun {
			if _, err := gitx.Run(ctx, r.Path, "merge", "--ff-only", "--quiet", remoteRef); err != nil {
				return fail(err)
			}
		}
	} else {
		other, err := repoinfo.WorktreeFor(ctx, r.Path, def, r.Path)
		if err != nil {
			return fail(err)
		}
		if other != "" {
			return skip(res, def+" is checked out in worktree "+other)
		}
		if !opts.DryRun {
			msg := "orchard sync: fast-forward " + def
			if _, err := gitx.Run(ctx, r.Path, "update-ref", "-m", msg, localRef, to, from); err != nil {
				return fail(err)
			}
		}
	}
	res.Outcome = Updated
	res.From, res.To = from, to
	return res
}

func skip(res Result, why string) Result {
	res.Outcome = Skipped
	res.Detail = why
	return res
}

// fixCachedHead repoints refs/remotes/origin/HEAD at def when it names
// anything else, and returns the stale value it replaced.
func fixCachedHead(ctx context.Context, dir, def string, dryRun bool) (string, error) {
	cached, err := repoinfo.CachedDefault(ctx, dir)
	if err != nil {
		return "", err
	}
	if cached == def {
		return "", nil
	}
	stale := cached
	if stale == "" {
		stale = "(unset)"
	}
	if !dryRun {
		if _, err := gitx.Run(ctx, dir, "remote", "set-head", repoinfo.Remote, def); err != nil {
			return "", err
		}
	}
	return stale, nil
}
