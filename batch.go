package main

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// readTargets reads one URL per line from r. Blank lines and lines starting
// with '#' are skipped; surrounding whitespace is trimmed.
func readTargets(r io.Reader) ([]string, error) {
	var out []string
	sc := bufio.NewScanner(r)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		out = append(out, line)
	}
	return out, sc.Err()
}

// maxNameLen caps the length of a derived report file name (without extension).
const maxNameLen = 80

// reportName derives a safe file name (without extension) from a target URL:
// scheme dropped, lowercased, every character outside [a-z0-9.-] replaced by
// '-', runs of '-' collapsed, leading/trailing '-' and '.' trimmed and the
// result capped at maxNameLen. The result never contains a path separator and
// is never empty, "." or "..".
func reportName(target string) string {
	s := strings.ToLower(strings.TrimSpace(target))
	if i := strings.Index(s, "://"); i >= 0 {
		s = s[i+3:]
	}
	var b strings.Builder
	dash := false
	for _, r := range s {
		ok := (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '.' || r == '-'
		if !ok || r == '-' {
			if !dash {
				b.WriteByte('-')
				dash = true
			}
			continue
		}
		b.WriteRune(r)
		dash = false
	}
	name := strings.Trim(b.String(), "-.")
	if len(name) > maxNameLen {
		name = strings.Trim(name[:maxNameLen], "-.")
	}
	if name == "" {
		name = "target"
	}
	return name
}

// uniqueNames maps each target to a distinct report name, appending -2, -3, …
// when two targets derive the same name.
func uniqueNames(targets []string) []string {
	used := map[string]bool{}
	names := make([]string, len(targets))
	for i, t := range targets {
		base := reportName(t)
		name := base
		for n := 2; used[name]; n++ {
			name = fmt.Sprintf("%s-%d", base, n)
		}
		used[name] = true
		names[i] = name
	}
	return names
}

// unreachable reports why no page of rep could be fetched, or "" when at
// least one page was fetched without error.
func unreachable(rep *Report) string {
	if len(rep.Pages) == 0 {
		return "no pages fetched"
	}
	for _, p := range rep.Pages {
		if p.Error == "" {
			return ""
		}
	}
	return rep.Pages[0].Error
}

// scanList scans every target listed in the file at path and writes one
// Markdown report per target into mdDir (and, when jsonDir is not empty, one
// JSON report per target into jsonDir). A target that fails (an invalid URL,
// no page could be fetched, or its report cannot be written) is logged to
// logw and skipped; the batch continues. Options such as MaxTime apply to
// each target on its own (a target that hits -max-time still writes a
// partial report). It returns how many targets were scanned and how many
// failed; err is set only when the list itself cannot be read or an output
// directory cannot be created.
func scanList(path, mdDir, jsonDir string, opt Options, logw io.Writer) (ok, failed int, err error) {
	f, err := os.Open(path)
	if err != nil {
		return 0, 0, err
	}
	targets, err := readTargets(f)
	_ = f.Close()
	if err != nil {
		return 0, 0, err
	}
	if len(targets) == 0 {
		return 0, 0, errors.New("no URLs in " + path)
	}
	for _, dir := range []string{mdDir, jsonDir} {
		if dir == "" {
			continue
		}
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return 0, 0, err
		}
	}

	names := uniqueNames(targets)
	for i, target := range targets {
		rep, err := Scan(target, opt)
		if err != nil {
			fmt.Fprintf(logw, "webmri: %s: scan failed: %v\n", target, err)
			failed++
			continue
		}
		if reason := unreachable(rep); reason != "" {
			fmt.Fprintf(logw, "webmri: %s: scan failed: %s\n", target, reason)
			failed++
			continue
		}
		mdPath := filepath.Join(mdDir, names[i]+".md")
		if err := os.WriteFile(mdPath, []byte(WriteMarkdown(rep)), 0o644); err != nil {
			fmt.Fprintf(logw, "webmri: %s: writing markdown: %v\n", target, err)
			failed++
			continue
		}
		msg := fmt.Sprintf("webmri: %s: %d pages in %d ms — report: %s", target, len(rep.Pages), rep.WallMS, mdPath)
		if jsonDir != "" {
			jsonPath := filepath.Join(jsonDir, names[i]+".json")
			data, err := WriteJSON(rep)
			if err == nil {
				err = os.WriteFile(jsonPath, data, 0o644)
			}
			if err != nil {
				fmt.Fprintf(logw, "webmri: %s: writing json: %v\n", target, err)
				failed++
				continue
			}
			msg += " — json: " + jsonPath
		}
		fmt.Fprintln(logw, msg)
		ok++
	}
	return ok, failed, nil
}
