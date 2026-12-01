# orchard architecture

orchard is a single Go binary. Each command finds the repositories under a workspace folder, runs the same per-repository function on all of them with bounded concurrency, and prints the results as a table or JSON. Every repository is handled on its own: a failure in one is reported in its row and never stops the others.

All git work goes through the `git` executable rather than a git library, so orchard sees exactly what the user's own git sees: credentials, SSH config, worktrees, and alternates included.

## What orchard is not

- It never switches the checked-out branch, rewrites history, or force-moves a ref: `sync` only fast-forwards, and the only thing that deletes anything is `clean --apply`.
- It isn't a service. It runs once per invocation.

## Major components

### [cmd/orchard](cmd/orchard)

The entry point. It parses the `status`, `sync`, `doctor`, `clean`, `exec`, and `version` subcommands and their flags, resolves the workspace folder, loads the settings file, discovers the repositories, runs the command across them, and picks the exit code: `0` for success, `1` when a repository failed or `doctor` warned, and `2` for a usage error.

The workspace folder is `--root` when given. Otherwise, when the current folder is inside a repository, it is the parent of that repository's main checkout, found through `git rev-parse --git-common-dir`, so a linked worktree parked inside its repository resolves to the same workspace. Otherwise it is the current folder.

### [internal/workspace](internal/workspace)

Lists the direct children of the workspace folder that hold a `.git` entry, a directory for a clone or a file for a linked worktree. Hidden folders other than `.github` and the built-in tooling names are skipped.

### [internal/gitx](internal/gitx)

Runs git in a directory. It strips `GIT_DIR`, `GIT_WORK_TREE`, and the other variables that pin git to one repository, since a hook or parent git process can export them and they would redirect every command. It also sets `GIT_TERMINAL_PROMPT=0` so a missing credential fails instead of waiting for input, and `LC_ALL=C` so output parsing is stable.

### [internal/repoinfo](internal/repoinfo)

The shared reads: current branch, dirty state, the remote's live default branch (`git ls-remote --symref origin HEAD`), the cached `origin/HEAD`, ahead/behind counts, ancestry, upstream, and which worktree has a branch checked out.

### [internal/cleaner](internal/cleaner)

`clean`'s planner and executor. It decides whether a branch is done (an ancestor of the default branch; a squash merge, found by building a throwaway commit holding the branch's tree on its merge base and asking `git cherry` whether an equivalent patch is upstream; or at the default branch with its upstream gone), removes clean linked worktrees before their branches, and walks `.worktrees/` for folders git no longer has registered. The open pull request lookup is a function argument (`GHOpenPRs` in production, a fake in tests), and any error from it makes the whole repository keep everything.

### [internal/execer](internal/execer)

Runs one user command in a repository folder without a shell, with the repository-pinning git variables removed but the user's locale and prompts left alone.

### [internal/status](internal/status), [internal/syncer](internal/syncer), [internal/doctor](internal/doctor)

One package per command, each exposing a function that takes one repository and returns one result. `syncer` moves a local branch either with `git merge --ff-only` (when it is checked out) or with a compare-and-swap `git update-ref` (when it is not), so a concurrent change to the ref makes the update fail instead of being overwritten. `doctor` returns findings with a severity and a fix command; only findings marked fixable, which change remote metadata alone, are applied by `--fix`.

### [internal/pool](internal/pool), [internal/report](internal/report), [internal/config](internal/config)

`pool.Map` runs a function over the repositories with a concurrency limit and keeps the input order. `report` renders results. `config` loads `orchard.json`.

### [internal/testrepo](internal/testrepo)

Test helpers that build real bare remotes and clones in temporary folders, with git's global and system config isolated so a developer's settings cannot change a test.

## Testing

Tests run real git against temporary repositories instead of mocking it, since what matters is how git behaves: fast-forward rules, worktree locks, symbolic refs. The `doctor` remote-URL check takes its GitHub lookup as a function, so tests pass a fake rather than calling `gh`.

## Releases

gala plans and cuts releases from Conventional Commits when a promotion lands on `main` (`.gala.toml`, `.github/workflows/release.yml`). The release workflow then attaches Linux and Windows binaries, built from the tag, to the GitHub Release.
