// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/OneDro1d/onedroid-indie/internal/claimcheck"
	"github.com/OneDro1d/onedroid-indie/internal/claimcheck/claimtest"
	"github.com/OneDro1d/onedroid-indie/internal/recorder"
)

// An answer in witness.jsonl counts for what its signed record says. The file is text: changed by hand, it changes neither
// the report nor what the next step takes for answered.
func TestAnAnswerChangedInTheRunIsReadFromItsSignedRecord(t *testing.T) {
	f := &awFake{silent: map[string]bool{"There is no free trial.": true}}
	e := awStart(t, f, true, true)
	e.step(t)
	first, _ := e.judge(t)
	if first.Outcome != "CANNOT_WITNESS" {
		t.Fatalf("%+v", first)
	}
	before, _ := e.reportOnly(t)
	e.edit(t, func(l *witnessLine) {
		if l.ClaimID == "C-003" && l.Method == "judge.supports" {
			l.Outcome, l.Finding, l.Statement, l.MethodVersion, l.ObservationIDs = "SUPPORTED", "judged-contradicted", "painted", "9.9.9", []string{"obs-painted"}
			l.Assertion = !l.Assertion
		}
	})
	if c3, _ := e.reportOnly(t); c3 != before || strings.Contains(c3, "painted") {
		t.Errorf("the report took the changed line:\n%s", c3)
	}
	if n := e.step(t); n != 0 {
		t.Errorf("%d judgements sent again for a record that is there", n)
	}
	if now, _ := e.judge(t); now.Outcome != "CANNOT_WITNESS" || now.Statement != first.Statement ||
		now.Assertion != first.Assertion || now.MethodVersion != first.MethodVersion || !slices.Equal(now.ObservationIDs, first.ObservationIDs) {
		t.Errorf("after the rerun: %+v", now)
	}
}

// A record that is gone, emptied, changed, another one or of an unknown witness is no answer: the report says so in its
// place, and the next step asks again.
func TestAnAnswerWithoutItsSignedRecordDoesNotCount(t *testing.T) {
	for name, c := range map[string]struct {
		spoil func(t *testing.T, e *awEnv, l witnessLine, path string)
		why   string
	}{
		"gone":    {func(t *testing.T, _ *awEnv, _ witnessLine, p string) { os.Remove(p) }, "no copy of its signed record"},
		"emptied": {func(t *testing.T, _ *awEnv, _ witnessLine, p string) { os.WriteFile(p, nil, 0o600) }, "keys are not known here"},
		"changed": {func(t *testing.T, _ *awEnv, _ witnessLine, p string) {
			var k map[string]any
			b, _ := os.ReadFile(p)
			json.Unmarshal(b, &k)
			k["disclosure"].(map[string]any)["body"].(map[string]any)["statement"] = "painted"
			b, _ = json.Marshal(k)
			os.WriteFile(p, b, 0o600)
		}, "not the ones that were signed"},
		"another claim's": {func(t *testing.T, e *awEnv, _ witnessLine, p string) {
			o := lineFor(e.lines(t), "C-001", "judge.supports", 0)
			b, err := os.ReadFile(filepath.Join(e.run, "records", o.RecordID+".json"))
			if err != nil {
				t.Fatal(err)
			}
			os.WriteFile(p, b, 0o600)
		}, "is another record"},
		"a link": {func(t *testing.T, _ *awEnv, _ witnessLine, p string) {
			to := p + ".elsewhere"
			os.Rename(p, to)
			if err := os.Symlink(to, p); err != nil {
				t.Skip(err)
			}
		}, "cannot be read"},
		"of a witness nobody took": {func(t *testing.T, _ *awEnv, _ witnessLine, _ string) {
			files, _ := filepath.Glob(filepath.Join(recorder.Home(), "claims-remote", "keys", "*.json"))
			for _, f := range files {
				os.Remove(f)
			}
		}, "keys are not known here"},
	} {
		t.Run(name, func(t *testing.T) {
			f := &awFake{}
			e := awStart(t, f, true, true)
			e.step(t)
			l, _ := e.judge(t)
			c.spoil(t, e, *l, filepath.Join(e.run, "records", l.RecordID+".json"))
			c3, totals := e.reportOnly(t)
			if !strings.Contains(c3, "| judge.supports | NOT COUNTED | ") || !strings.Contains(c3, c.why) || strings.Contains(c3, "the evidence contradicts") {
				t.Errorf("the report:\n%s", c3)
			}
			if !strings.Contains(totals, "NOT COUNTED ") || !strings.Contains(c3, l.Link) {
				t.Errorf("the totals and the link:\n%s\n%s", totals, c3)
			}
			if name == "of a witness nobody took" {
				return // the step then sends nothing at all
			}
			if n := e.step(t); n != 1 {
				t.Errorf("%d judgements sent again, want 1", n)
			}
			if c3, _ := e.reportOnly(t); strings.Contains(c3, "NOT COUNTED") {
				t.Errorf("after the rerun:\n%s", c3)
			}
		})
	}
}

// An answer about one claim, page or method put under another is not taken for it.
func TestAnAnswerCannotBeMovedToAnotherQuestion(t *testing.T) {
	f := &awFake{}
	e := awStart(t, f, true, true)
	e.step(t)
	yes := lineFor(e.lines(t), "C-001", "judge.supports", 0)
	pages := []witnessLine{}
	for _, l := range e.lines(t) {
		if l.Method == "match.text" {
			pages = append(pages, l)
		}
	}
	if len(pages) != 2 {
		t.Fatalf("%+v", pages)
	}
	e.edit(t, func(l *witnessLine) {
		switch {
		case l.ClaimID == "C-003" && l.Method == "judge.supports": // C-001's yes, with no words of its own
			l.Outcome, l.Finding, l.Statement, l.RecordID, l.Link, l.Text, l.Evidence, l.Assertion = yes.Outcome, yes.Finding, yes.Statement, yes.RecordID, yes.Link, "", "", false
		case l.ClaimID == "C-003": // ... and under another method
			l.RecordID = yes.RecordID
		case l.Method == "match.text" && l.Page == pages[1].Page:
			l.RecordID = pages[0].RecordID
		}
	})
	c3, _ := e.reportOnly(t)
	if strings.Contains(c3, "| judge.supports | SUPPORTED |") || !strings.Contains(c3, notAskedYet) || !strings.Contains(c3, `its signed record is of a "judge.supports" check`) {
		t.Errorf("%s", c3)
	}
	if md := readFile(t, filepath.Join(e.run, "audit-report.md")); !strings.Contains(md, "| "+pages[1].Page+" | NOT COUNTED | its signed record is about another page") {
		t.Errorf("%s", md)
	}
}

// A page is asked whether it is as saved, or live. The signed yes to the opposite question is not shown as that.
func TestAPageRowDoesNotTakeTheAnswerToTheOppositeQuestion(t *testing.T) {
	f := &awFake{}
	e := awStart(t, f, true, true)
	e.step(t)
	var page witnessLine
	for _, l := range e.lines(t) {
		if l.Method == "match.text" {
			page = l
		}
	}
	c, err := claimcheck.New(claimcheck.Options{URL: e.srv.URL + "/mcp", Key: awKey, Home: t.TempDir(), Keys: witnessKeys(e.store, e.srv.URL)})
	if err != nil {
		t.Fatal(err)
	}
	r, err := c.Check(context.Background(), claimcheck.Claim{Method: "match.text", MethodMajor: 1, Params: map[string]any{}, Assertion: false,
		Evidence: []claimcheck.Evidence{{Slot: "submitted", Bytes: []byte("other text")}, {Slot: "page", Kind: claimcheck.KindURL, URL: page.Page}}})
	if err != nil {
		t.Fatal(err)
	}
	if err := (&witnessSession{r: &auditRunData{dir: e.run}}).saveRecord(r); err != nil {
		t.Fatal(err)
	}
	e.edit(t, func(l *witnessLine) {
		if l.Page == page.Page {
			l.Outcome, l.RecordID = r.Outcome, r.RecordID
		}
	})
	e.reportOnly(t)
	if md := readFile(t, filepath.Join(e.run, "audit-report.md")); !strings.Contains(md, "| "+page.Page+" | NOT COUNTED | its signed record answers the opposite question") {
		t.Errorf("%s", md)
	}
}

// The witness changed its key twice since this list. One call finds it out, the rest is not sent, and a rerun pays for nothing;
// what the call cost stays in the sums, also after the answers came.
func TestAnAuditStopsWhenNoAnswerCanCount(t *testing.T) {
	f := &awFake{signs: 3, list: claimtest.Lists(3)}
	e := awStart(t, f, true, true)
	f.pageCredits = 5
	if code := e.witness(t); code != 1 || f.checks != 1 {
		t.Fatalf("exit %d after %d checks\n%s", code, f.checks, e.stdout.String())
	}
	if o := e.stdout.String(); !strings.Contains(o, "(the call was paid for)") || !strings.Contains(o, "not sent: "+noAnswerCounts) ||
		!strings.Contains(o, "5 credits in all so far (checks, keeps and shares; 5 of them for answers that do not count here)") {
		t.Errorf("%s", o)
	}
	if code := e.witness(t); code != 1 || f.checks != 1 || !strings.Contains(e.stdout.String(), "5 credits in all") {
		t.Errorf("a rerun: exit %d after %d checks\n%s", code, f.checks, e.stdout.String())
	}
	if _, totals := e.reportOnly(t); !strings.Contains(totals, "credits spent: 5 (") || !strings.Contains(totals, ", answers that did not count 5)") {
		t.Errorf("%s", totals)
	}
	// a person takes the new list: everything is asked, and what was lost is still counted
	if err := saveWitnessKeys(e.store, e.srv.URL, claimtest.Lists(3)); err != nil {
		t.Fatal(err)
	}
	code, sum := e.witness(t), 0
	for _, l := range e.lines(t) {
		sum += l.Credits
	}
	if want := fmt.Sprintf("%d credits in all so far (checks, keeps and shares; 5 of them", sum+5); code != 0 || !strings.Contains(e.stdout.String(), want) {
		t.Errorf("exit %d, want %q in\n%s", code, want, e.stdout.String())
	}
}

// The witness changed its key twice. Each list was checked by the one before it, and after a restart both still count.
func TestTheKeptKeyListsCountAfterTwoChanges(t *testing.T) {
	t.Setenv("VALOR_HOME", filepath.Join(t.TempDir(), "valor"))
	s, addr := recorder.Store{Dir: recorder.Home()}, "http://127.0.0.1:9/mcp"
	if err := saveWitnessKeys(s, addr, claimtest.Lists(1)); err != nil {
		t.Fatal(err)
	}
	for n := 2; n <= 3; n++ {
		if err := addWitnessKeys(s, addr, claimtest.Lists(n)); err != nil {
			t.Fatal(err)
		}
		if l := witnessKeys(s, addr); l == nil || l.Seq != n || len(l.Keys) != n {
			t.Fatalf("after change %d: %+v", n-1, l)
		}
	}
	// from the list a program holds (OneDroid's own witnesses) the newest alone would not count: every one in between is kept
	own, err := claimcheck.ReadKeyList(claimtest.Lists(1), nil)
	if err != nil {
		t.Fatal(err)
	}
	if l := readWitnessChain(witnessKeysPath(s, addr), own); l.Seq != 3 {
		t.Errorf("from the first list: list %d, want 3", l.Seq)
	}
	// a list in between that does not count ends the reading, and one that is older is passed over
	for name, c := range map[string]struct {
		lists []int
		seq   int
	}{"a gap": {[]int{1, 3}, 1}, "a gap, and then the one that was missing": {[]int{1, 3, 2}, 1}, "an older one": {[]int{2, 1, 3}, 3}} {
		k := keyChain{}
		for _, n := range c.lists {
			k.Lists = append(k.Lists, claimtest.Lists(n))
		}
		if err := writeKeyChain(s, addr, k); err != nil {
			t.Fatal(err)
		}
		if l := witnessKeys(s, addr); l == nil || l.Seq != c.seq {
			t.Errorf("%s: %+v, want list %d", name, l, c.seq)
		}
	}
}

// A private witness cannot be taken under the name of one of OneDroid's: its records would pass for theirs in a report.
func TestAPrivateWitnessCannotTakeOneDroidsName(t *testing.T) {
	t.Setenv("VALOR_HOME", filepath.Join(t.TempDir(), "valor"))
	atTerminal(t, true)
	p := claimtest.Predicate(1)
	p["witness"] = "witness:onedroid"
	file := filepath.Join(t.TempDir(), "list.json")
	if err := os.WriteFile(file, claimtest.SealList(p, 1), 0o600); err != nil {
		t.Fatal(err)
	}
	code, out, errs := rcRun(t, "y\n", "url", "http://127.0.0.1:9/mcp", "--keys", file)
	if code != 1 || !strings.Contains(errs, "the name of one of OneDroid's own") || strings.Contains(out, "Take this key?") {
		t.Errorf("%d %s %s", code, out, errs)
	}
	// put there by hand it counts for nothing either
	s := recorder.Store{Dir: recorder.Home()}
	if err := saveWitnessKeys(s, "http://127.0.0.1:9/mcp", claimtest.SealList(p, 1)); err != nil {
		t.Fatal(err)
	}
	if n := len(knownWitnesses(s)); n != 2 {
		t.Errorf("%d witnesses known, want OneDroid's two", n)
	}
}

// The agent's key is looked up at the witness with the user's key: not at one whose signing key nobody took.
func TestTheAgentKeyIsNotLookedUpAtAnUnknownWitness(t *testing.T) {
	f := &rcFake{reply: rcSupported}
	_, _, srv := rcStart(t, f, nil, "show")
	if code, _, errs := rcRun(t, "", "agent-key", "init"); code != 0 {
		t.Fatal(errs)
	}
	s := recorder.Store{Dir: recorder.Home()}
	if err := os.Remove(witnessKeysPath(s, srv.URL)); err != nil {
		t.Fatal(err)
	}
	code, out, errs := rcRun(t, "", "agent-key")
	if code != 0 || len(f.rpcs) != 0 || !strings.Contains(out, "is not known here") || !strings.Contains(out, "claims remote url "+srv.URL) {
		t.Errorf("asked %v: %d %s %s", f.rpcs, code, out, errs)
	}
	if fileExists(agentCachePath(s)) {
		t.Error("that nobody was asked was kept as an answer")
	}
}
