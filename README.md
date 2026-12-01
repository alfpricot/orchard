# orchard

orchard works across every git repository in a workspace folder: one command shows where each checkout stands, brings each local default branch up to date, finds the setup problems that make later git and GitHub commands fail, clears away branches and worktrees whose work has landed, or runs a command in every repository.

It is a single Go binary with no dependencies beyond `git` on `PATH`, and it runs on Linux and Windows. The `doctor` command's remote-URL check also uses the GitHub CLI (`gh`) when it is installed.

## Installation

```bash
go install github.com/alfpricot/orchard/cmd/orchard@latest
```

Prebuilt Linux and Windows binaries are attached to each [GitHub Release](https://github.com/alfpricot/orchard/releases).

### Requirements

- `git` 2.40 or newer
- `gh` (optional), signed in, for `doctor`'s remote-URL check
- Go 1.27.4 or newer, only to build from source

## Usage

Run orchard from the workspace folder that holds your checkouts, or from inside any one of them: when the current folder is inside a repository, orchard works on that repository and its siblings. `--root` names the folder explicitly.

```bash
orchard status                 # branch, dirty state, ahead/behind the remote's default branch
orchard sync                   # fetch, then fast-forward each local default branch
orchard sync --dry-run         # say what sync would do, move nothing
orchard doctor                 # find setup problems and print the fix for each
orchard doctor --fix           # also apply the safe metadata fixes
orchard clean                  # list merged branches, their worktrees, and leftover folders
orchard clean --apply          # remove them
orchard exec -- git status -s  # run a command in every repository
orchard status --repo api,web  # only some repositories
orchard status --json          # machine-readable output
```

A repository is any direct child folder with a `.git` entry. Hidden folders are skipped, except `.github`, and so are tooling folders such as `node_modules` and `.worktrees`.

### status

Prints one row per repository: the checked-out branch, the remote's default branch, whether the working tree has changes, and how many commits the checkout is ahead of and behind that default branch as of the last fetch.

The default branch comes from asking the remote (`git ls-remote --symref origin HEAD`). `refs/remotes/origin/HEAD` is only a copy taken when the repository was cloned, and `git fetch` never refreshes it, so after a repository switches its default from `main` to `dev`, every older clone still says `main`. `--offline` reads that cached copy anyway, marked `(cached)`, when the network is not available.

### sync

Fetches with `--prune`, asks the remote for its default branch, and fast-forwards the local branch of that name. It never switches branches and never rewrites history:

- When the default branch is checked out and the tree is clean, it runs `git merge --ff-only`.
- When the default branch is checked out with uncommitted changes, it skips the repository.
- When another branch is checked out, it moves the local default branch ref only if the move is a fast-forward.
- When the default branch is checked out in another worktree, it skips the repository, because moving the ref would leave that worktree's files behind.
- When the local default branch has commits the remote does not, it skips the repository and says how many.

It also repoints a stale `refs/remotes/origin/HEAD` at the real default branch.

### doctor

| Check | Finds | Fix |
| --- | --- | --- |
| `remote-url` | `origin` still names a repository's old owner or name, which GitHub only redirects. Some `gh` commands fail on the old name | `git remote set-url` (applied by `--fix`) |
| `origin-head` | `refs/remotes/origin/HEAD` names a branch that is no longer the default | `git remote set-head` (applied by `--fix`) |
| `merged-branch` | the checkout sits on a branch already merged into the default branch | `git switch <default>` |
| `upstream-gone` | the checked-out branch's upstream was deleted on the remote, usually after a squash merge | `git switch <default>` |
| `husky-hooks` | the repository has `.husky/` hooks, but `core.hooksPath` does not point at them | `npm install` |
| `pre-commit-hooks` | the repository has `.pre-commit-config.yaml`, but no hook is installed | `pre-commit install` |
| `npm-scope` | `package.json` depends on a scope from `npmScopes` in the settings file, but `.npmrc` does not send it to that registry | add the `.npmrc` line |
| `remote-unreachable` | the remote's default branch could not be read | check the network and credentials |

`--fix` only applies fixes that change remote metadata. It never switches a branch, installs hooks, or edits files. `--no-github` skips the GitHub lookup behind `remote-url`.

### clean

Lists the local branches whose work is already on the remote's default branch, the linked worktrees those branches are checked out in, and leftover folders under `.worktrees/` that git no longer has registered. It removes nothing unless you pass `--apply`.

A branch counts as done when its tip is on the default branch, when its whole diff is already there (a squash merge), or when it sits exactly at the default branch and its upstream was deleted. A branch that only lost its upstream but holds unmerged commits is kept, and so is a branch at the default branch that still tracks a live upstream, since a branch created a moment ago looks the same.

It never deletes:

- the default branch, `main`, `dev`, `test`, or the checked-out branch;
- a branch with an open pull request;
- a worktree with uncommitted changes, or the branch checked out in it (a `node_modules` symlink, which worktrees often carry, does not count as a change);
- a leftover folder that git can still read and that has uncommitted changes or names a branch with an open pull request;
- anything at all in a repository whose open pull requests could not be listed. That list comes from `gh pr list` for the repository named in `origin`, and without it a merged branch and an unmerged one look the same.

`git branch -D` is used for done branches, because a squash-merged branch is never an ancestor of the default branch.

### exec

```bash
orchard exec -- git log -1 --oneline
orchard exec --repo api,web -- npm outdated
orchard exec --jobs 4 --json -- sh -c 'git status --short | wc -l'
```

Runs the command after `--` in each repository folder, without a shell, and prints each repository's output under a `==> name (status)` header. Pass a shell yourself (`sh -c '...'`, or `cmd /c` for a Windows batch file such as `npm.cmd`) when the command needs one. It runs one repository at a time, printing as each finishes, unless `--jobs` asks for more; then the output is printed in repository order once all are done. The exit code is 1 when the command failed in any repository.

### Exit codes

`0` when everything is fine, `1` when a repository failed (`status`, `sync`, `clean`), `doctor` found a warning, or the command exited non-zero in a repository (`exec`), and `2` for a usage or setup error.

## Configuration

orchard reads `orchard.json` from the workspace folder, or failing that `orchard/config.json` in the user config folder (`~/.config` on Linux, `%AppData%` on Windows). Every key is optional.

```json
{
  "skip": ["archive", "scratch"],
  "npmScopes": { "@example": "https://npm.pkg.github.com" },
  "jobs": 8
}
```

| Key | Meaning |
| --- | --- |
| `skip` | Folder names to leave out, on top of the built-in list |
| `npmScopes` | Scope to registry URL, for the `npm-scope` check |
| `jobs` | Repositories to work on at once (default: twice the CPU count, at least 4). `--jobs` overrides it |

## How to contribute

Branch from `dev`, run `just check`, and open a pull request against `dev` with a Conventional Commit title. [CONTRIBUTING.md](CONTRIBUTING.md) has the details, and [ARCHITECTURE.md](ARCHITECTURE.md) describes the code.

## License

[MIT](LICENSE)
