package status

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/alfpricot/orchard/internal/testrepo"
	"github.com/alfpricot/orchard/internal/workspace"
)

func TestStatusRow(t *testing.T) {
	testrepo.Isolate(t)
	remote := testrepo.Remote(t, "dev")
	clone := testrepo.Clone(t, remote, t.TempDir(), "app")
	testrepo.Git(t, clone, "switch", "--quiet", "-c", "feat/x")
	testrepo.Commit(t, clone, "local work")
	testrepo.PushFrom(t, remote, "dev", "remote one")
	testrepo.PushFrom(t, remote, "dev", "remote two")
	testrepo.Git(t, clone, "fetch", "--quiet")
	if err := os.WriteFile(filepath.Join(clone, "wip.txt"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}

	row := Check(context.Background(), workspace.Repo{Name: "app", Path: clone}, Options{})
	want := Row{Repo: "app", Branch: "feat/x", Default: "dev", DefaultSource: "remote", Dirty: true, Ahead: 1, Behind: 2}
	if row != want {
		t.Fatalf("row = %+v\nwant  %+v", row, want)
	}

	row = Check(context.Background(), workspace.Repo{Name: "app", Path: clone}, Options{Offline: true})
	if row.DefaultSource != "cached" || row.Default != "dev" {
		t.Fatalf("offline row = %+v, want the cached default dev", row)
	}
}

func TestDetachedHead(t *testing.T) {
	testrepo.Isolate(t)
	remote := testrepo.Remote(t, "main")
	clone := testrepo.Clone(t, remote, t.TempDir(), "app")
	testrepo.Git(t, clone, "switch", "--quiet", "--detach")

	row := Check(context.Background(), workspace.Repo{Name: "app", Path: clone}, Options{})
	if row.Branch != "" || row.Error != "" || row.Default != "main" {
		t.Fatalf("row = %+v, want a detached row with no error", row)
	}
}
