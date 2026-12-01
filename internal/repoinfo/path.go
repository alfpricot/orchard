package repoinfo

import (
	"path/filepath"
	"runtime"
	"strings"
)

// samePath compares two paths the way the platform's filesystem does: git
// prints forward slashes on Windows, and Windows paths ignore case.
func samePath(a, b string) bool {
	a = filepath.Clean(filepath.FromSlash(a))
	b = filepath.Clean(filepath.FromSlash(b))
	if ra, err := filepath.EvalSymlinks(a); err == nil {
		a = ra
	}
	if rb, err := filepath.EvalSymlinks(b); err == nil {
		b = rb
	}
	if runtime.GOOS == "windows" {
		return strings.EqualFold(a, b)
	}
	return a == b
}
