package main

import (
	"errors"
	"flag"
	"fmt"
	"os"
	"strings"
	"time"
)

func usage() {
	fmt.Fprintf(os.Stderr, `webmri %s — an MRI for websites and web apps

One command shows what a site publicly serves over HTTP: stack fingerprints,
design tokens, routes, forms and programmatic surface, with evidence for
every claim.

Usage:
  webmri [scan] <url> [flags]
  webmri [scan] -input urls.txt [-out dir] [-json dir] [flags]
  webmri diff <old.json> <new.json>
  webmri -version

Flags:
`, version)
	flag.CommandLine.PrintDefaults()
}

func main() { os.Exit(run(os.Args[1:])) }

func run(args []string) int {
	// diff reads two saved reports and needs none of the scan flags, which
	// are registered once per process below.
	if len(args) > 0 && args[0] == "diff" {
		return runDiff(args[1:], os.Stdout, os.Stderr)
	}
	var (
		pages       = flag.Int("pages", 25, "maximum same-host pages to scan (1-500)")
		conc        = flag.Int("concurrency", 8, "parallel fetches")
		timeout     = flag.Duration("timeout", 10*time.Second, "per-request timeout")
		outMD       = flag.String("out", "", "write the Markdown report here (default: stdout)")
		outJSON     = flag.String("json", "", "also write the full report as JSON to this path")
		noCrawl     = flag.Bool("no-crawl", false, "scan only the target page, no sitemap or link crawling")
		maxCSS      = flag.Int("css", 8, "maximum stylesheets to fetch for design tokens")
		userAgent   = flag.String("ua", "", "User-Agent header for every request (default: "+defaultUA+")")
		delay       = flag.Duration("delay", 0, "minimum pause between requests, e.g. 200ms (default: none)")
		maxTime     = flag.Duration("max-time", 0, "overall scan time budget, e.g. 30s; returns a partial report when reached (default: none)")
		input       = flag.String("input", "", "scan every URL in this file (one per line, # comments); -out and -json then name directories for per-target reports")
		showHelp    = flag.Bool("h", false, "show help")
		showVersion = flag.Bool("version", false, "print version and exit")
	)
	flag.Usage = usage
	// Accept flags before or after the URL: parse repeatedly, pulling one
	// positional argument out per round.
	if len(args) > 0 && args[0] == "scan" {
		args = args[1:]
	}
	var rest []string
	for len(args) > 0 {
		if err := flag.CommandLine.Parse(args); err != nil {
			return 1
		}
		args = flag.Args()
		if len(args) > 0 {
			rest = append(rest, args[0])
			args = args[1:]
		}
	}
	if *showHelp {
		usage()
		return 0
	}
	if *showVersion {
		fmt.Printf("webmri %s\n", version)
		return 0
	}
	if *input != "" && len(rest) != 0 {
		fmt.Fprintln(os.Stderr, "webmri: give either a URL or -input, not both")
		return 1
	}
	if *input == "" && len(rest) != 1 {
		usage()
		return 1
	}

	if *delay < 0 {
		fmt.Fprintln(os.Stderr, "webmri: -delay must not be negative")
		return 1
	}
	if *maxTime < 0 {
		fmt.Fprintln(os.Stderr, "webmri: -max-time must not be negative")
		return 1
	}

	opt := Options{
		MaxPages: *pages, Concurrency: *conc, Timeout: *timeout,
		NoCrawl: *noCrawl, MaxCSSFiles: *maxCSS, UserAgent: *userAgent, Delay: *delay,
		MaxTime: *maxTime,
	}
	if *input != "" {
		mdDir := *outMD
		if mdDir == "" {
			mdDir = "."
		}
		ok, failed, err := scanList(*input, mdDir, *outJSON, opt, os.Stderr)
		if err != nil {
			fmt.Fprintln(os.Stderr, "webmri:", err)
			return 1
		}
		fmt.Fprintf(os.Stderr, "webmri: %d of %d targets scanned, %d failed\n", ok, ok+failed, failed)
		if failed > 0 {
			return 1
		}
		return 0
	}

	rep, err := Scan(rest[0], opt)
	if err != nil {
		var ue *usageError
		if errors.As(err, &ue) {
			fmt.Fprintln(os.Stderr, "webmri:", err)
			usage()
			return 1
		}
		fmt.Fprintln(os.Stderr, "webmri: scan failed:", err)
		return 1
	}

	md := WriteMarkdown(rep)
	if *outMD == "" {
		fmt.Print(md)
	} else if err := os.WriteFile(*outMD, []byte(md), 0o644); err != nil {
		fmt.Fprintln(os.Stderr, "webmri: writing markdown:", err)
		return 1
	}
	if *outJSON != "" {
		data, err := WriteJSON(rep)
		if err != nil {
			fmt.Fprintln(os.Stderr, "webmri: encoding json:", err)
			return 1
		}
		if err := os.WriteFile(*outJSON, data, 0o644); err != nil {
			fmt.Fprintln(os.Stderr, "webmri: writing json:", err)
			return 1
		}
	}

	var sb strings.Builder
	fmt.Fprintf(&sb, "webmri: %d pages in %d ms", len(rep.Pages), rep.WallMS)
	if len(rep.Stack) > 0 {
		fmt.Fprintf(&sb, ", %d stack findings", len(rep.Stack))
	}
	if *outMD != "" {
		fmt.Fprintf(&sb, " — report: %s", *outMD)
	}
	if *outJSON != "" {
		fmt.Fprintf(&sb, " — json: %s", *outJSON)
	}
	fmt.Fprintln(os.Stderr, sb.String())
	return 0
}
