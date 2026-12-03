// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// A claims check is not a certification. The report calls itself a "Claims check", calls what it looked at "checked
// claims", never calls a checked claim or a part of a split claim a "fact", and never says "certified",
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

func TestReportTotalsCountClaimsCheckedAndTheirParts(t *testing.T) {
	md, _ := wordingReport(t, splitStart(t, &awFake{}))
	want := "3 claims checked (4 parts and claims checked: a split claim counts as its parts, which are listed under it)"
	if !strings.Contains(md, want) {
		t.Errorf("the totals line lacks %q:\n%s", want, md)
	}
	// a statement a claim was split into is a "part"; only the heading for what is not checked says "fact"
	for _, keep := range []string{"| part | words | argus verdict |", "Not a fact (opinion, goal, forecast)", "split into parts, one checkable statement each"} {
		if !strings.Contains(md, keep) {
			t.Errorf("the report lost %q", keep)
		}
	}
}

var (
	wordingAudit   = regexp.MustCompile(`(?i)\baudit\w*`)
	wordingAllowed = regexp.MustCompile(`(?i)onedroid audit|audit-report\.(md|html)`)
	wordingCert    = regexp.MustCompile(`(?i)(certif|notaris|notariz)\w*`)
	wordingFacts   = regexp.MustCompile(`(?i)facts`)
	wordingFact    = regexp.MustCompile(`(?i)\bfact\b`)
)

// wordingRule checks the rendered report against the wording rule: a statement a claim was split into is a "part" (no
// "fact" column, no "facts"), "audit" only in the command name and file names, "certif..." only in "not a certificate".
func wordingRule(t *testing.T, what, text string) {
	t.Helper()
	ctx := func(i int) string { return strings.ReplaceAll(text[max(0, i-50):min(len(text), i+70)], "\n", " ") }
	if strings.Contains(text, "| fact |") || strings.Contains(text, "<th>fact</th>") {
		t.Errorf("%s has a table header cell \"fact\"", what)
	}
	for _, m := range wordingFacts.FindAllStringIndex(text, -1) {
		t.Errorf("%s says \"facts\": ...%s...", what, ctx(m[0]))
	}
	for _, m := range wordingAudit.FindAllStringIndex(text, -1) {
		// the match must sit inside "onedroid audit" or a file name such as audit-report.md
		ok := false
		for _, a := range wordingAllowed.FindAllStringIndex(text, -1) {
			if a[0] <= m[0] && m[1] <= a[1] {
				ok = true
			}
		}
		if !ok {
			t.Errorf("%s says %q outside \"onedroid audit\" and file names: ...%s...", what, text[m[0]:m[1]], ctx(m[0]))
		}
	}
	for _, m := range wordingCert.FindAllStringIndex(text, -1) {
		if !strings.HasSuffix(strings.ToLower(text[:m[1]]), "not a certificate") {
			t.Errorf("%s says %q outside \"not a certificate\": ...%s...", what, text[m[0]:m[1]], ctx(m[0]))
		}
	}
	if i := wordingFact.FindStringIndex(strings.ReplaceAll(text, "Not a fact (opinion, goal, forecast)", "")); i != nil {
		t.Errorf("%s says \"fact\" outside the heading \"Not a fact (opinion, goal, forecast)\"", what)
	}
	if !strings.Contains(text, "Not a fact (opinion, goal, forecast)") {
		t.Errorf("%s lost the heading \"Not a fact (opinion, goal, forecast)\"", what)
	}
}

func TestRenderedReportFollowsTheWordingRule(t *testing.T) {
	for name, e := range map[string]*awEnv{
		"fixture run": awStart(t, &awFake{keepCredits: 1, shareCred: 2}, true, true),
		"split claim": splitStart(t, &awFake{}),
	} {
		md, html := wordingReport(t, e)
		wordingRule(t, name+" md", md)
		wordingRule(t, name+" html", html)
	}
}
