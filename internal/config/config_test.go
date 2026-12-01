package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLoad(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("APPDATA", t.TempDir())
	root := t.TempDir()

	c, err := Load(root)
	if err != nil || c.Source != "" {
		t.Fatalf("missing file: %+v, %v; want empty settings", c, err)
	}

	body := `{"skip": ["archive"], "npmScopes": {"@acme": "https://npm.pkg.github.com"}, "jobs": 3}`
	if err := os.WriteFile(filepath.Join(root, FileName), []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	c, err = Load(root)
	if err != nil {
		t.Fatal(err)
	}
	if c.Jobs != 3 || len(c.Skip) != 1 || c.NpmScopes["@acme"] == "" || c.Source == "" {
		t.Fatalf("loaded %+v", c)
	}

	if err := os.WriteFile(filepath.Join(root, FileName), []byte(`{"jobs": -1}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(root); err == nil {
		t.Fatal("negative jobs loaded without an error")
	}
}
