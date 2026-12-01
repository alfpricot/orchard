// Package gitx runs git commands in a repository directory.
package gitx

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
)

// leakedEnv lists the variables that point git at one specific repository.
// A hook or a parent git process can export them, and an inherited GIT_DIR
// would make every command below act on that repository instead of dir.
var leakedEnv = []string{
	"GIT_DIR=",
	"GIT_WORK_TREE=",
	"GIT_INDEX_FILE=",
	"GIT_OBJECT_DIRECTORY=",
	"GIT_COMMON_DIR=",
	"GIT_PREFIX=",
}

// Error is a failed git command, with its stderr kept for the report.
type Error struct {
	Args   []string
	Stderr string
	Err    error
}

func (e *Error) Error() string {
	msg := strings.TrimSpace(e.Stderr)
	if msg == "" {
		msg = e.Err.Error()
	}
	return fmt.Sprintf("git %s: %s", strings.Join(e.Args, " "), msg)
}

func (e *Error) Unwrap() error { return e.Err }

// ExitCode returns the git process's exit code, or -1 when it did not run.
func ExitCode(err error) int {
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		return exitErr.ExitCode()
	}
	return -1
}

// CleanEnv returns the current process's environment minus the variables
// that pin git to one repository.
func CleanEnv() []string {
	env := make([]string, 0, len(os.Environ()))
	for _, kv := range os.Environ() {
		if !hasAnyPrefix(kv, leakedEnv) {
			env = append(env, kv)
		}
	}
	return env
}

// Env returns the environment orchard's own git commands run with: CleanEnv,
// with prompts off so a missing credential fails instead of waiting for
// input, and the C locale so output parsing is stable.
func Env() []string {
	return append(CleanEnv(), "GIT_TERMINAL_PROMPT=0", "LC_ALL=C")
}

func hasAnyPrefix(s string, prefixes []string) bool {
	for _, p := range prefixes {
		if strings.HasPrefix(s, p) {
			return true
		}
	}
	return false
}

// Run runs git with args in dir and returns its trimmed stdout.
func Run(ctx context.Context, dir string, args ...string) (string, error) {
	return RunEnv(ctx, dir, nil, args...)
}

// RunEnv is Run with extra environment variables (KEY=value) on top of Env.
func RunEnv(ctx context.Context, dir string, extra []string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, "git", args...)
	cmd.Dir = dir
	cmd.Env = append(Env(), extra...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return strings.TrimSpace(stdout.String()), &Error{Args: args, Stderr: stderr.String(), Err: err}
	}
	return strings.TrimSpace(stdout.String()), nil
}

// Succeeds runs git and reports whether it exited 0. Any other exit code is
// false; only a failure to start git at all is returned as an error.
func Succeeds(ctx context.Context, dir string, args ...string) (bool, error) {
	_, err := Run(ctx, dir, args...)
	if err == nil {
		return true, nil
	}
	if ExitCode(err) > 0 {
		return false, nil
	}
	return false, err
}
