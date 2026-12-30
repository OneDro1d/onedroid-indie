// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// The fixture run under testdata/audit/a-fixture is a finished argus-claims run of a made-up publisher, example.com.
// testdata/audit/expected holds what the witness step writes for it against the fake witness (witness.jsonl and the signed
// records) and what the report step makes of that (report.md, report.html). Set ONEDROID_UPDATE_GOLDEN=1 to write them again.

const awExpected = "testdata/audit/expected"

func goldenCheck(t *testing.T, name, got string) {
	t.Helper()
	p := filepath.Join(awExpected, name)
	if os.Getenv("ONEDROID_UPDATE_GOLDEN") != "" {
		if err := os.MkdirAll(awExpected, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(got), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	if string(want) != got {
		t.Fatalf("%s differs from %s (ONEDROID_UPDATE_GOLDEN=1 writes it again)\n--- got\n%s", name, p, got)
	}
}

// answeredRun puts the expected answers and their signed records into the run folder dir, in a home that knows the stand-in's key.
func answeredRun(t *testing.T, dir string) {
	t.Helper()
	t.Setenv("VALOR_HOME", filepath.Join(t.TempDir(), "valor"))
	knownWitness(t, "http://127.0.0.1:9/mcp")
	copyFile(t, filepath.Join(awExpected, "witness.jsonl"), filepath.Join(dir, "witness.jsonl"))
	if err := os.MkdirAll(filepath.Join(dir, "records"), 0o700); err != nil {
		t.Fatal(err)
	}
	copyTree(t, filepath.Join(awExpected, "records"), filepath.Join(dir, "records"))
}

func TestAuditFixtureRunWitnessThenReportMatchesTheExpectedFiles(t *testing.T) {
	f := &awFake{keepCredits: 1, shareCred: 2}
	e := awStart(t, f, true, true)
	if code := e.witness(t); code != 0 {
		t.Fatalf("witness exit %d\n%s\n%s", code, e.stdout.String(), e.stderr.String())
	}
	goldenCheck(t, "witness.jsonl", readFile(t, filepath.Join(e.run, "witness.jsonl")))
	if os.Getenv("ONEDROID_UPDATE_GOLDEN") != "" {
		if err := os.RemoveAll(filepath.Join(awExpected, "records")); err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(filepath.Join(awExpected, "records"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	made, _ := filepath.Glob(filepath.Join(e.run, "records", "*.json"))
	for _, p := range made {
		goldenCheck(t, filepath.Join("records", filepath.Base(p)), readFile(t, p))
	}
	if kept, _ := filepath.Glob(filepath.Join(awExpected, "records", "*.json")); len(kept) != len(made) || len(made) == 0 {
		t.Fatalf("%d records made, %d expected", len(made), len(kept))
	}
	if code := run([]string{"audit", "report", e.run}, strings.NewReader(""), &e.stdout, &e.stderr); code != 0 {
		t.Fatalf("report exit %d\n%s", code, e.stderr.String())
	}
	goldenCheck(t, "report.md", readFile(t, filepath.Join(e.run, "audit-report.md")))
	goldenCheck(t, "report.html", readFile(t, filepath.Join(e.run, "audit-report.html")))
}

// The argus merge step writes RUN/report.md; the audit report must never overwrite it (the first real run, 29 Nov 2026,
// lost the merge report that way).
func TestAuditReportLeavesTheArgusReportAlone(t *testing.T) {
	f := &awFake{}
	e := awStart(t, f, true, true)
	if code := e.witness(t); code != 0 {
		t.Fatalf("witness exit %d\n%s\n%s", code, e.stdout.String(), e.stderr.String())
	}
	argus := "# the argus merge report\n"
	if err := os.WriteFile(filepath.Join(e.run, "report.md"), []byte(argus), 0o644); err != nil {
		t.Fatal(err)
	}
	if code := run([]string{"audit", "report", e.run}, strings.NewReader(""), &e.stdout, &e.stderr); code != 0 {
		t.Fatalf("report exit %d\n%s", code, e.stderr.String())
	}
	if got := readFile(t, filepath.Join(e.run, "report.md")); got != argus {
		t.Fatalf("the argus report.md was changed: %q", got)
	}
	if _, err := os.Stat(filepath.Join(e.run, "audit-report.md")); err != nil {
		t.Fatal(err)
	}
}

// the report step reads only the run's files: the expected witness.jsonl and the fixture give the expected report.
func TestAuditReportReadsOnlyTheRunFolder(t *testing.T) {
	runs := t.TempDir()
	dir := filepath.Join(runs, "a-fixture")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	copyTree(t, filepath.Join(awFixture, "a-fixture"), dir)
	copyFile(t, filepath.Join(awFixture, "a-fixture.onedroid.json"), filepath.Join(runs, "a-fixture.onedroid.json"))
	answeredRun(t, dir)
	var out, errb strings.Builder
	if code := run([]string{"audit", "report", dir}, strings.NewReader(""), &out, &errb); code != 0 {
		t.Fatalf("exit %d %s", code, errb.String())
	}
	md := readFile(t, filepath.Join(dir, "audit-report.md"))
	html := readFile(t, filepath.Join(dir, "audit-report.html"))
	for _, want := range []string{"## Pages", "## Totals", "claims: 5 listed, 3 selected", "argus verdicts: CONTRADICTED 1, EVIDENCED 1, NO EVIDENCE PUBLISHED 1",
		"witness, judge.supports: SUPPORTED 2", "witness, match.text: SUPPORTED 2", "witness, quote.in-source: NOT_SUPPORTED 1, SUPPORTED 3",
		"credits spent: 53 (quote checks 4, judged claims 22, page observations 0, keeps 9, shares 18)", "## Cited pages", "witness, page.live: SUPPORTED 1",
		"### C-001", "### C-002", "### C-003",
		"sources/example.com-index.html, line 4", "no evidence published, so there is nothing to judge"} {
		if !strings.Contains(md, want) {
			t.Errorf("report.md lacks %q", want)
		}
	}
	for _, id := range []string{"C-001", "C-002", "C-003"} {
		if !strings.Contains(html, "<h3>"+id+"</h3>") {
			t.Errorf("report.html lacks the heading of %s", id)
		}
	}
	// one self-contained file: no script, no outside stylesheet, image or frame
	for _, bad := range []string{"<script", "<link", "<img", "<iframe", "src=", "javascript:", "@import", "url("} {
		if strings.Contains(strings.ToLower(html), bad) {
			t.Errorf("report.html contains %q", bad)
		}
	}
	if !regexp.MustCompile(`<style>[^<]+</style>`).MatchString(html) || !strings.Contains(html, `<a href="https://evidence.example/r/`) {
		t.Error("report.html has no inline style or no link")
	}
	// every witness link is in both files, and the warning about them is at the top
	for _, l := range readJSONLines(t, filepath.Join(dir, "witness.jsonl")) {
		if l.Link != "" && (!strings.Contains(md, l.Link) || !strings.Contains(html, strings.ReplaceAll(l.Link, "&", "&amp;"))) {
			t.Errorf("the link of %s %s is not in the report", l.ClaimID+l.Page, l.Method)
		}
	}
	if !strings.Contains(md, "do not publish this report unless the records are public") && !strings.Contains(strings.ToLower(md), "do not publish this report unless the records are public") {
		t.Error("no warning that the links are secrets")
	}
}

func TestAuditReportNeedsAWitnessFile(t *testing.T) {
	runs := t.TempDir()
	dir := filepath.Join(runs, "a-fixture")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	copyTree(t, filepath.Join(awFixture, "a-fixture"), dir)
	var out, errb strings.Builder
	if code := run([]string{"audit", "report", dir}, strings.NewReader(""), &out, &errb); code != 3 {
		t.Fatalf("exit %d, want 3: %s", code, errb.String())
	}
	if code := run([]string{"audit", "report"}, strings.NewReader(""), &out, &errb); code != 2 {
		t.Fatalf("no run given: exit %d", code)
	}
}

func copyFile(t *testing.T, from, to string) {
	t.Helper()
	b, err := os.ReadFile(from)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(to, b, 0o644); err != nil {
		t.Fatal(err)
	}
}

func readJSONLines(t *testing.T, p string) []witnessLine {
	t.Helper()
	ls, err := readJSONL[witnessLine](p)
	if err != nil {
		t.Fatal(err)
	}
	return ls
}
