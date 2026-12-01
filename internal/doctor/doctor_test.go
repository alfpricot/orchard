package doctor

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/alfpricot/orchard/internal/testrepo"
	"github.com/alfpricot/orchard/internal/workspace"
)

func setup(t *testing.T, def string) (remote, clone string) {
	t.Helper()
	testrepo.Isolate(t)
	remote = testrepo.Remote(t, def)
	clone = testrepo.Clone(t, remote, t.TempDir(), "app")
	return remote, clone
}

func repo(dir string) workspace.Repo { return workspace.Repo{Name: filepath.Base(dir), Path: dir} }

func checks(rep Report) map[string]Finding {
	out := map[string]Finding{}
	for _, f := range rep.Findings {
		out[f.Check] = f
	}
	return out
}

func TestCleanCloneHasNoFindings(t *testing.T) {
	_, clone := setup(t, "dev")
	rep := Run(context.Background(), repo(clone), Options{})
	if len(rep.Findings) != 0 {
		t.Fatalf("findings = %+v, want none", rep.Findings)
	}
}

func TestStaleOriginHeadIsFoundAndFixed(t *testing.T) {
	remote, clone := setup(t, "main")
	seed := testrepo.Clone(t, remote, t.TempDir(), "brancher")
	testrepo.Git(t, seed, "switch", "--quiet", "-c", "dev")
	testrepo.Git(t, seed, "push", "--quiet", "origin", "dev")
	testrepo.Git(t, remote, "symbolic-ref", "HEAD", "refs/heads/dev")
	testrepo.Git(t, clone, "fetch", "--quiet")

	rep := Run(context.Background(), repo(clone), Options{})
	if _, ok := checks(rep)[CheckOriginHead]; !ok {
		t.Fatalf("findings = %+v, want %s", rep.Findings, CheckOriginHead)
	}
	rep = Run(context.Background(), repo(clone), Options{Fix: true})
	if len(rep.Fixed) != 1 || rep.Fixed[0].Check != CheckOriginHead {
		t.Fatalf("fixed = %+v, want the origin-head fix", rep.Fixed)
	}
	if got := testrepo.Git(t, clone, "symbolic-ref", "--short", "refs/remotes/origin/HEAD"); got != "origin/dev" {
		t.Fatalf("origin/HEAD = %s after --fix, want origin/dev", got)
	}
}

func TestParkedOnMergedBranch(t *testing.T) {
	_, clone := setup(t, "dev")
	testrepo.Git(t, clone, "switch", "--quiet", "-c", "feat/done")
	rep := Run(context.Background(), repo(clone), Options{})
	if f, ok := checks(rep)[CheckMerged]; !ok || f.Fix != "git switch dev" {
		t.Fatalf("findings = %+v, want %s with a switch fix", rep.Findings, CheckMerged)
	}
}

func TestUpstreamGone(t *testing.T) {
	_, clone := setup(t, "dev")
	testrepo.Git(t, clone, "switch", "--quiet", "-c", "feat/gone")
	testrepo.Commit(t, clone, "unmerged work")
	testrepo.Git(t, clone, "push", "--quiet", "-u", "origin", "feat/gone")
	testrepo.Git(t, clone, "push", "--quiet", "origin", "--delete", "feat/gone")
	testrepo.Git(t, clone, "fetch", "--quiet", "--prune")

	rep := Run(context.Background(), repo(clone), Options{})
	if _, ok := checks(rep)[CheckUpstream]; !ok {
		t.Fatalf("findings = %+v, want %s", rep.Findings, CheckUpstream)
	}
}

func TestHooksNotInstalled(t *testing.T) {
	_, clone := setup(t, "dev")
	if err := os.Mkdir(filepath.Join(clone, ".husky"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(clone, ".pre-commit-config.yaml"), []byte("repos: []\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	rep := Run(context.Background(), repo(clone), Options{})
	got := checks(rep)
	if _, ok := got[CheckHusky]; !ok {
		t.Errorf("findings = %+v, want %s", rep.Findings, CheckHusky)
	}
	if _, ok := got[CheckPreCommit]; !ok {
		t.Errorf("findings = %+v, want %s", rep.Findings, CheckPreCommit)
	}

	testrepo.Git(t, clone, "config", "core.hooksPath", ".husky/_")
	if err := os.MkdirAll(filepath.Join(clone, ".husky", "_"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(clone, ".husky", "_", "pre-commit"), []byte("#!/bin/sh\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	rep = Run(context.Background(), repo(clone), Options{})
	if len(rep.Findings) != 0 {
		t.Fatalf("findings after installing hooks = %+v, want none", rep.Findings)
	}
}

func TestNpmScope(t *testing.T) {
	_, clone := setup(t, "dev")
	pkg := `{"dependencies": {"@acme/lib": "^1.0.0", "left-pad": "1"}}`
	if err := os.WriteFile(filepath.Join(clone, "package.json"), []byte(pkg), 0o600); err != nil {
		t.Fatal(err)
	}
	scopes := map[string]string{"@acme": "https://npm.pkg.github.com", "@other": "https://example.com"}

	rep := Run(context.Background(), repo(clone), Options{NpmScopes: scopes})
	if len(rep.Findings) != 1 || rep.Findings[0].Check != CheckNpmScope {
		t.Fatalf("findings = %+v, want one %s for @acme", rep.Findings, CheckNpmScope)
	}

	npmrc := "# registry\n@acme:registry=https://npm.pkg.github.com/\n"
	if err := os.WriteFile(filepath.Join(clone, ".npmrc"), []byte(npmrc), 0o600); err != nil {
		t.Fatal(err)
	}
	rep = Run(context.Background(), repo(clone), Options{NpmScopes: scopes})
	if len(rep.Findings) != 0 {
		t.Fatalf("findings with .npmrc set = %+v, want none", rep.Findings)
	}
}

func TestRemoteURLRename(t *testing.T) {
	_, clone := setup(t, "dev")
	testrepo.Git(t, clone, "remote", "set-url", "origin", "git@github.com:acme/OldName.git")
	lookup := func(_ context.Context, owner, name string) (string, error) {
		if owner == "acme" && name == "OldName" {
			return "acme/new-name", nil
		}
		return owner + "/" + name, nil
	}
	f := checkRemoteURL(context.Background(), repo(clone), lookup)
	if len(f) != 1 || f[0].Severity != Warn || f[0].Fix != "git remote set-url origin git@github.com:acme/new-name.git" {
		t.Fatalf("findings = %+v, want a rename warning keeping the ssh form", f)
	}

	testrepo.Git(t, clone, "remote", "set-url", "origin", "https://github.com/ACME/new-name")
	lookup = func(context.Context, string, string) (string, error) { return "acme/new-name", nil }
	f = checkRemoteURL(context.Background(), repo(clone), lookup)
	if len(f) != 1 || f[0].Severity != Info || f[0].Fix != "git remote set-url origin https://github.com/acme/new-name" {
		t.Fatalf("findings = %+v, want a case-only note keeping the https form", f)
	}

	lookup = func(context.Context, string, string) (string, error) { return "", ErrNoGH }
	f = checkRemoteURL(context.Background(), repo(clone), lookup)
	if len(f) != 1 || f[0].Check != CheckGitHubLooks || f[0].Severity != Info {
		t.Fatalf("findings = %+v, want an info note when gh is missing", f)
	}
}

func TestParseGitHubURL(t *testing.T) {
	cases := map[string]string{
		"https://github.com/o/r.git":       "o/r",
		"https://github.com/o/r":           "o/r",
		"https://user@github.com/o/r.git":  "o/r",
		"git@github.com:o/r.git":           "o/r",
		"ssh://git@github.com/o/r.git":     "o/r",
		"https://github.com/o/r.with.dots": "o/r.with.dots",
		"https://gitlab.com/o/r.git":       "",
		"/home/someone/remote.git":         "",
	}
	for raw, want := range cases {
		u, ok := parseGitHubURL(raw)
		got := ""
		if ok {
			got = u.owner + "/" + u.name
		}
		if got != want {
			t.Errorf("parseGitHubURL(%q) = %q, want %q", raw, got, want)
		}
	}
}
