// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"path/filepath"
	"strings"
	"testing"
)

// A split claim's own words are the page's words: the witness step looks for them on the page (quote.in-source), as it does
// for a claim that was not split. Its facts are still never looked for (they are not the page's words), and the claim itself
// is still never judged (its facts are). Found on onedroid.ai/pricing, run a-20261208T143238 (Indie 0.6.5): the two split
// claims got no call at all, and the report told the person to run `onedroid audit witness`, which never asks it.

func TestASplitClaimsOwnWordsAreLookedForOnThePage(t *testing.T) {
	f := &awFake{}
	e := splitStart(t, f)
	if code := e.witness(t); code != 0 {
		t.Fatalf("witness exit %d\n%s\n%s", code, e.stdout.String(), e.stderr.String())
	}
	found := false
	for _, c := range f.checksOf("quote.in-source") {
		if c.Quote == "We ship every Friday." {
			found = true
		}
		if c.Quote == "We ship" || c.Quote == "every Friday" {
			t.Errorf("a fact's words were looked for on the page: %q", c.Quote)
		}
	}
	if !found {
		t.Errorf("the split claim's own words were not looked for on the page")
	}
	for _, l := range e.lines(t) {
		if l.ClaimID == "C-001" && l.Method == "judge.supports" && l.RecordID != "" {
			t.Errorf("the split claim itself was judged: %+v", l)
		}
	}
}

func TestTheReportNeverSaysASplitClaimWaitsOnTheWitnessStep(t *testing.T) {
	f := &awFake{}
	e := splitStart(t, f)
	if code := e.witness(t); code != 0 {
		t.Fatalf("witness exit %d\n%s", code, e.stderr.String())
	}
	if code := run([]string{"audit", "report", e.run}, strings.NewReader(""), &e.stdout, &e.stderr); code != 0 {
		t.Fatalf("report exit %d %s", code, e.stderr.String())
	}
	md := readFile(t, filepath.Join(e.run, "audit-report.md"))
	c1, _, _ := strings.Cut(md[strings.Index(md, "### C-001"):], "\n### ")
	if strings.Contains(c1, "the witness step has not asked this") {
		t.Errorf("after the witness step ran, the report still says it has not asked a split claim's question:\n%s", c1)
	}
}
