package main

import (
	"bytes"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestReadTargetsSkipsBlanksAndComments(t *testing.T) {
	in := "https://a.example\n\n  # comment\n  https://b.example/x  \r\n#https://c.example\n"
	got, err := readTargets(strings.NewReader(in))
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"https://a.example", "https://b.example/x"}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("got %q want %q", got, want)
	}
}

func TestReportNameIsSafe(t *testing.T) {
	cases := map[string]string{
		"https://Example.com":                  "example.com",
		"http://127.0.0.1:8080/docs/a?b=c#d":   "127.0.0.1-8080-docs-a-b-c-d",
		"https://example.com/../../etc/passwd": "example.com-..-..-etc-passwd",
		"https://ex.com/ünï/":                  "ex.com-n",
		"https:///":                            "target",
		"..":                                   "target",
		"https://x.example/" + strings.Repeat("a", 200): "x.example-" + strings.Repeat("a", maxNameLen-len("x.example-")),
	}
	for in, want := range cases {
		got := reportName(in)
		if got != want {
			t.Errorf("reportName(%q) = %q, want %q", in, got, want)
		}
		if strings.ContainsAny(got, `/\`) || got == "." || got == ".." || len(got) > maxNameLen {
			t.Errorf("reportName(%q) = %q is not a safe file name", in, got)
		}
	}
}

func TestUniqueNamesSuffixesCollisions(t *testing.T) {
	got := uniqueNames([]string{"https://a.example", "http://a.example", "https://A.example/", "https://b.example"})
	want := []string{"a.example", "a.example-2", "a.example-3", "b.example"}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("got %q want %q", got, want)
	}
}

func newSite(title string) *httptest.Server {
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		fmt.Fprintf(w, "<!doctype html><html lang=en><head><title>%s</title></head><body><h1>%s</h1></body></html>", title, title)
	}))
}

func TestScanListWritesOneReportPerTargetAndContinuesOnFailure(t *testing.T) {
	a := newSite("Site A")
	defer a.Close()
	b := newSite("Site B")
	defer b.Close()
	down := httptest.NewServer(http.NotFoundHandler())
	downURL := down.URL
	down.Close() // connection refused from here on

	dir := t.TempDir()
	list := filepath.Join(dir, "urls.txt")
	content := strings.Join([]string{
		"# targets",
		a.URL,
		"ftp://bad.example", // invalid scheme: logged, batch continues
		downURL,             // unreachable: logged, batch continues
		"",
		b.URL,
	}, "\n")
	if err := os.WriteFile(list, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	mdDir := filepath.Join(dir, "md")
	jsonDir := filepath.Join(dir, "json")
	var log bytes.Buffer
	ok, failed, err := scanList(list, mdDir, jsonDir, Options{NoCrawl: true, Timeout: 5 * time.Second}, &log)
	if err != nil {
		t.Fatal(err)
	}
	if ok != 2 || failed != 2 {
		t.Fatalf("ok=%d failed=%d, want 2 and 2; log:\n%s", ok, failed, log.String())
	}
	for _, want := range []string{"ftp://bad.example: scan failed", downURL + ": scan failed"} {
		if !strings.Contains(log.String(), want) {
			t.Errorf("log missing %q:\n%s", want, log.String())
		}
	}

	for _, tc := range []struct{ url, title string }{{a.URL, "Site A"}, {b.URL, "Site B"}} {
		name := reportName(tc.url)
		md, err := os.ReadFile(filepath.Join(mdDir, name+".md"))
		if err != nil {
			t.Fatalf("markdown report for %s: %v", tc.url, err)
		}
		if !strings.Contains(string(md), tc.url) {
			t.Errorf("%s.md does not mention %q", name, tc.url)
		}
		js, err := os.ReadFile(filepath.Join(jsonDir, name+".json"))
		if err != nil {
			t.Fatalf("json report for %s: %v", tc.url, err)
		}
		if !strings.Contains(string(js), tc.title) {
			t.Errorf("%s.json does not mention %q", name, tc.title)
		}
	}
	entries, err := os.ReadDir(mdDir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 2 {
		t.Errorf("got %d markdown reports, want 2 (failed targets write none)", len(entries))
	}
}

func TestScanListMaxTimeAppliesPerTarget(t *testing.T) {
	slow := slowSiteServer(t)
	defer slow.Close()
	fast := newSite("Fast")
	defer fast.Close()

	dir := t.TempDir()
	list := filepath.Join(dir, "urls.txt")
	if err := os.WriteFile(list, []byte(slow.URL+"/\n"+fast.URL+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	mdDir := filepath.Join(dir, "md")
	var log bytes.Buffer
	began := time.Now()
	ok, failed, err := scanList(list, mdDir, "", Options{
		Concurrency: 2,
		Timeout:     5 * time.Second,
		MaxTime:     400 * time.Millisecond,
	}, &log)
	elapsed := time.Since(began)
	if err != nil {
		t.Fatal(err)
	}
	if elapsed > 3*time.Second {
		t.Fatalf("batch took %v; each target should stop near its 400ms budget", elapsed)
	}
	if ok != 2 || failed != 0 {
		t.Fatalf("ok=%d failed=%d, want 2 and 0; log:\n%s", ok, failed, log.String())
	}

	slowMD, err := os.ReadFile(filepath.Join(mdDir, reportName(slow.URL+"/")+".md"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(slowMD), "partial report of the 1 page(s)") {
		t.Errorf("slow target missing per-target budget note:\n%s", slowMD)
	}

	fastMD, err := os.ReadFile(filepath.Join(mdDir, reportName(fast.URL)+".md"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(fastMD), "-max-time") {
		t.Errorf("fast target should get a fresh budget, report mentions -max-time:\n%s", fastMD)
	}
	if !strings.Contains(string(fastMD), "Fast") {
		t.Errorf("fast target report missing title:\n%s", fastMD)
	}
}

func TestScanListRejectsEmptyList(t *testing.T) {
	dir := t.TempDir()
	list := filepath.Join(dir, "urls.txt")
	if err := os.WriteFile(list, []byte("# nothing\n\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, _, err := scanList(list, dir, "", Options{}, &bytes.Buffer{}); err == nil {
		t.Fatal("want an error for a list with no URLs")
	}
}
