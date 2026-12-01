package ghurl

import "testing"

func TestParse(t *testing.T) {
	cases := map[string]string{
		"https://github.com/o/r.git":       "o/r",
		"https://github.com/o/r":           "o/r",
		"https://user@github.com/o/r.git":  "o/r",
		"git@github.com:o/r.git":           "o/r",
		"ssh://git@github.com/o/r.git":     "o/r",
		"https://github.com/o/r.with.dots": "o/r.with.dots",
		"https://gitlab.com/o/r.git":       "",
		"/home/someone/remote.git":         "",
	}
	for raw, want := range cases {
		u, ok := Parse(raw)
		got := ""
		if ok {
			got = u.Slug()
		}
		if got != want {
			t.Errorf("Parse(%q) = %q, want %q", raw, got, want)
		}
	}
	u, _ := Parse("git@github.com:o/old.git")
	if got := u.With("o/new"); got != "git@github.com:o/new.git" {
		t.Errorf("With = %q", got)
	}
}
