// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// `onedroid audit witness RUN --resend unreachable`, and judgements held when nothing they cite can be sent: the shape of a
// real run (claims-verification, 11 Dec 2026) whose two CSV pages came back CANNOT_WITNESS unreachable, so that the
// judgements citing only them were listed as "would send" and counted in the estimate although they could not go.

const (
	awIndex   = "https://example.com/"
	awPricing = "https://example.com/pricing"
)

// awCitesOnlyOtherPages makes each judged claim cite only a saved page that is not its own: C-001 (on the index page) the
// pricing page, C-003 (on the pricing page) the index page. Neither has anything to be sent with unless the witness
// observed the page it cites.
func awCitesOnlyOtherPages(t *testing.T, e *awEnv) {
	t.Helper()
	write := func(name, body string) {
		if err := os.WriteFile(filepath.Join(e.run, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("prove.jsonl", `{"id":"C-001","evidence":"artefact","refs":[{"ref":"sources/example.com-pricing.html#L3","quote":"There is a free trial for 14 days."}],"note":"n"}
{"id":"C-002","evidence":"restated","refs":[],"note":"Only the page itself says so."}
{"id":"C-003","evidence":"none","refs":[],"note":"Nothing backs it."}
`)
	write("disprove.jsonl", `{"id":"C-001","contradiction":"no","confidence":"high","refs":[],"sides":[],"note":"n"}
{"id":"C-002","contradiction":"no","confidence":"high","refs":[],"sides":[],"note":"n"}
{"id":"C-003","contradiction":"yes","confidence":"high","refs":[{"ref":"sources/example.com-index.html#L5","quote":"free of charge"}],"sides":[],"note":"n"}
`)
}

// pageLines are the match.text lines of a page in witness.jsonl, in file order.
func pageLines(ls []witnessLine, page string) []witnessLine {
	var out []witnessLine
	for _, l := range ls {
		if l.Page == page && l.Method == "match.text" {
			out = append(out, l)
		}
	}
	return out
}

// awUnreachable is a first witness step on which both saved pages were unreachable: their match.text lines are
// CANNOT_WITNESS unreachable, and neither judgement was sent.
func awUnreachable(t *testing.T, f *awFake) *awEnv {
	t.Helper()
	f.unreachable = map[string]bool{awIndex: true, awPricing: true}
	e := awStart(t, f, true, true)
	awCitesOnlyOtherPages(t, e)
	e.witness(t)
	ls := e.lines(t)
	for _, p := range []string{awIndex, awPricing} {
		if pl := pageLines(ls, p); len(pl) != 1 || pl[0].Outcome != "CANNOT_WITNESS" || pl[0].Finding != "unreachable" {
			t.Fatalf("first step: %s lines %+v\n%s\n%s", p, pl, e.stdout.String(), e.stderr.String())
		}
	}
	if n := len(f.checksOf("judge.supports")); n != 0 {
		t.Fatalf("first step sent %d judgement(s) with no observation to send them with", n)
	}
	return e
}

func TestAuditWitnessHoldsJudgementsWhosePagesAreUnreachableWithoutTheFlag(t *testing.T) {
	f := &awFake{}
	e := awUnreachable(t, f)
	f.unreachable = nil // the witness could fetch them now, but nothing asks it to
	calls := len(f.calls)
	if code := e.witnessWith(t, "--dry-run"); code != 0 {
		t.Fatalf("exit %d\n%s\n%s", code, e.stdout.String(), e.stderr.String())
	}
	out := e.stdout.String()
	for _, want := range []string{
		"estimate: 0 quote check(s) x 1 + 0 judged claim(s) x 12",
		"page observations (match.text, page.live): 0 page(s)",
		"2 judged claim(s) held, not counted",
		"held: C-001 judge.supports: no cited place could be sent as evidence",
		"held: C-003 judge.supports: no cited place could be sent as evidence",
		"the witness could not fetch " + awPricing + " (match.text unreachable); --resend unreachable observes it again",
		"the witness could not fetch " + awIndex + " (match.text unreachable); --resend unreachable observes it again",
	} {
		if !strings.Contains(out, want) {
			t.Fatalf("the dry run does not print %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "would send:") {
		t.Fatalf("the dry run lists a call that cannot go:\n%s", out)
	}
	// the step itself agrees: nothing is sent, and each judgement says why and how to observe its page again
	e.witness(t)
	if n := len(f.calls) - calls; n != 0 {
		t.Fatalf("%d call(s) sent without --resend unreachable: %v", n, f.tools()[calls:])
	}
	for _, id := range []string{"C-001", "C-003"} {
		ls := judgeLines(e.lines(t), id)
		if len(ls) != 1 || ls[0].Outcome != "" || !strings.Contains(ls[0].Note, "--resend unreachable observes it again") {
			t.Fatalf("%s lines %+v", id, ls)
		}
	}
}

func TestAuditWitnessResendUnreachableObservesThePagesAgainThenSendsTheJudgements(t *testing.T) {
	f := &awFake{}
	e := awUnreachable(t, f)
	firstKeys := map[string]bool{}
	for _, c := range f.checksOf("match.text") {
		firstKeys[keyOf(c)] = true
	}
	f.unreachable = nil // the witness's fetcher reads the pages now
	if code := e.witnessWith(t, "--resend", "unreachable", "--dry-run"); code != 0 {
		t.Fatalf("exit %d\n%s\n%s", code, e.stdout.String(), e.stderr.String())
	}
	out := e.stdout.String()
	for _, want := range []string{
		"estimate: 0 quote check(s) x 1 + 2 judged claim(s) x 12",
		"page observations (match.text, page.live): 2 page(s)",
		"(re-send: unreachable, attempt 1)",
		"would send: C-001 judge.supports",
		"would send: C-003 judge.supports",
	} {
		if !strings.Contains(out, want) {
			t.Fatalf("the dry run does not print %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "held:") {
		t.Fatalf("held lines with --resend unreachable:\n%s", out)
	}
	before := len(f.checksOf(""))
	e.witness(t)
	if n := len(f.checksOf("")) - before; n != 0 {
		t.Fatalf("a plain step sent %d call(s)", n)
	}
	gets := f.methodGets
	if code := e.witnessWith(t, "--resend", "unreachable"); code != 0 {
		t.Fatalf("exit %d\n%s\n%s", code, e.stdout.String(), e.stderr.String())
	}
	if f.methodGets != gets {
		t.Fatalf("--resend unreachable alone read the method list: no judge.supports version decides a page check's re-send")
	}
	sent := f.checksOf("")[before:]
	var got []string
	for _, c := range sent {
		got = append(got, c.Method)
		if c.Method == "match.text" && (firstKeys[keyOf(c)] || keyOf(c) == "") {
			t.Fatalf("the re-sent page check carries a first send's idempotency key: the witness would replay unreachable")
		}
	}
	if strings.Join(got, " ") != "match.text match.text judge.supports judge.supports" {
		t.Fatalf("sent %v, want the two pages, then the two judgements", got)
	}
	ls := e.lines(t)
	for _, p := range []string{awIndex, awPricing} {
		pl := pageLines(ls, p)
		if len(pl) != 2 || pl[0].Outcome != "SUPPORTED" || pl[0].Attempt != 1 || len(pl[0].ObservationIDs) != 1 ||
			pl[1].Finding != "unreachable" || pl[1].Superseded != resentUnreachable {
			t.Fatalf("%s lines %+v", p, pl)
		}
	}
	for _, id := range []string{"C-001", "C-003"} {
		if jl := judgeLines(ls, id); len(jl) != 1 || jl[0].Outcome != "SUPPORTED" {
			t.Fatalf("%s lines %+v", id, jl)
		}
	}
}

func TestAuditWitnessAPageUnreachableAgainKeepsItsJudgementsHeld(t *testing.T) {
	f := &awFake{}
	e := awUnreachable(t, f) // and the pages stay unreachable
	before := len(f.checksOf(""))
	e.witnessWith(t, "--resend", "unreachable")
	sent := f.checksOf("")[before:]
	if len(sent) != 2 || sent[0].Method != "match.text" || sent[1].Method != "match.text" {
		t.Fatalf("sent %v, want only the two page checks", methods(sent))
	}
	ls := e.lines(t)
	for _, p := range []string{awIndex, awPricing} {
		if pl := pageLines(ls, p); len(pl) == 0 || pl[0].Finding != "unreachable" {
			t.Fatalf("%s lines %+v", p, pl)
		}
	}
	for _, id := range []string{"C-001", "C-003"} {
		jl := judgeLines(ls, id)
		if len(jl) != 1 || jl[0].Outcome != "" || !strings.Contains(jl[0].Note, "--resend unreachable observes it again") {
			t.Fatalf("%s lines %+v", id, jl)
		}
	}
}

func TestAuditWitnessResendPageNotLoadedLeavesUnreachablePagesAlone(t *testing.T) {
	f := &awFake{}
	e := awUnreachable(t, f)
	f.unreachable = nil
	before := len(f.checksOf(""))
	e.witnessWith(t, "--resend", "page-not-loaded")
	if n := len(f.checksOf("")) - before; n != 0 {
		t.Fatalf("--resend page-not-loaded sent %d call(s); an unreachable page check is not its to send again", n)
	}
	for _, p := range []string{awIndex, awPricing} {
		if pl := pageLines(e.lines(t), p); len(pl) != 1 || pl[0].Finding != "unreachable" || pl[0].Attempt != 0 {
			t.Fatalf("%s lines %+v", p, pl)
		}
	}
}

func TestAuditWitnessTakesBothResendValuesTogether(t *testing.T) {
	f := &awFake{}
	e := awUnreachable(t, f)
	f.unreachable = nil
	if code := e.witnessWith(t, "--resend", "page-not-loaded", "--resend=unreachable", "--dry-run"); code != 0 {
		t.Fatalf("exit %d\n%s\n%s", code, e.stdout.String(), e.stderr.String())
	}
	if out := e.stdout.String(); !strings.Contains(out, "2 page(s)") || !strings.Contains(out, "would send: C-001 judge.supports") {
		t.Fatalf("both values: %s", out)
	}
}
