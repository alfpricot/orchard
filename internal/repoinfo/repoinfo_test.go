package repoinfo

import (
	"errors"
	"testing"
)

func TestParseSymref(t *testing.T) {
	got, err := parseSymref("ref: refs/heads/dev\tHEAD\n0123456789abcdef\tHEAD\n")
	if err != nil || got != "dev" {
		t.Fatalf("parseSymref = %q, %v; want dev", got, err)
	}
	got, err = parseSymref("ref: refs/heads/feat/nested\tHEAD\n")
	if err != nil || got != "feat/nested" {
		t.Fatalf("parseSymref = %q, %v; want feat/nested", got, err)
	}
	if _, err := parseSymref("0123456789abcdef\tHEAD\n"); !errors.Is(err, ErrNoDefault) {
		t.Fatalf("err = %v, want ErrNoDefault", err)
	}
}
