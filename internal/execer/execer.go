// Package execer runs one command in a repository and captures what it did.
package execer

import (
	"bytes"
	"context"
	"errors"
	"os/exec"

	"github.com/alfpricot/orchard/internal/gitx"
	"github.com/alfpricot/orchard/internal/workspace"
)

// Result is one repository's run.
type Result struct {
	Repo string `json:"repo"`
	// ExitCode is the command's exit code, or -1 when it could not start.
	ExitCode int    `json:"exitCode"`
	Output   string `json:"output"`
	Error    string `json:"error,omitempty"`
}

// Run runs argv with the repository as its working directory, without a
// shell, and returns its combined stdout and stderr. Pass a shell yourself
// (`sh -c '...'`, or `cmd /c` for a Windows batch file) when the command
// needs one. The repository-pinning git variables are removed from the
// environment, so a git command in argv acts on this repository.
func Run(ctx context.Context, r workspace.Repo, argv []string) Result {
	res := Result{Repo: r.Name}
	cmd := exec.CommandContext(ctx, argv[0], argv[1:]...)
	cmd.Dir = r.Path
	cmd.Env = gitx.CleanEnv()
	var out bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &out
	err := cmd.Run()
	res.Output = out.String()
	if err == nil {
		return res
	}
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		res.ExitCode = exitErr.ExitCode()
		return res
	}
	res.ExitCode = -1
	res.Error = err.Error()
	return res
}
