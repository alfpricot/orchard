// Package config loads orchard's optional settings file.
package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
)

// FileName is the settings file orchard looks for in the workspace root.
const FileName = "orchard.json"

// Config holds the settings a workspace or user can change.
type Config struct {
	// Skip lists extra directory names to leave out of discovery, on top of
	// the built-in skip list.
	Skip []string `json:"skip"`
	// NpmScopes maps an npm scope ("@example") to the registry URL every
	// repository that depends on it must name in its .npmrc. doctor checks it.
	NpmScopes map[string]string `json:"npmScopes"`
	// Jobs is how many repositories to work on at once. Zero means the default.
	Jobs int `json:"jobs"`

	// Source is the file the settings came from, empty when none was found.
	Source string `json:"-"`
}

// Load reads orchard.json from the workspace root, or failing that from the
// user config directory (orchard/config.json there). A missing file is not
// an error: it returns empty settings.
func Load(root string) (Config, error) {
	candidates := []string{filepath.Join(root, FileName)}
	if dir, err := os.UserConfigDir(); err == nil {
		candidates = append(candidates, filepath.Join(dir, "orchard", "config.json"))
	}
	for _, path := range candidates {
		data, err := os.ReadFile(path)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return Config{}, err
		}
		var c Config
		if err := json.Unmarshal(data, &c); err != nil {
			return Config{}, fmt.Errorf("%s: %w", path, err)
		}
		if c.Jobs < 0 {
			return Config{}, fmt.Errorf("%s: jobs must not be negative", path)
		}
		c.Source = path
		return c, nil
	}
	return Config{}, nil
}
