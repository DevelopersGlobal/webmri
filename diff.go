package main

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"sort"
)

// runDiff implements `webmri diff <old.json> <new.json>`: it compares two
// saved -json reports offline and prints what changed in both directions.
// Lines start with "+" (only in the new report), "-" (only in the old one)
// or "~" (present in both with a different value).
func runDiff(args []string, stdout, stderr io.Writer) int {
	if len(args) != 2 {
		fmt.Fprintln(stderr, "usage: webmri diff <old.json> <new.json>")
		return 1
	}
	oldRep, err := loadReport(args[0])
	if err != nil {
		fmt.Fprintln(stderr, "webmri:", err)
		return 1
	}
	newRep, err := loadReport(args[1])
	if err != nil {
		fmt.Fprintln(stderr, "webmri:", err)
		return 1
	}
	fmt.Fprintf(stdout, "webmri diff: %s (%s) -> %s (%s)\n",
		oldRep.Target, oldRep.ScannedAt, newRep.Target, newRep.ScannedAt)
	lines := DiffReports(oldRep, newRep)
	if len(lines) == 0 {
		fmt.Fprintln(stdout, "no changes")
		return 0
	}
	for _, l := range lines {
		fmt.Fprintln(stdout, l)
	}
	return 0
}

// loadReport reads a report written by -json.
func loadReport(path string) (*Report, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("reading report: %w", err)
	}
	var rep Report
	if err := json.Unmarshal(data, &rep); err != nil {
		return nil, fmt.Errorf("%s is not a webmri JSON report: %w", path, err)
	}
	if rep.Tool != "webmri" {
		return nil, fmt.Errorf("%s is not a webmri JSON report (tool %q)", path, rep.Tool)
	}
	return &rep, nil
}

// DiffReports lists the changes from oldRep to newRep: stack findings, routes,
// design tokens and page statuses, each section sorted.
func DiffReports(oldRep, newRep *Report) []string {
	var out []string

	stack := func(r *Report) map[string]string {
		m := map[string]string{}
		for _, f := range r.Stack {
			m[f.Name+" ("+f.Category+")"] = f.Confidence
		}
		return m
	}
	out = append(out, diffMaps("stack", stack(oldRep), stack(newRep), func(k, v string) string { return k + ", " + v })...)

	out = append(out, diffSets("route", oldRep.Routes, newRep.Routes)...)

	out = append(out, diffMaps("css var", oldRep.Design.CustomProperties, newRep.Design.CustomProperties, func(k, v string) string { return k + ": " + v })...)
	tokens := func(ts []TokenCount) []string {
		s := make([]string, 0, len(ts))
		for _, t := range ts {
			s = append(s, t.Token)
		}
		return s
	}
	out = append(out, diffSets("top color", tokens(oldRep.Design.TopColors), tokens(newRep.Design.TopColors))...)
	out = append(out, diffSets("top font", tokens(oldRep.Design.TopFonts), tokens(newRep.Design.TopFonts))...)
	meta := func(r *Report) map[string]string {
		m := map[string]string{}
		for _, t := range r.Design.Meta {
			m[t.Property] = t.Value
		}
		return m
	}
	out = append(out, diffMaps("meta", meta(oldRep), meta(newRep), func(k, v string) string { return k + ": " + v })...)

	pages := func(r *Report) map[string]string {
		m := map[string]string{}
		for _, p := range r.Pages {
			m[p.URL] = pageStatus(p)
		}
		return m
	}
	out = append(out, diffMaps("page", pages(oldRep), pages(newRep), func(k, v string) string { return k + " " + v })...)
	return out
}

// pageStatus is a page's HTTP status, or "error" when the fetch failed
// before a status arrived.
func pageStatus(p PageResult) string {
	if p.Status == 0 && p.Error != "" {
		return "error"
	}
	return fmt.Sprint(p.Status)
}

// diffSets reports values only in b as "+" and values only in a as "-".
func diffSets(label string, a, b []string) []string {
	am, bm := map[string]string{}, map[string]string{}
	for _, v := range a {
		am[v] = ""
	}
	for _, v := range b {
		bm[v] = ""
	}
	return diffMaps(label, am, bm, func(k, _ string) string { return k })
}

// diffMaps compares keyed values: "+" for a key only in b, "-" for a key only
// in a, "~" for a key whose value changed. show renders one key and value.
func diffMaps(label string, a, b map[string]string, show func(k, v string) string) []string {
	var added, removed, changed []string
	for k, v := range b {
		old, ok := a[k]
		switch {
		case !ok:
			added = append(added, "+ "+label+": "+show(k, v))
		case old != v:
			changed = append(changed, "~ "+label+": "+show(k, old)+" -> "+v)
		}
	}
	for k, v := range a {
		if _, ok := b[k]; !ok {
			removed = append(removed, "- "+label+": "+show(k, v))
		}
	}
	sort.Strings(added)
	sort.Strings(removed)
	sort.Strings(changed)
	return append(append(added, removed...), changed...)
}
