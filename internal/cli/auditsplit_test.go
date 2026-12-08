// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// One fact per claim (the toolkit's step 4c): claims.jsonl holds a split claim's row (with "children") and a row for each of
// its facts (with "parent"). The witness step judges the facts and never the claim; the report lists the facts under the
// claim, counts claims once, and says that ranking saw the claim, not its facts.

const (
	splitC1    = `{"id":"C-001","claim":"We ship every Friday.","sources":[{"url":"https://example.com/","locator":"sources/example.com-index.html L2"}],"kind":"process","checkability":"A","status":"new","children":["C-001.1","C-001.2"]}`
	splitC11   = `{"id":"C-001.1","claim":"We ship","sources":[{"url":"https://example.com/","locator":"sources/example.com-index.html L2"}],"kind":"process","checkability":"A","status":"new","parent":"C-001"}`
	splitC12   = `{"id":"C-001.2","claim":"every Friday","sources":[{"url":"https://example.com/","locator":"sources/example.com-index.html L2"}],"kind":"process","checkability":"A","status":"new","parent":"C-001"}`
	splitProve = `{"id":"C-001.1","evidence":"artefact","refs":[{"ref":"repo/CHANGELOG.md#L2-3","quote":"Friday 2026-11-27: release 1.4."}],"note":"The changelog shows releases."}` + "\n" +
		`{"id":"C-001.2","evidence":"none","refs":[],"note":"Nothing says every Friday."}` + "\n"
)

// splitStart is the fixture run with C-001 split into two facts: C-001.1 evidenced, C-001.2 not.
func splitStart(t *testing.T, f *awFake) *awEnv {
	t.Helper()
	e := awStart(t, f, true, true)
	read := func(name string) []string {
		return strings.Split(strings.TrimRight(readFile(t, filepath.Join(e.run, name)), "\n"), "\n")
	}
	claims := read("claims.jsonl")
	claims = append([]string{splitC1, splitC11, splitC12}, claims[1:]...)
	verdicts := read("verdicts.jsonl")
	verdicts = append([]string{
		`{"id":"C-001","verdict":"NO EVIDENCE PUBLISHED","low_confidence":false,"withdrawn":false,"ruled":false,"rule":"confidence-field","partial":false,"to_judge":false,"children":["C-001.1","C-001.2"],"not_shown":"C-001.2"}`,
		`{"id":"C-001.1","verdict":"EVIDENCED","low_confidence":false,"withdrawn":false,"ruled":false,"rule":"confidence-field","partial":false,"to_judge":true}`,
		`{"id":"C-001.2","verdict":"NO EVIDENCE PUBLISHED","low_confidence":false,"withdrawn":false,"ruled":false,"rule":"confidence-field","partial":false,"to_judge":false}`,
	}, verdicts[1:]...)
	prove := read("prove.jsonl")
	prove = append([]string{strings.TrimRight(splitProve, "\n")}, prove[1:]...)
	for name, lines := range map[string][]string{"claims.jsonl": claims, "verdicts.jsonl": verdicts, "prove.jsonl": prove} {
		if err := os.WriteFile(filepath.Join(e.run, name), []byte(strings.Join(lines, "\n")+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return e
}

func TestASplitClaimIsNeverSentToTheWitnessItsFactsAre(t *testing.T) {
	f := &awFake{}
	e := splitStart(t, f)
	if code := e.witness(t); code != 0 {
		t.Fatalf("witness exit %d\n%s\n%s", code, e.stdout.String(), e.stderr.String())
	}
	ids := map[string]bool{}
	for _, l := range e.lines(t) {
		if l.ClaimID != "" {
			ids[l.ClaimID] = true
		}
		// its words are looked for on the page (auditsplit_quote_test.go); the claim itself is never judged
		if l.ClaimID == "C-001" && l.Method == "judge.supports" && (l.RecordID != "" || l.Note != "not sent: "+splitNotJudged) {
			t.Errorf("the split claim itself was judged, or not said why not: %+v", l)
		}
	}
	if !ids["C-001.1"] {
		t.Errorf("its evidenced fact was not sent: %v", ids)
	}
	for _, c := range f.checksOf("quote.in-source") {
		if c.Quote == "We ship" || c.Quote == "every Friday" {
			t.Errorf("a fact's words were looked for on the page: %q", c.Quote)
		}
	}
}

func TestTheReportListsFactsUnderTheirClaimAndCountsClaimsOnce(t *testing.T) {
	f := &awFake{}
	e := splitStart(t, f)
	if code := e.witness(t); code != 0 {
		t.Fatalf("witness exit %d\n%s", code, e.stderr.String())
	}
	if code := run([]string{"audit", "report", e.run}, strings.NewReader(""), &e.stdout, &e.stderr); code != 0 {
		t.Fatalf("report exit %d %s", code, e.stderr.String())
	}
	md := readFile(t, filepath.Join(e.run, "audit-report.md"))
	for _, want := range []string{"3 claims checked (4 parts and claims checked: a split claim counts as its parts, which are listed under it)", "Ranking saw the parent claim, not its children.",
		"argus verdicts: CONTRADICTED 1, NO EVIDENCE PUBLISHED 2"} {
		if !strings.Contains(md, want) {
			t.Errorf("the report lacks %q:\n%s", want, md)
		}
	}
	if strings.Contains(md, "### C-001.1") || strings.Contains(md, "### C-001.2") {
		t.Errorf("a fact has a section of its own:\n%s", md)
	}
	c1, _, _ := strings.Cut(md[strings.Index(md, "### C-001"):], "\n### ")
	i1, i2 := strings.Index(c1, "| C-001.1 | We ship | EVIDENCED |"), strings.Index(c1, "| C-001.2 | every Friday | NO EVIDENCE PUBLISHED |")
	if i1 < 0 || i2 < i1 {
		t.Errorf("C-001's section does not list its parts, in order, with their verdicts:\n%s", c1)
	}
	if !strings.Contains(c1, "- argus verdict: NO EVIDENCE PUBLISHED\n") {
		t.Errorf("the claim's verdict is not the computed one:\n%s", c1)
	}
	html := readFile(t, filepath.Join(e.run, "audit-report.html"))
	if !strings.Contains(html, "Ranking saw the parent claim, not its children.") || !strings.Contains(html, "C-001.1") {
		t.Errorf("the HTML report does not agree with the Markdown")
	}
}

func TestAClaimNotSplitSaysWhy(t *testing.T) {
	f := &awFake{}
	e := awStart(t, f, true, true)
	b := readFile(t, filepath.Join(e.run, "claims.jsonl"))
	b = strings.Replace(b, `"status":"new"}`, `"status":"new","split":"not split: coverage up to"}`, 1)
	if err := os.WriteFile(filepath.Join(e.run, "claims.jsonl"), []byte(b), 0o644); err != nil {
		t.Fatal(err)
	}
	if code := e.witness(t); code != 0 {
		t.Fatalf("witness exit %d\n%s", code, e.stderr.String())
	}
	if code := run([]string{"audit", "report", e.run}, strings.NewReader(""), &e.stdout, &e.stderr); code != 0 {
		t.Fatalf("report exit %d %s", code, e.stderr.String())
	}
	md := readFile(t, filepath.Join(e.run, "audit-report.md"))
	c1, _, _ := strings.Cut(md[strings.Index(md, "### C-001"):], "\n### ")
	if !strings.Contains(c1, "- split: not split: coverage up to\n") {
		t.Errorf("C-001's section does not say why it was not split:\n%s", c1)
	}
}
