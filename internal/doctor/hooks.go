package doctor

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/alfpricot/orchard/internal/gitx"
	"github.com/alfpricot/orchard/internal/workspace"
)

// checkHooks reports a repository that ships hooks the checkout does not run.
func checkHooks(ctx context.Context, r workspace.Repo) []Finding {
	var out []Finding
	if isDir(filepath.Join(r.Path, ".husky")) {
		hooksPath, _ := gitx.Run(ctx, r.Path, "config", "--get", "core.hooksPath")
		if !strings.HasPrefix(filepath.ToSlash(hooksPath), ".husky") {
			out = append(out, Finding{
				Check:    CheckHusky,
				Severity: Warn,
				Message:  "the repository has .husky hooks, but core.hooksPath does not point at them",
				Fix:      "npm install",
			})
		}
	}
	if isFile(filepath.Join(r.Path, ".pre-commit-config.yaml")) {
		hookDir, err := gitx.Run(ctx, r.Path, "rev-parse", "--git-path", "hooks")
		if err == nil {
			if !filepath.IsAbs(hookDir) {
				hookDir = filepath.Join(r.Path, hookDir)
			}
			if !isFile(filepath.Join(hookDir, "pre-commit")) {
				out = append(out, Finding{
					Check:    CheckPreCommit,
					Severity: Warn,
					Message:  "the repository has .pre-commit-config.yaml, but no pre-commit hook is installed",
					Fix:      "pre-commit install",
				})
			}
		}
	}
	return out
}

// checkNpmScopes reports a package.json that depends on a configured scope
// while .npmrc does not send that scope to its registry, which makes
// npm install fail with a 404 from the public registry.
func checkNpmScopes(r workspace.Repo, scopes map[string]string) []Finding {
	if len(scopes) == 0 {
		return nil
	}
	used := scopesUsed(filepath.Join(r.Path, "package.json"), scopes)
	if len(used) == 0 {
		return nil
	}
	registries := npmrcRegistries(filepath.Join(r.Path, ".npmrc"))
	var out []Finding
	for _, scope := range used {
		want := scopes[scope]
		got, ok := registries[scope]
		switch {
		case !ok:
			out = append(out, Finding{
				Check:    CheckNpmScope,
				Severity: Warn,
				Message:  fmt.Sprintf("package.json depends on %s packages, but .npmrc has no %s:registry line", scope, scope),
				Fix:      fmt.Sprintf("add %s:registry=%s to .npmrc", scope, want),
			})
		case strings.TrimRight(got, "/") != strings.TrimRight(want, "/"):
			out = append(out, Finding{
				Check:    CheckNpmScope,
				Severity: Warn,
				Message:  fmt.Sprintf(".npmrc sends %s to %s, expected %s", scope, got, want),
				Fix:      fmt.Sprintf("set %s:registry=%s in .npmrc", scope, want),
			})
		}
	}
	return out
}

func scopesUsed(path string, scopes map[string]string) []string {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	var manifest map[string]json.RawMessage
	if json.Unmarshal(data, &manifest) != nil {
		return nil
	}
	found := map[string]bool{}
	for _, field := range []string{"dependencies", "devDependencies", "optionalDependencies", "peerDependencies"} {
		var deps map[string]string
		if json.Unmarshal(manifest[field], &deps) != nil {
			continue
		}
		for name := range deps {
			scope, _, ok := strings.Cut(name, "/")
			if ok {
				if _, wanted := scopes[scope]; wanted {
					found[scope] = true
				}
			}
		}
	}
	out := make([]string, 0, len(found))
	for s := range found {
		out = append(out, s)
	}
	sort.Strings(out)
	return out
}

func npmrcRegistries(path string) map[string]string {
	out := map[string]string{}
	data, err := os.ReadFile(path)
	if err != nil {
		return out
	}
	for line := range strings.SplitSeq(string(data), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, ";") {
			continue
		}
		key, value, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		scope, ok := strings.CutSuffix(strings.TrimSpace(key), ":registry")
		if ok && strings.HasPrefix(scope, "@") {
			out[scope] = strings.TrimSpace(value)
		}
	}
	return out
}

func isDir(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.IsDir()
}

func isFile(path string) bool {
	info, err := os.Stat(path)
	return err == nil && !info.IsDir()
}
