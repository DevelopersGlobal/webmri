package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func diffFixture(t *testing.T, name string, rep *Report) string {
	t.Helper()
	data, err := WriteJSON(rep)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func diffBase() *Report {
	return &Report{
		Tool: "webmri", Version: "test", Target: "https://example.com", ScannedAt: "2026-01-01T00:00:00Z",
		Pages: []PageResult{
			{URL: "https://example.com/", Status: 200},
			{URL: "https://example.com/about", Status: 200},
			{URL: "https://example.com/old", Status: 200},
		},
		Stack: []Finding{
			{Name: "WordPress", Category: "cms", Confidence: "observed"},
			{Name: "Cloudflare", Category: "cdn", Confidence: "inferred"},
		},
		Design: DesignTokens{
			CustomProperties: map[string]string{"--brand": "#111111", "--gone": "1px"},
			TopColors:        []TokenCount{{Token: "#ffffff", Count: 9}, {Token: "#000000", Count: 3}},
			TopFonts:         []TokenCount{{Token: "Inter", Count: 4}},
			Meta:             []MetaToken{{Property: "theme-color", Value: "#111111", Page: "https://example.com/"}},
		},
		Routes: []string{"/", "/about", "/old"},
	}
}

func runDiffFiles(t *testing.T, oldPath, newPath string) (int, string, string) {
	t.Helper()
	var stdout, stderr bytes.Buffer
	code := runDiff([]string{oldPath, newPath}, &stdout, &stderr)
	return code, stdout.String(), stderr.String()
}

func TestDiffListsChangesInBothDirections(t *testing.T) {
	newRep := diffBase()
	newRep.ScannedAt = "2026-02-01T00:00:00Z"
	newRep.Pages = []PageResult{
		{URL: "https://example.com/", Status: 200},
		{URL: "https://example.com/about", Status: 404},
		{URL: "https://example.com/new", Status: 0, Error: "timeout"},
	}
	newRep.Stack = []Finding{
		{Name: "Next.js", Category: "framework", Confidence: "observed"},
		{Name: "Cloudflare", Category: "cdn", Confidence: "observed"},
	}
	newRep.Design = DesignTokens{
		CustomProperties: map[string]string{"--brand": "#222222", "--added": "2rem"},
		TopColors:        []TokenCount{{Token: "#ffffff", Count: 2}, {Token: "#ff0000", Count: 1}},
		TopFonts:         []TokenCount{{Token: "Inter", Count: 1}},
	}
	newRep.Routes = []string{"/", "/about", "/new"}

	code, out, errOut := runDiffFiles(t, diffFixture(t, "old.json", diffBase()), diffFixture(t, "new.json", newRep))
	if code != 0 || errOut != "" {
		t.Fatalf("exit %d, stderr %q", code, errOut)
	}
	want := strings.Join([]string{
		"webmri diff: https://example.com (2026-01-01T00:00:00Z) -> https://example.com (2026-02-01T00:00:00Z)",
		"+ stack: Next.js (framework), observed",
		"- stack: WordPress (cms), observed",
		"~ stack: Cloudflare (cdn), inferred -> observed",
		"+ route: /new",
		"- route: /old",
		"+ css var: --added: 2rem",
		"- css var: --gone: 1px",
		"~ css var: --brand: #111111 -> #222222",
		"+ top color: #ff0000",
		"- top color: #000000",
		"- meta: theme-color: #111111",
		"+ page: https://example.com/new error",
		"- page: https://example.com/old 200",
		"~ page: https://example.com/about 200 -> 404",
	}, "\n") + "\n"
	if out != want {
		t.Fatalf("got:\n%s\nwant:\n%s", out, want)
	}
}

func TestDiffNoChanges(t *testing.T) {
	path := diffFixture(t, "same.json", diffBase())
	code, out, errOut := runDiffFiles(t, path, path)
	if code != 0 || errOut != "" {
		t.Fatalf("exit %d, stderr %q", code, errOut)
	}
	if !strings.HasSuffix(out, "\nno changes\n") {
		t.Fatalf("got %q, want a trailing \"no changes\"", out)
	}
}

func TestDiffRejectsBadInput(t *testing.T) {
	good := diffFixture(t, "good.json", diffBase())
	dir := t.TempDir()
	notJSON := filepath.Join(dir, "report.md")
	if err := os.WriteFile(notJSON, []byte("# webmri report\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	otherTool := filepath.Join(dir, "other.json")
	if err := os.WriteFile(otherTool, []byte(`{"tool":"something-else"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	for name, args := range map[string][]string{
		"one file":   {good},
		"missing":    {good, filepath.Join(dir, "nope.json")},
		"not json":   {good, notJSON},
		"other tool": {otherTool, good},
	} {
		var stdout, stderr bytes.Buffer
		if code := runDiff(args, &stdout, &stderr); code != 1 || stdout.Len() != 0 || stderr.Len() == 0 {
			t.Errorf("%s: exit %d, stdout %q, stderr %q", name, code, stdout.String(), stderr.String())
		}
	}
}

func TestRunDispatchesDiff(t *testing.T) {
	// run's diff path must not touch the scan flags: a wrong argument count
	// is a diff usage error, not a scan.
	if code := run([]string{"diff", "only-one.json"}); code != 1 {
		t.Fatalf("exit %d, want 1", code)
	}
}
