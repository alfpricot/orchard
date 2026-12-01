// Package report prints command results as a table or as JSON.
package report

import (
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"text/tabwriter"

	"github.com/alfpricot/orchard/internal/doctor"
	"github.com/alfpricot/orchard/internal/status"
	"github.com/alfpricot/orchard/internal/syncer"
)

// errWriter keeps the first write error, so a long run of prints needs one
// check at the end instead of one per line.
type errWriter struct {
	w   io.Writer
	err error
}

func (e *errWriter) printf(format string, args ...any) {
	if e.err == nil {
		_, e.err = fmt.Fprintf(e.w, format, args...)
	}
}

// JSON writes v as indented JSON.
func JSON(w io.Writer, v any) error {
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	return enc.Encode(v)
}

// Status prints one line per repository.
func Status(w io.Writer, rows []status.Row) error {
	tw := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
	ew := &errWriter{w: tw}
	ew.printf("REPO\tBRANCH\tDEFAULT\tDIRTY\tAHEAD\tBEHIND\tNOTE\n")
	for _, r := range rows {
		branch := r.Branch
		if branch == "" {
			branch = "(detached)"
		}
		def := r.Default
		if r.DefaultSource == "cached" && def != "" {
			def += " (cached)"
		}
		note := r.Error
		if note == "" && r.Branch != "" && r.Default != "" && r.Branch != r.Default {
			note = "not on " + r.Default
		}
		ew.printf("%s\t%s\t%s\t%s\t%s\t%s\t%s\n",
			r.Repo, branch, dash(def), yes(r.Dirty), count(r.Ahead, r.Error), count(r.Behind, r.Error), note)
	}
	if ew.err != nil {
		return ew.err
	}
	return tw.Flush()
}

// Sync prints one line per repository plus a summary.
func Sync(w io.Writer, results []syncer.Result, dryRun bool) error {
	tw := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
	ew := &errWriter{w: tw}
	ew.printf("REPO\tDEFAULT\tOUTCOME\tDETAIL\n")
	counts := map[string]int{}
	for _, r := range results {
		counts[r.Outcome]++
		detail := r.Detail
		if r.Outcome == syncer.Updated {
			detail = short(r.From) + ".." + short(r.To)
		}
		if r.HeadFixed != "" {
			detail = join(detail, "origin/HEAD "+r.HeadFixed+" -> "+r.Default)
		}
		ew.printf("%s\t%s\t%s\t%s\n", r.Repo, dash(r.Default), r.Outcome, detail)
	}
	if ew.err != nil {
		return ew.err
	}
	if err := tw.Flush(); err != nil {
		return err
	}
	prefix := ""
	if dryRun {
		prefix = "dry run, nothing moved: "
	}
	_, err := fmt.Fprintf(w, "\n%s%d updated, %d up to date, %d skipped, %d failed\n", prefix,
		counts[syncer.Updated], counts[syncer.UpToDate], counts[syncer.Skipped], counts[syncer.Failed])
	return err
}

// Doctor prints every finding, grouped by repository, plus a summary.
func Doctor(w io.Writer, reports []doctor.Report) error {
	warn, info, fixed := 0, 0, 0
	ew := &errWriter{w: w}
	for _, rep := range reports {
		if len(rep.Findings) == 0 && len(rep.Fixed) == 0 {
			continue
		}
		ew.printf("%s\n", rep.Repo)
		for _, f := range rep.Fixed {
			fixed++
			ew.printf("  fixed  %s: %s\n", f.Check, f.Message)
		}
		for _, f := range rep.Findings {
			if f.Severity == doctor.Warn {
				warn++
			} else {
				info++
			}
			ew.printf("  %-5s  %s: %s\n", f.Severity, f.Check, f.Message)
			if f.Fix != "" {
				ew.printf("         fix: %s\n", f.Fix)
			}
		}
	}
	ew.printf("\n%d repositories checked: %d warnings, %d notes, %d fixed\n", len(reports), warn, info, fixed)
	return ew.err
}

func dash(s string) string {
	if s == "" {
		return "-"
	}
	return s
}

func yes(b bool) string {
	if b {
		return "yes"
	}
	return ""
}

func count(n int, errText string) string {
	if errText != "" {
		return "-"
	}
	return fmt.Sprint(n)
}

func short(sha string) string {
	if len(sha) > 7 {
		return sha[:7]
	}
	return sha
}

func join(a, b string) string {
	return strings.TrimPrefix(a+"; "+b, "; ")
}
