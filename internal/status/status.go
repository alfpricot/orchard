// Package status reports where each checkout stands against its remote's
// default branch.
package status

import (
	"context"

	"github.com/alfpricot/orchard/internal/repoinfo"
	"github.com/alfpricot/orchard/internal/workspace"
)

// Row is one repository's status.
type Row struct {
	Repo          string `json:"repo"`
	Branch        string `json:"branch"`
	Default       string `json:"default"`
	DefaultSource string `json:"defaultSource"` // "remote" or "cached"
	Dirty         bool   `json:"dirty"`
	// Ahead and Behind compare the checked-out branch with the remote's
	// default branch as of the last fetch.
	Ahead  int    `json:"ahead"`
	Behind int    `json:"behind"`
	Error  string `json:"error,omitempty"`
}

// Options control how status resolves the default branch.
type Options struct {
	// Offline reads the default branch from refs/remotes/origin/HEAD instead
	// of asking the remote. Faster, but the cached value can be stale.
	Offline bool
}

// Check builds the status row for one repository.
func Check(ctx context.Context, r workspace.Repo, opts Options) Row {
	row := Row{Repo: r.Name}
	fail := func(err error) Row {
		row.Error = err.Error()
		return row
	}
	var err error
	if row.Branch, err = repoinfo.CurrentBranch(ctx, r.Path); err != nil {
		return fail(err)
	}
	if row.Dirty, err = repoinfo.Dirty(ctx, r.Path); err != nil {
		return fail(err)
	}
	if opts.Offline {
		row.DefaultSource = "cached"
		row.Default, err = repoinfo.CachedDefault(ctx, r.Path)
	} else {
		row.DefaultSource = "remote"
		row.Default, err = repoinfo.RemoteDefault(ctx, r.Path)
	}
	if err != nil {
		return fail(err)
	}
	if row.Default == "" {
		return row
	}
	target := "refs/remotes/" + repoinfo.Remote + "/" + row.Default
	ok, err := repoinfo.RefExists(ctx, r.Path, target)
	if err != nil {
		return fail(err)
	}
	if !ok {
		return row
	}
	if row.Ahead, row.Behind, err = repoinfo.AheadBehind(ctx, r.Path, "HEAD", target); err != nil {
		return fail(err)
	}
	return row
}
