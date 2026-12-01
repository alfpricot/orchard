package execer

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/alfpricot/orchard/internal/workspace"
)

func TestRun(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("uses sh")
	}
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "marker.txt"), []byte("here\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GIT_DIR", "/somewhere/else")
	repo := workspace.Repo{Name: "r", Path: dir}

	res := Run(context.Background(), repo, []string{"sh", "-c", `cat marker.txt; echo "dir=${GIT_DIR:-unset}"; exit 3`})
	if res.ExitCode != 3 || !strings.Contains(res.Output, "here") || !strings.Contains(res.Output, "dir=unset") {
		t.Fatalf("result = %+v, want exit 3 in the repo folder with GIT_DIR removed", res)
	}

	res = Run(context.Background(), repo, []string{"orchard-no-such-command"})
	if res.ExitCode != -1 || res.Error == "" {
		t.Fatalf("result = %+v, want a start failure", res)
	}
}
