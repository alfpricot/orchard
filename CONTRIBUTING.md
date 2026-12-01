# Contributing to orchard

orchard is a small Go CLI for working across many git checkouts. These are the notes for working on it.

## Before you start

1. Branch from `dev` with a Conventional Commit style name (`feat/…`, `fix/…`, `docs/…`, `chore/…`). A ruleset blocks other branch names. `main` is the release branch, and it gets updated from `dev` through a promotion pull request.
2. Skim [ARCHITECTURE.md](ARCHITECTURE.md).

## Local setup

```bash
go build ./...
just run status --root ..
```

You'll need Go 1.27.4 or newer (see `go.mod`), `git`, and [`just`](https://github.com/casey/just). The dev tools (staticcheck, errcheck, govulncheck, gala) are pinned in `go.mod` and run through `go tool`.

## Checking your work

Before you open a pull request, run:

```bash
just check
```

If it fails on formatting, `just fmt` rewrites every Go file in place. `just build` puts the binary at `./bin/orchard`.

`just check` runs gofmt, `go vet`, `go mod tidy -diff`, staticcheck, errcheck, govulncheck, `go test -race`, a build, and a Windows cross-build. These are the same steps as `.github/workflows/verify.yml`, which runs on every pull request and is a required check.

Tests build real git repositories in temporary folders. Add a test next to any change in how a command treats a repository, and prefer a real repository state over a mock.

## Pull requests

- Open them against `dev`. Feature pull requests squash into it, and every review thread must be resolved before merging.
- Give the pull request a Conventional Commit title (`feat:`, `fix:`, `docs:`, `chore:`, `test:`, and so on). gala plans releases from these, so the type decides the next version.
- Keep each pull request to one change, and link the issue it resolves in the body.
- A promotion from `dev` to `main` merges with a merge commit and needs one approving review.
