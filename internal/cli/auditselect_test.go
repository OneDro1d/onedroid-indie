// SPDX-License-Identifier: Apache-2.0

//go:build !windows

package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/OneDro1d/onedroid-indie/internal/claimcheck"
	"github.com/OneDro1d/onedroid-indie/internal/recorder"
)

// The claims an audit checks are the top ones: `--max N` (default 25) and `--importance` (default high), the smaller limit
// winning. The plugin's select step does the cutting (its tests are in the toolkit); these tests are the Go side: the flags
// and settings, the cost shown before anything starts, the witness step sending only the selection, and the report.

func readSettings(t *testing.T, e *acEnv, id string) map[string]any {
	t.Helper()
	var set map[string]any
	if err := json.Unmarshal([]byte(readFile(t, filepath.Join(e.project, "argus-claims-runs", id+".onedroid.json"))), &set); err != nil {
		t.Fatal(err)
	}
	return set
}

func TestAuditTheDefaultIs25ClaimsOfHighImportance(t *testing.T) {
	e := acStart(t, "3 12", "claude", 0)
	e.consent(t)
	if code, _, errs := audit(t, "", "https://example.com/", "--run", "d1"); code != 0 {
		t.Fatalf("%d %s", code, errs)
	}
	set := readSettings(t, e, "d1")
	if set["max"] != float64(25) || set["importance"] != "high" {
		t.Fatalf("settings %v", set)
	}
	if code, _, errs := audit(t, "", "https://example.com/", "--run", "d2", "--max", "5", "--importance", "medium"); code != 0 {
		t.Fatalf("%d %s", code, errs)
	}
	set = readSettings(t, e, "d2")
	if set["max"] != float64(5) || set["importance"] != "medium" {
		t.Fatalf("settings %v", set)
	}
	// the settings file is where the plugin's select step reads them: the skill passes no number or word itself
	for _, args := range [][]string{{"--max", "0"}, {"--max", "-1"}, {"--importance", "urgent"}, {"--importance", ""}} {
		os.Remove(e.args)
		if code, _, _ := audit(t, "", append([]string{"https://example.com/", "--run", "d3"}, args...)...); code != 2 || e.claudeRan() {
			t.Errorf("%v: exit %d, claude ran %v", args, code, e.claudeRan())
		}
	}
	// an old settings file with no max or importance is the defaults
	set2 := auditSettings{}.withDefaults()
	if set2.Max != 25 || set2.Importance != "high" {
		t.Fatalf("defaults %+v", set2)
	}
}

func TestAuditPrintsTheMostTheRunCanCostBeforeItStartsClaude(t *testing.T) {
	e := acStart(t, "3 12", "claude", 0)
	e.consent(t)
	// the default: 25 x (1 + 12) = 325 at the least, 330 with the page observation charged
	code, out, errs := audit(t, "", "https://example.com/", "--run", "c1")
	if code != 0 {
		t.Fatalf("%d %s", code, errs)
	}
	for _, want := range []string{"25 claim(s) x (1 quote check + 12 judged claim at the least (price list)) = 325 credits",
		"plus 1 page observation x 5 credits each (price list) for match.text = 5 credits when the witness observes the page fresh (a reused observation costs 0)",
		"Total: at least 325 credits, 330 if the page is observed fresh", "Evidence bytes kept: 0, no evidence bytes are kept"} {
		if !strings.Contains(out, want) {
			t.Errorf("the cost text lacks %q:\n%s", want, out)
		}
	}
	// there is no free daily allowance on page observations (onedroid-witness #60): the text never promises one
	if strings.Contains(out, "free") || strings.Contains(out, "a day") {
		t.Errorf("the cost text still names a free allowance:\n%s", out)
	}
	if !e.claudeRan() {
		t.Fatal("claude did not start")
	}
	// another maximum, a file (no page observation), and an unreadable price list
	_, out, _ = audit(t, "", "https://example.com/", "--run", "c2", "--max", "10")
	if !strings.Contains(out, "Total: at least 130 credits, 135 if the page is observed fresh") {
		t.Errorf("--max 10:\n%s", out)
	}
	file := filepath.Join(e.project, "notes.md")
	if err := os.WriteFile(file, []byte("We ship every Friday.\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	_, out, _ = audit(t, "", "notes.md", "--run", "c3")
	if !strings.Contains(out, "Total: at least 325 credits;") || !strings.Contains(out, "no page observation (a local file has no live page)") {
		t.Errorf("a file:\n%s", out)
	}
	auditReadPrices = func(recorder.Store, recorder.Config) (claimcheck.Prices, bool) { return claimcheck.Prices{}, false }
	_, out, _ = audit(t, "", "https://example.com/", "--run", "c4")
	if !strings.Contains(out, "(price list unreadable, assumed)") || !strings.Contains(out, "Total: at least 325 credits, 330 if") {
		t.Errorf("unreadable price list:\n%s", out)
	}
}

func TestAuditTheConsentQuestionStatesTheMostItCanCost(t *testing.T) {
	e := acStart(t, "3 12", "claude", 0)
	withTTY(t)
	code, out, errs := audit(t, "n\n", "https://example.com/", "--run", "q1", "--max", "3")
	if code != 2 || e.claudeRan() {
		t.Fatalf("%d %s", code, errs)
	}
	if !strings.Contains(out, "Go ahead? This check costs at least 39 credits. [y/N] ") { // 3 x (1 + 12)
		t.Fatalf("the question:\n%s", out)
	}
}

func TestAuditWitnessSendsOnlyTheSelectedClaims(t *testing.T) {
	f := &awFake{}
	e := awStart(t, f, true, true)
	if code := e.witness(t); code != 0 {
		t.Fatalf("exit %d\n%s\n%s", code, e.stdout.String(), e.stderr.String())
	}
	// the fixture lists five claims and selected three: C-004 and C-005 are in claims-all.jsonl only
	for _, c := range f.checksOf("") {
		if c.Quote == "Example Co builds small tools." {
			t.Errorf("the unselected C-004 was sent: %+v", c)
		}
	}
	if n := len(f.checksOf("quote.in-source")); n != 4 {
		t.Errorf("%d quote checks, want 4 (C-001: 1, C-002: 2 fragments, C-003: 1)", n)
	}
	rows := readFile(t, filepath.Join(e.run, "onedroid-claims.jsonl"))
	witness := readFile(t, filepath.Join(e.run, "witness.jsonl"))
	for _, left := range []string{"C-004", "C-005"} {
		if strings.Contains(rows, left) || strings.Contains(witness, left) {
			t.Errorf("%s is in the witness step's files", left)
		}
	}
	if !strings.Contains(e.stdout.String(), "(3 of the 5 listed claims were selected; ceiling 300)") {
		t.Errorf("the estimate does not say what was selected:\n%s", e.stdout.String())
	}
	// 2 match.text pages and 1 page.live: a page.live whose page is gone is two fresh observations, so the most is
	// 5 + 5 + 2 x 5 = 20, and the ceiling is held against the claims' 28 plus that 20
	for _, want := range []string{"page observations (match.text, page.live): 3 page(s) x 5 credits each (price list); each fresh observation is charged and a reused one costs 0, so they add 0 to 20 credits (a page.live counts twice: a page that is gone is observed again to confirm it)",
		"held against the ceiling: 28 + at most 20 for page observations = 48 credits (ceiling 300)",
		"evidence bytes kept: 0, no evidence bytes kept"} {
		if !strings.Contains(e.stdout.String(), want) {
			t.Errorf("the estimate lacks %q:\n%s", want, e.stdout.String())
		}
	}
	if strings.Contains(e.stdout.String(), "are free") || strings.Contains(e.stdout.String(), "a day") {
		t.Errorf("the estimate still names a free allowance:\n%s", e.stdout.String())
	}
}

func TestAuditWitnessRefusesAClaimsFileThatIsNotTheSelection(t *testing.T) {
	f := &awFake{}
	e := awStart(t, f, true, true)
	if err := os.WriteFile(filepath.Join(e.run, "selection.json"),
		[]byte(`{"max":25,"importance":"high","listed":5,"selected":["C-001","C-002"],"left_out":{"high":1,"medium":1,"low":1}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if code := e.witness(t); code != 3 {
		t.Fatalf("exit %d, want 3\n%s", code, e.stderr.String())
	}
	if !strings.Contains(e.stderr.String(), "claims.jsonl is not the selection") || len(f.tools()) != 0 {
		t.Fatalf("stderr %q, calls %v", e.stderr.String(), f.tools())
	}
}

func TestAuditReportShowsTheRankingTheLabelsAndWhatWasLeftOut(t *testing.T) {
	f := &awFake{keepCredits: 1, shareCred: 2}
	e := awStart(t, f, true, true)
	if code := e.witness(t); code != 0 {
		t.Fatalf("witness exit %d", code)
	}
	if code := run([]string{"audit", "report", e.run}, strings.NewReader(""), &e.stdout, &e.stderr); code != 0 {
		t.Fatalf("report exit %d\n%s", code, e.stderr.String())
	}
	md := readFile(t, filepath.Join(e.run, "audit-report.md"))
	html := readFile(t, filepath.Join(e.run, "audit-report.html"))
	for _, want := range []string{
		"claims: 5 listed, 3 selected (importance high or higher, at most 25); left out: high 0, medium 1, low 1",
		"The claims are ranked by how much each matters to a reader of the page, never by how easy it is to prove or disprove, and the ranking is made before any check, evidence or verdict exists, so it never sees one.",
		"- rank: 1 of 5 listed\n- importance: high\n- why: A reader deciding whether to buy would act on the price being free or not.\n- where: sources/example.com-pricing.html, line 3\n- argus verdict: CONTRADICTED",
		"- rank: 3 of 5 listed\n- importance: high\n- why: It is the central promise about how often the product changes.\n",
		"credits spent: 53 (quote checks 4, judged claims 22, page observations 0, keeps 9, shares 18)",
		"evidence bytes kept: 0 credits, no evidence bytes are kept",
	} {
		if !strings.Contains(md, want) {
			t.Errorf("report.md lacks %q", want)
		}
	}
	// the ranker's order, most important first: C-003, C-002, C-001; the unselected claims are not in it
	i3, i2, i1 := strings.Index(md, "### C-003"), strings.Index(md, "### C-002"), strings.Index(md, "### C-001")
	if !(i3 > 0 && i3 < i2 && i2 < i1) {
		t.Errorf("claims are not in rank order: %d %d %d", i3, i2, i1)
	}
	if strings.Contains(md, "### C-004") || strings.Contains(md, "### C-005") {
		t.Error("a claim that was left out is in the report")
	}
	for _, want := range []string{"<li>importance: high</li>", "<li>rank: 1 of 5 listed</li>"} {
		if !strings.Contains(html, want) {
			t.Errorf("report.html lacks %q", want)
		}
	}
}

func TestAuditReportOfARunThatWasNeverRankedStillWorks(t *testing.T) {
	f := &awFake{}
	e := awStart(t, f, true, true)
	for _, name := range []string{"selection.json", "ranking.json", "claims-all.jsonl"} {
		if err := os.Remove(filepath.Join(e.run, name)); err != nil {
			t.Fatal(err)
		}
	}
	if code := e.witness(t); code != 0 {
		t.Fatalf("witness exit %d\n%s", code, e.stderr.String())
	}
	if code := run([]string{"audit", "report", e.run}, strings.NewReader(""), &e.stdout, &e.stderr); code != 0 {
		t.Fatalf("report exit %d\n%s", code, e.stderr.String())
	}
	md := readFile(t, filepath.Join(e.run, "audit-report.md"))
	if !strings.Contains(md, "claims: 3 (no ranking or selection was made: every listed claim is here)") || strings.Contains(md, "rank:") {
		t.Errorf("report:\n%s", md)
	}
}

// With the default 25 claims, a judged claim at its least price 12 makes the least the claims cost 25 x (1 + 12) = 325,
// and a page checked by URL adds one page observation (5): no observation is free since onedroid-witness #60, and the
// ceiling is held against both. The default --max-credits is 330, so the default URL run fits its own default ceiling
// at the least price (300, an older default, fitted only the old, too low price 11), and a run whose claims cost one
// credit more each is over it.
func TestAuditDefaultClaimCountFitsTheDefaultCeilingAtTheLeastJudgedPrice(t *testing.T) {
	if auditDefaultCredits != 330 {
		t.Fatalf("default --max-credits %d, want 330", auditDefaultCredits)
	}
	e := acStart(t, "3 12", "claude", 0)
	cfg := recorder.LoadConfig(e.store)
	got := auditMaxCost(e.store, cfg, 25, auditDefaultCredits, "file", false)
	if got.total != 325 || got.most != 325 || got.most > auditDefaultCredits {
		t.Fatalf("file: total %d most %d, want 325 and 325, within the default ceiling %d", got.total, got.most, auditDefaultCredits)
	}
	url := auditMaxCost(e.store, cfg, 25, auditDefaultCredits, "url", false)
	if url.total != 325 || url.most != 330 || url.most > auditDefaultCredits {
		t.Fatalf("url: total %d most %d, want 325 and 330, within the default ceiling %d", url.total, url.most, auditDefaultCredits)
	}
	if old := auditMaxCost(e.store, cfg, 25, 325, "url", false); old.most <= 325 {
		t.Fatalf("url most %d is within 325: the page observation would not count", old.most)
	}
	if got := auditMaxCost(e.store, cfg, 25, 300, "file", false); got.total <= 300 {
		t.Fatalf("total %d is within the old default 300: the old default would have let it through", got.total)
	}
	// the number the old price (11) gave
	auditReadPrices = func(recorder.Store, recorder.Config) (claimcheck.Prices, bool) {
		return claimcheck.Prices{Judge: 11, JudgeKnown: true}, true
	}
	if old := auditMaxCost(e.store, cfg, 25, auditDefaultCredits, "file", false); old.total != 300 {
		t.Fatalf("with 11: %d", old.total)
	}
	// one credit more per judged claim: over the default ceiling
	auditReadPrices = func(recorder.Store, recorder.Config) (claimcheck.Prices, bool) {
		return claimcheck.Prices{Judge: 13, JudgeKnown: true}, true
	}
	if got := auditMaxCost(e.store, cfg, 25, auditDefaultCredits, "file", false); got.total != 350 || got.total <= auditDefaultCredits {
		t.Fatalf("with 13: %d", got.total)
	}
}

// A price list that was read but names no per-claim minimum gives no judge price: the default 12 is used and the line
// says it was assumed, not "(price list)".
func TestAuditPricesFromAListWithNoMinimumSayAssumed(t *testing.T) {
	base := auditPrices{judge: auditJudgeDefaultPrice, observation: auditObservationDefault}
	got := base.fromList(claimcheck.Prices{Observation: 5, ObservationKnown: true}, true)
	if got.judge != 12 || !strings.Contains(got.judgeNote, "assumed") || strings.Contains(got.judgeNote, "(price list)") {
		t.Fatalf("no minimum: judge %d note %q, want 12 and an assumed note", got.judge, got.judgeNote)
	}
	if strings.Contains(got.judgeNote, "unreadable") {
		t.Fatalf("the list was read: note %q", got.judgeNote)
	}
	known := base.fromList(claimcheck.Prices{Judge: 12, JudgeKnown: true}, true)
	if known.judgeNote != " at the least (price list)" {
		t.Fatalf("known: note %q", known.judgeNote)
	}
}
