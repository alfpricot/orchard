// Command orchard works across every git repository in a workspace folder.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"runtime/debug"
	"slices"
	"strings"

	"github.com/alfpricot/orchard/internal/cleaner"
	"github.com/alfpricot/orchard/internal/config"
	"github.com/alfpricot/orchard/internal/doctor"
	"github.com/alfpricot/orchard/internal/execer"
	"github.com/alfpricot/orchard/internal/gitx"
	"github.com/alfpricot/orchard/internal/pool"
	"github.com/alfpricot/orchard/internal/report"
	"github.com/alfpricot/orchard/internal/status"
	"github.com/alfpricot/orchard/internal/syncer"
	"github.com/alfpricot/orchard/internal/workspace"
)

// version is set at build time with -ldflags "-X main.version=...".
var version = ""

// Exit codes.
const (
	exitOK       = 0
	exitProblems = 1
	exitUsage    = 2
)

const usage = `orchard works across every git repository in a workspace folder.

Usage:
  orchard <command> [flags]

Commands:
  status    branch, dirty state, and distance from the remote's default branch
  sync      fetch, then fast-forward each local default branch (never switches branches)
  doctor    find stale remote URLs, a stale origin/HEAD, merged or orphaned
            checkouts, uninstalled hooks, and missing npm registry scopes
  clean     list local branches and worktrees whose work is already on the
            default branch; --apply removes them
  exec      run a command in each repository: orchard exec [flags] -- CMD ARGS...
  version   print the version

Flags shared by status, sync, doctor, clean, and exec:
  --root DIR    workspace folder (default: the current folder, or its parent
                when the current folder is itself a repository)
  --repo NAME   only this repository; repeat or comma-separate for more
  --jobs N      repositories to work on at once
  --json        print JSON instead of a table

exec runs one repository at a time unless --jobs is given, so output appears
as each repository finishes.

Exit codes: 0 when everything is fine, 1 when a repository failed (status,
sync, clean), doctor found a warning, or a command exited non-zero (exec),
2 for a usage or setup error.
`

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	code := run(ctx, os.Args[1:], os.Stdout, os.Stderr)
	stop()
	os.Exit(code)
}

type common struct {
	root  string
	repos stringList
	jobs  int
	json  bool
}

type stringList []string

func (s *stringList) String() string { return strings.Join(*s, ",") }

func (s *stringList) Set(v string) error {
	for part := range strings.SplitSeq(v, ",") {
		if part = strings.TrimSpace(part); part != "" {
			*s = append(*s, part)
		}
	}
	return nil
}

func run(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		say(stderr, "%s", usage)
		return exitUsage
	}
	cmd, rest := args[0], args[1:]
	switch cmd {
	case "help", "-h", "--help":
		say(stdout, "%s", usage)
		return exitOK
	case "version", "--version":
		sayln(stdout, "orchard", resolveVersion())
		return exitOK
	case "status", "sync", "doctor", "clean", "exec":
	default:
		say(stderr, "orchard: unknown command %q\n\n%s", cmd, usage)
		return exitUsage
	}

	fs := flag.NewFlagSet("orchard "+cmd, flag.ContinueOnError)
	fs.SetOutput(stderr)
	var c common
	fs.StringVar(&c.root, "root", "", "workspace folder")
	fs.Var(&c.repos, "repo", "only these repositories")
	fs.IntVar(&c.jobs, "jobs", 0, "repositories to work on at once")
	fs.BoolVar(&c.json, "json", false, "print JSON")
	offline := fs.Bool("offline", false, "status: read the default branch from origin/HEAD instead of asking the remote")
	dryRun := fs.Bool("dry-run", false, "sync: decide and report, but move nothing")
	fix := fs.Bool("fix", false, "doctor: apply the metadata fixes (remote URL, origin/HEAD)")
	noGitHub := fs.Bool("no-github", false, "doctor: skip the GitHub lookup behind the remote-url check")
	apply := fs.Bool("apply", false, "clean: remove what the plan lists (without it, clean only reports)")
	if err := fs.Parse(rest); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return exitOK
		}
		return exitUsage
	}
	argv := fs.Args()
	if cmd == "exec" && len(argv) == 0 {
		say(stderr, "orchard exec: name a command after --, for example: orchard exec -- git status --short\n")
		return exitUsage
	}
	if cmd != "exec" && len(argv) > 0 {
		say(stderr, "orchard %s: unexpected argument %q\n", cmd, argv[0])
		return exitUsage
	}
	if flagSetFor(fs, "offline") && cmd != "status" || flagSetFor(fs, "dry-run") && cmd != "sync" ||
		(flagSetFor(fs, "fix") || flagSetFor(fs, "no-github")) && cmd != "doctor" ||
		flagSetFor(fs, "apply") && cmd != "clean" {
		say(stderr, "orchard %s: a flag given does not apply to this command\n", cmd)
		return exitUsage
	}

	root, err := resolveRoot(ctx, c.root)
	if err != nil {
		sayln(stderr, "orchard:", err)
		return exitUsage
	}
	cfg, err := config.Load(root)
	if err != nil {
		sayln(stderr, "orchard:", err)
		return exitUsage
	}
	repos, err := workspace.Discover(root, slices.Concat(workspace.DefaultSkip, cfg.Skip))
	if err != nil {
		sayln(stderr, "orchard:", err)
		return exitUsage
	}
	if missing := unknownRepos(repos, c.repos); len(missing) > 0 {
		say(stderr, "orchard: no repository named %s under %s\n", strings.Join(missing, ", "), root)
		return exitUsage
	}
	repos = workspace.Filter(repos, c.repos)
	if len(repos) == 0 {
		say(stderr, "orchard: no git repositories found under %s\n", root)
		return exitUsage
	}
	jobs := c.jobs
	if jobs == 0 && cmd != "exec" {
		jobs = cfg.Jobs
	}

	switch cmd {
	case "status":
		rows := pool.Map(repos, jobs, func(r workspace.Repo) status.Row {
			return status.Check(ctx, r, status.Options{Offline: *offline})
		})
		failed := false
		for _, r := range rows {
			failed = failed || r.Error != ""
		}
		return finish(stderr, c.json, stdout, rows, func() error { return report.Status(stdout, rows) }, failed)
	case "sync":
		results := pool.Map(repos, jobs, func(r workspace.Repo) syncer.Result {
			return syncer.Sync(ctx, r, syncer.Options{DryRun: *dryRun})
		})
		failed := false
		for _, r := range results {
			failed = failed || r.Outcome == syncer.Failed
		}
		return finish(stderr, c.json, stdout, results, func() error { return report.Sync(stdout, results, *dryRun) }, failed)
	case "clean":
		results := pool.Map(repos, jobs, func(r workspace.Repo) cleaner.Result {
			return cleaner.Clean(ctx, r, cleaner.Options{Apply: *apply, OpenPRs: cleaner.GHOpenPRs})
		})
		failed := false
		for _, r := range results {
			failed = failed || r.Error != ""
			for _, a := range r.Actions {
				failed = failed || a.Error != ""
			}
		}
		return finish(stderr, c.json, stdout, results, func() error { return report.Clean(stdout, results, *apply) }, failed)
	case "exec":
		return runExec(ctx, repos, argv, c, stdout, stderr)
	default: // doctor
		opts := doctor.Options{NpmScopes: cfg.NpmScopes, Fix: *fix}
		if !*noGitHub {
			opts.Lookup = doctor.GHLookup
		}
		reports := pool.Map(repos, jobs, func(r workspace.Repo) doctor.Report {
			return doctor.Run(ctx, r, opts)
		})
		warned := false
		for _, rep := range reports {
			for _, f := range rep.Findings {
				warned = warned || f.Severity == doctor.Warn
			}
		}
		return finish(stderr, c.json, stdout, reports, func() error { return report.Doctor(stdout, reports) }, warned)
	}
}

// runExec runs argv in every repository. With one job it prints each
// repository's output as soon as that repository finishes; with more it
// prints them in repository order once all are done.
func runExec(ctx context.Context, repos []workspace.Repo, argv []string, c common, stdout, stderr io.Writer) int {
	jobs := max(c.jobs, 1)
	var results []execer.Result
	if jobs == 1 && !c.json {
		for _, r := range repos {
			res := execer.Run(ctx, r, argv)
			if err := report.ExecOne(stdout, res); err != nil {
				sayln(stderr, "orchard:", err)
				return exitUsage
			}
			results = append(results, res)
		}
	} else {
		results = pool.Map(repos, jobs, func(r workspace.Repo) execer.Result {
			return execer.Run(ctx, r, argv)
		})
		if !c.json {
			for _, res := range results {
				if err := report.ExecOne(stdout, res); err != nil {
					sayln(stderr, "orchard:", err)
					return exitUsage
				}
			}
		}
	}
	failed := false
	for _, r := range results {
		failed = failed || r.ExitCode != 0
	}
	if c.json {
		return finish(stderr, true, stdout, results, nil, failed)
	}
	return finish(stderr, false, stdout, results, func() error { return report.ExecSummary(stdout, results) }, failed)
}

func finish(stderr io.Writer, asJSON bool, stdout io.Writer, v any, table func() error, problems bool) int {
	var err error
	if asJSON {
		err = report.JSON(stdout, v)
	} else {
		err = table()
	}
	if err != nil {
		sayln(stderr, "orchard:", err)
		return exitUsage
	}
	if problems {
		return exitProblems
	}
	return exitOK
}

// say writes a message to the terminal. A failed write to stdout or stderr
// has nowhere left to be reported, so the error is dropped on purpose.
func say(w io.Writer, format string, args ...any) {
	_, _ = fmt.Fprintf(w, format, args...)
}

func sayln(w io.Writer, args ...any) {
	_, _ = fmt.Fprintln(w, args...)
}

func flagSetFor(fs *flag.FlagSet, name string) bool {
	set := false
	fs.Visit(func(f *flag.Flag) { set = set || f.Name == name })
	return set
}

// resolveRoot picks the workspace folder. Without --root it is the current
// folder, unless the current folder is inside a repository checkout. Then
// the workspace is that repository's siblings: the root is the parent of
// the main checkout, found through the common git directory so that a
// linked worktree (often parked inside the repository) resolves the same.
func resolveRoot(ctx context.Context, flagRoot string) (string, error) {
	if flagRoot != "" {
		return filepath.Abs(flagRoot)
	}
	cwd, err := os.Getwd()
	if err != nil {
		return "", err
	}
	common, err := gitx.Run(ctx, cwd, "rev-parse", "--path-format=absolute", "--git-common-dir")
	if err != nil || common == "" {
		return cwd, nil
	}
	if filepath.Base(common) != ".git" {
		// A bare repository or a separate git dir: no checkout to anchor on.
		return cwd, nil
	}
	return filepath.Dir(filepath.Dir(filepath.Clean(common))), nil
}

func unknownRepos(repos []workspace.Repo, names []string) []string {
	known := make(map[string]bool, len(repos))
	for _, r := range repos {
		known[r.Name] = true
	}
	var missing []string
	for _, n := range names {
		if !known[n] {
			missing = append(missing, n)
		}
	}
	return missing
}

func resolveVersion() string {
	if version != "" {
		return version
	}
	if info, ok := debug.ReadBuildInfo(); ok && info.Main.Version != "" {
		return info.Main.Version
	}
	return "dev"
}
