// Package ghurl parses GitHub remote URLs.
package ghurl

import (
	"regexp"
	"strings"
)

// URL is a parsed GitHub remote URL that keeps its form, so a rewrite uses
// the same transport (HTTPS, SSH, or scp-style).
type URL struct {
	Prefix string // everything before owner/name
	Owner  string
	Name   string
	Suffix string // ".git" or ""
}

var pattern = regexp.MustCompile(`^((?:https?://(?:[^@/]+@)?github\.com/)|(?:ssh://git@github\.com/)|(?:git@github\.com:))([^/]+)/([^/]+?)(\.git)?/?$`)

// Parse reads a GitHub remote URL. ok is false for anything else.
func Parse(raw string) (URL, bool) {
	m := pattern.FindStringSubmatch(strings.TrimSpace(raw))
	if m == nil {
		return URL{}, false
	}
	return URL{Prefix: m[1], Owner: m[2], Name: m[3], Suffix: m[4]}, true
}

// Slug returns "owner/name".
func (u URL) Slug() string { return u.Owner + "/" + u.Name }

// With returns the same URL pointing at fullName ("owner/name").
func (u URL) With(fullName string) string { return u.Prefix + fullName + u.Suffix }
