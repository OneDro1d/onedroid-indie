// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"path/filepath"
	"strings"
	"testing"
)

// A claims check is not a certification. The report calls itself a "Claims check", calls what it looked at "checked
// claims", never calls a checked claim a "fact" (a fact is a part of a split claim), and never says "certified",
// "certificate" or "notarised" about its own output. The command name, the file names and the JSON keys keep "audit".

// wordingBanned are the words no report may use about itself (case-insensitive).
var wordingBanned = []string{"certif", "notaris", "notariz"}

func wordingScan(t *testing.T, what, text string) {
	t.Helper()
	low := strings.ToLower(text)
	for _, w := range wordingBanned {
		if i := strings.Index(low, w); i >= 0 {
			t.Errorf("%s contains %q: ...%s...", what, w, text[max(0, i-40):min(len(text), i+60)])
		}
	}
}

func wordingReport(t *testing.T, e *awEnv) (md, html string) {
	t.Helper()
	if code := e.witness(t); code != 0 {
		t.Fatalf("witness exit %d\n%s\n%s", code, e.stdout.String(), e.stderr.String())
	}
	if code := run([]string{"audit", "report", e.run}, strings.NewReader(""), &e.stdout, &e.stderr); code != 0 {
		t.Fatalf("report exit %d\n%s", code, e.stderr.String())
	}
	return readFile(t, filepath.Join(e.run, "audit-report.md")), readFile(t, filepath.Join(e.run, "audit-report.html"))
}

func TestReportIsACheckNotAnAudit(t *testing.T) {
	for name, e := range map[string]*awEnv{
		"fixture run": awStart(t, &awFake{keepCredits: 1, shareCred: 2}, true, true),
		"split claim": splitStart(t, &awFake{}),
	} {
		md, html := wordingReport(t, e)
		if !strings.HasPrefix(md, "# Claims check ") {
			t.Errorf("%s: the Markdown title is not \"Claims check\": %q", name, strings.SplitN(md, "\n", 2)[0])
		}
		if !strings.Contains(html, "<title>Claims check ") || !strings.Contains(html, "<h1>Claims check ") {
			t.Errorf("%s: the HTML title and heading are not \"Claims check\"", name)
		}
		for what, text := range map[string]string{"md": md, "html": html} {
			if strings.Contains(text, "Claims audit") || strings.Contains(text, "claims audit") {
				t.Errorf("%s %s still says \"claims audit\"", name, what)
			}
			if strings.Contains(text, "facts checked") {
				t.Errorf("%s %s calls checked claims facts", name, what)
			}
			wordingScan(t, name+" "+what, text)
		}
	}
}

func TestReportTotalsCountClaimsCheckedAndTheirChecks(t *testing.T) {
	md, _ := wordingReport(t, splitStart(t, &awFake{}))
	want := "3 claims checked (4 checks: a split claim counts as its facts, which are listed under it)"
	if !strings.Contains(md, want) {
		t.Errorf("the totals line lacks %q:\n%s", want, md)
	}
	// "fact" still names a part of a split claim, and the heading for what is not checked
	for _, keep := range []string{"| fact | words | argus verdict |", "Not a fact (opinion, goal, forecast)", "one fact per claim"} {
		if !strings.Contains(md, keep) {
			t.Errorf("the report lost %q", keep)
		}
	}
}
