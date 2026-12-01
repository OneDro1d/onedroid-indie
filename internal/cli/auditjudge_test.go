// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// setVerdicts writes RUN/verdicts.jsonl: one row per claim of the fixture, each given as the JSON after its id.
func (e *awEnv) setVerdicts(t *testing.T, c1, c2, c3 string) {
	t.Helper()
	s := ""
	for i, r := range []string{c1, c2, c3} {
		s += fmt.Sprintf(`{"id":"C-00%d",%s}`+"\n", i+1, r)
	}
	if err := os.WriteFile(filepath.Join(e.run, "verdicts.jsonl"), []byte(s), 0o644); err != nil {
		t.Fatal(err)
	}
}

const (
	ajEvidenced    = `"verdict":"EVIDENCED","low_confidence":false,"withdrawn":false,"ruled":false,"to_judge":true`
	ajNoEvidence   = `"verdict":"NO EVIDENCE PUBLISHED","low_confidence":false,"withdrawn":false,"ruled":false,"to_judge":false`
	ajContradicted = `"verdict":"CONTRADICTED","low_confidence":false,"withdrawn":false,"ruled":false,"to_judge":true`
	ajLow          = `"verdict":"CONTRADICTED","low_confidence":true,"withdrawn":false,"ruled":false`
	ajPartial      = `"verdict":"EVIDENCED","partial":true,"low_confidence":false,"withdrawn":false,"ruled":false`
)

// judged is the claims the fake witness was asked to judge, by the words it was sent.
func (e *awEnv) judged() string {
	ids := map[string]string{"We ship every Friday.": "C-001", "There is no free trial.": "C-003"}
	var out []string
	for _, c := range e.f.checksOf("judge.supports") {
		id := ids[c.Statement]
		if id == "" {
			id = "C-002"
		}
		out = append(out, fmt.Sprintf("%s %v", id, c.Assertion))
	}
	return strings.Join(out, ", ")
}

func TestAuditWitnessToJudgeDecidesWhichClaimsAreJudged(t *testing.T) {
	const lowWhy, partWhy, otherWhy = "a low-confidence contradiction", "a partly proven claim", "verdicts.jsonl does not say"
	for _, tc := range []struct {
		name, c1, c2, c3 string
		judged           string
		live             int
		why              map[string]string
	}{
		{"both are for the judge", ajEvidenced, ajNoEvidence, ajContradicted, "C-001 true, C-003 false", 1, nil},
		{"a low contradiction is not", ajEvidenced, ajNoEvidence, ajLow + `,"to_judge":false`, "C-001 true", 1, map[string]string{"C-003": lowWhy}},
		{"a low contradiction a person ruled on is", ajEvidenced, ajNoEvidence,
			`"verdict":"CONTRADICTED","low_confidence":true,"withdrawn":false,"ruled":true,"to_judge":true`, "C-001 true, C-003 false", 1, nil},
		{"a partly proven claim is not, and the page only it cites is not fetched", ajPartial + `,"to_judge":false`, ajNoEvidence, ajContradicted,
			"C-003 false", 0, map[string]string{"C-001": partWhy}},
		{"a run from before to_judge is sent as it was", ajEvidenced[:strings.Index(ajEvidenced, `,"to_judge"`)], `"verdict":"NO EVIDENCE PUBLISHED"`, ajLow,
			"C-001 true, C-003 false", 1, nil},
		{"null is not a yes", ajEvidenced, ajNoEvidence, ajLow + `,"to_judge":null`, "C-001 true", 1, map[string]string{"C-003": lowWhy}},
		{"nor is a string", ajEvidenced, ajNoEvidence, `"verdict":"CONTRADICTED","to_judge":"true"`, "C-001 true", 1, map[string]string{"C-003": otherWhy}},
		{"nor a number", `"verdict":"EVIDENCED","to_judge":1`, ajNoEvidence, ajContradicted, "C-003 false", 0, map[string]string{"C-001": otherWhy}},
		{"a wrong true cannot send a claim with no evidence", ajEvidenced, `"verdict":"NO EVIDENCE PUBLISHED","to_judge":true`, ajContradicted,
			"C-001 true, C-003 false", 1, map[string]string{"C-002": "no evidence published"}},
		{"nor one with private evidence", ajEvidenced, `"verdict":"EVIDENCE PRIVATE","to_judge":true`, ajContradicted,
			"C-001 true, C-003 false", 1, map[string]string{"C-002": "its verdict is EVIDENCE PRIVATE"}},
		{"nor a withdrawn one", ajEvidenced, ajNoEvidence, `"verdict":"CONTRADICTED","withdrawn":true,"to_judge":true`,
			"C-001 true", 1, map[string]string{"C-003": "the claim is withdrawn"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := &awFake{}
			e := awStart(t, f, true, true)
			e.setVerdicts(t, tc.c1, tc.c2, tc.c3)
			if code := e.witness(t); code != 0 {
				t.Fatalf("exit %d\n%s%s", code, e.stdout.String(), e.stderr.String())
			}
			if got := e.judged(); got != tc.judged {
				t.Fatalf("judged: %s; want %s", got, tc.judged)
			}
			if n := len(f.checksOf("page.live")); n != tc.live {
				t.Fatalf("%d page.live calls, want %d", n, tc.live)
			}
			quotes := 4
			if strings.Contains(tc.c3, `"withdrawn":true`) {
				quotes = 3
			}
			if n := len(f.checksOf("quote.in-source")); n != quotes {
				t.Fatalf("%d quote checks, want %d: a claim's words are looked for whether or not it is judged", n, quotes)
			}
			if want := fmt.Sprintf("%d judged claim(s) x", strings.Count(tc.judged, "C-")); !strings.Contains(e.stdout.String(), want) {
				t.Fatalf("the estimate does not say %q:\n%s", want, e.stdout.String())
			}
			for id, why := range tc.why {
				l := lineFor(e.lines(t), id, "judge.supports", 0)
				if l == nil || l.Outcome != "" || !strings.HasPrefix(l.Note, "not sent: "+why) {
					t.Fatalf("%s's judge line: %+v; want the reason %q", id, l, why)
				}
				if strings.Contains(l.Note, "to the witness") {
					t.Fatalf("%s's reason says the claim does not go to the witness, but its words do: %s", id, l.Note)
				}
			}
		})
	}
}

// A run judged before its verdicts changed: the rerun sends nothing, and every answer that exists stays in witness.jsonl,
// also one whose record has no copy here or was not kept (a rerun sends those again only for a claim that is judged).
func TestAuditWitnessAClaimNoLongerJudgedKeepsItsAnswers(t *testing.T) {
	for _, state := range []string{"copied", "no copy", "not kept"} {
		t.Run(state, func(t *testing.T) {
			f := &awFake{}
			e := awStart(t, f, true, true)
			e.setVerdicts(t, ajEvidenced, ajNoEvidence, ajContradicted)
			if code := e.witness(t); code != 0 {
				t.Fatalf("exit %d", code)
			}
			p := filepath.Join(e.run, "witness.jsonl")
			switch state {
			case "no copy":
				for _, l := range e.lines(t) {
					if l.Method == "judge.supports" && l.answered() || l.Method == "page.live" {
						if err := os.Remove(filepath.Join(e.run, "records", l.RecordID+".json")); err != nil {
							t.Fatal(err)
						}
					}
				}
			case "not kept":
				var out []string
				for _, row := range strings.Split(strings.TrimSpace(readFile(t, p)), "\n") {
					if strings.Contains(row, `"outcome":"`) && !strings.Contains(row, `"outcome":""`) && strings.Contains(row, `"method":"judge.supports"`) {
						row = strings.Replace(row, `"note":""`, `"note":"answered, not kept: HTTP 429"`, 1)
					}
					out = append(out, row)
				}
				if err := os.WriteFile(p, []byte(strings.Join(out, "\n")+"\n"), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			byKey := func() map[string]witnessLine {
				m := map[string]witnessLine{}
				for _, l := range e.lines(t) {
					if _, dup := m[l.key()]; dup {
						t.Fatalf("two lines for %s", l.key())
					}
					m[l.key()] = l
				}
				return m
			}
			before, calls := byKey(), len(f.tools())
			e.setVerdicts(t, ajPartial+`,"to_judge":false`, ajNoEvidence, ajLow+`,"to_judge":false`)
			if code := e.witness(t); code != 0 {
				t.Fatalf("rerun: exit %d\n%s", code, e.stdout.String())
			}
			for _, tool := range f.tools()[calls:] {
				if strings.HasPrefix(tool, "claim_") {
					t.Fatalf("the rerun called %s; nothing is owed", tool)
				}
			}
			if after := byKey(); !reflect.DeepEqual(before, after) {
				t.Fatalf("the rerun changed the answers\nbefore: %+v\nafter:  %+v", before, after)
			}
			if code := run([]string{"audit", "report", e.run}, strings.NewReader(""), &e.stdout, &e.stderr); code != 0 {
				t.Fatalf("report: exit %d %s", code, e.stderr.String())
			}
			md := readFile(t, filepath.Join(e.run, "audit-report.md"))
			for k, l := range before {
				if l.answered() && l.Link != "" && !strings.Contains(md, l.Link) {
					t.Fatalf("the report hides the record of %s", k)
				}
			}
		})
	}
}

// Only an answered page.live is carried: a line that was never answered is no record, and any other method's line belongs to
// the claim or page that plans it, so one from a claim that is gone does not come back.
func TestAuditWitnessCarriesNothingButAnsweredPageObservations(t *testing.T) {
	f := &awFake{}
	e := awStart(t, f, true, true)
	e.setVerdicts(t, ajPartial+`,"to_judge":false`, ajNoEvidence, ajLow+`,"to_judge":false`)
	stale := `{"page":"https://example.com/changelog","method":"page.live","assertion":true,"outcome":"","note":"not answered: HTTP 500"}` + "\n" +
		`{"claim_id":"C-099","method":"judge.supports","assertion":true,"outcome":"SUPPORTED","record_id":"` + awID("stale") + `"}` + "\n"
	if err := os.WriteFile(filepath.Join(e.run, "witness.jsonl"), []byte(stale), 0o600); err != nil {
		t.Fatal(err)
	}
	if code := e.witness(t); code != 0 {
		t.Fatalf("exit %d\n%s%s", code, e.stdout.String(), e.stderr.String())
	}
	for _, l := range e.lines(t) {
		if l.Method == "page.live" || l.ClaimID == "C-099" {
			t.Fatalf("carried into the new file: %+v", l)
		}
	}
}

func TestAuditReportNeverShowsAWeakVerdictAsAPlainOne(t *testing.T) {
	for _, tc := range []struct{ row, want string }{
		{ajEvidenced, "EVIDENCED"},
		{ajContradicted, "CONTRADICTED"},
		{ajLow + `,"to_judge":false`, "CONTRADICTED (low confidence)"},
		{ajLow, "CONTRADICTED (low confidence)"}, // a run from before to_judge: it was sent, and is still low confidence
		{ajPartial + `,"to_judge":false`, "EVIDENCED (partly proven)"},
		{`"verdict":"CONTRADICTED","low_confidence":true,"ruled":true,"to_judge":true`, "CONTRADICTED"},
		{`"verdict":"EVIDENCED","partial":true,"ruled":true,"to_judge":true`, "EVIDENCED"},
		{`"verdict":"CONTRADICTED","low_confidence":true,"withdrawn":true,"to_judge":false`, "CONTRADICTED (withdrawn)"},
		{`"verdict":"NO EVIDENCE PUBLISHED","partial":true,"to_judge":false`, "NO EVIDENCE PUBLISHED"},
		{`"verdict":"NO EVIDENCE PUBLISHED","low_confidence":true,"to_judge":false`, "NO EVIDENCE PUBLISHED"},
	} {
		f := &awFake{}
		e := awStart(t, f, true, true)
		e.setVerdicts(t, ajEvidenced, ajNoEvidence, tc.row)
		e.witness(t)
		if code := run([]string{"audit", "report", e.run}, strings.NewReader(""), &e.stdout, &e.stderr); code != 0 {
			t.Fatalf("report: exit %d %s", code, e.stderr.String())
		}
		md := readFile(t, filepath.Join(e.run, "audit-report.md"))
		_, c3, _ := strings.Cut(md, "### C-003")
		if c3, _, _ = strings.Cut(c3, "### "); !strings.Contains(c3, "\n- argus verdict: "+tc.want+"\n") {
			t.Errorf("%s: C-003 is not shown as %q:\n%s", tc.row, tc.want, c3)
		}
		totals := ""
		for _, l := range strings.Split(md, "\n") {
			if strings.HasPrefix(l, "- argus verdicts: ") {
				totals = l + ","
			}
		}
		if !strings.Contains(totals, tc.want+" ") {
			t.Errorf("%s: the totals do not count %q: %s", tc.row, tc.want, totals)
		}
	}
}
