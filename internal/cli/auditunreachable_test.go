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

// awLive is a cited page the run did not save (a CSV served as a download, in the real run): the witness checks it with
// page.live, not match.text.
const awLive = "https://example.com/changelog"

func liveLines(ls []witnessLine, page string) []witnessLine {
	var out []witnessLine
	for _, l := range ls {
		if l.Page == page && l.Method == "page.live" {
			out = append(out, l)
		}
	}
	return out
}

// The real case: C-001 cites only an unsaved page, whose page.live comes back unreachable. The judgement is held with a
// page.live hint, and --resend unreachable sends the page.live again, then the judgement.
func TestAuditWitnessResendUnreachableSendsAnUnsavedPagesPageLiveAgain(t *testing.T) {
	f := &awFake{unreachable: map[string]bool{awLive: true}}
	e := awStart(t, f, true, true)
	write := func(name, body string) {
		if err := os.WriteFile(filepath.Join(e.run, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("prove.jsonl", `{"id":"C-001","evidence":"artefact","refs":[{"ref":"`+awLive+`#200","quote":"x"}],"note":"n"}
{"id":"C-002","evidence":"restated","refs":[],"note":"Only the page itself says so."}
{"id":"C-003","evidence":"none","refs":[],"note":"Nothing backs it."}
`)
	write("disprove.jsonl", `{"id":"C-001","contradiction":"no","confidence":"high","refs":[],"sides":[],"note":"n"}
{"id":"C-002","contradiction":"no","confidence":"high","refs":[],"sides":[],"note":"n"}
{"id":"C-003","contradiction":"no","confidence":"high","refs":[],"sides":[],"note":"n"}
`)
	e.witness(t) // exits 1: C-003 cites nothing; only C-001's lines matter here
	if ll := liveLines(e.lines(t), awLive); len(ll) != 1 || ll[0].Outcome != "CANNOT_WITNESS" || ll[0].Finding != "unreachable" {
		t.Fatalf("first step page.live lines %+v\n%s\n%s", ll, e.stdout.String(), e.stderr.String())
	}
	if jl := judgeLines(e.lines(t), "C-001"); len(jl) != 1 || jl[0].Outcome != "" {
		t.Fatalf("first step sent C-001 with nothing to send it with: %+v", jl)
	}
	f.unreachable = nil
	e.witnessWith(t, "--dry-run")
	out := e.stdout.String()
	for _, want := range []string{
		"held: C-001 judge.supports",
		"the witness could not fetch " + awLive + " (page.live unreachable); --resend unreachable observes it again",
	} {
		if !strings.Contains(out, want) {
			t.Fatalf("the plain dry run does not print %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "would send: C-001") {
		t.Fatalf("the plain dry run lists C-001 as sent:\n%s", out)
	}
	e.witnessWith(t, "--resend", "unreachable", "--dry-run")
	out = e.stdout.String()
	for _, want := range []string{"page.live (re-send: unreachable, attempt 1)", "would send: C-001 judge.supports"} {
		if !strings.Contains(out, want) {
			t.Fatalf("the --resend unreachable dry run does not print %q:\n%s", want, out)
		}
	}
	before := len(f.checksOf(""))
	e.witnessWith(t, "--resend", "unreachable") // exits 1 for C-003, as the first step did
	if got := strings.Join(methods(f.checksOf("")[before:]), " "); got != "page.live judge.supports" {
		t.Fatalf("sent %q, want the page.live again, then the judgement", got)
	}
	ls := e.lines(t)
	if ll := liveLines(ls, awLive); len(ll) != 2 || ll[0].Outcome != "SUPPORTED" || ll[0].Attempt != 1 ||
		ll[1].Finding != "unreachable" || ll[1].Superseded != resentUnreachable {
		t.Fatalf("page.live lines %+v", ll)
	}
	if jl := judgeLines(ls, "C-001"); len(jl) != 1 || jl[0].Outcome != "SUPPORTED" {
		t.Fatalf("C-001 lines %+v", jl)
	}
}

// Only unreachable is sent again: a page check that found something else with no observation (here timeout) is not, costs
// nothing, and gets no --resend unreachable hint.
func TestAuditWitnessResendUnreachableLeavesOtherFindingsAlone(t *testing.T) {
	f := &awFake{}
	e := awUnreachable(t, f)
	p := filepath.Join(e.run, "witness.jsonl")
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	s := strings.ReplaceAll(string(b), `"finding":"unreachable"`, `"finding":"timeout"`)
	if s == string(b) {
		t.Fatal("no unreachable finding to rewrite")
	}
	if err := os.WriteFile(p, []byte(s), 0o644); err != nil {
		t.Fatal(err)
	}
	f.unreachable = nil
	before := len(f.checksOf(""))
	e.witnessWith(t, "--resend", "unreachable", "--dry-run")
	out := e.stdout.String()
	if !strings.Contains(out, "page observations (match.text, page.live): 0 page(s)") {
		t.Fatalf("the dry run counts a timeout page as re-sent:\n%s", out)
	}
	for _, not := range []string{"re-send", "--resend unreachable observes it again"} {
		if strings.Contains(out, not) {
			t.Fatalf("the dry run prints %q for a timeout finding:\n%s", not, out)
		}
	}
	e.witnessWith(t, "--resend", "unreachable")
	if n := len(f.checksOf("")) - before; n != 0 {
		t.Fatalf("--resend unreachable sent %d call(s) for timeout findings: %v", n, methods(f.checksOf("")[before:]))
	}
}

// a held judgement that cites two lines of one unconfirmed page says why once for that page, not once per line (the real
// run's C-035 repeated the same sentence six times), and still says every other reason: a third ref, to an unsaved page
// whose page.live came back unreachable, keeps its own reason (trilix's M1, keep only the first reason, fails here)
func TestAuditWitnessHeldReasonNamesAnUnconfirmedPageOnce(t *testing.T) {
	f := &awFake{unreachable: map[string]bool{awIndex: true, awPricing: true, awLive: true}}
	e := awStart(t, f, true, true)
	awCitesOnlyOtherPages(t, e)
	if err := os.WriteFile(filepath.Join(e.run, "prove.jsonl"), []byte(`{"id":"C-001","evidence":"artefact","refs":[{"ref":"sources/example.com-pricing.html#L4","quote":"The team plan costs 10 dollars a month."},{"ref":"sources/example.com-pricing.html#L5","quote":"There is a free trial for 14 days."},{"ref":"`+awLive+`#200","quote":"x"}],"note":"n"}
{"id":"C-002","evidence":"restated","refs":[],"note":"Only the page itself says so."}
{"id":"C-003","evidence":"none","refs":[],"note":"Nothing backs it."}
`), 0o644); err != nil {
		t.Fatal(err)
	}
	e.witness(t) // the pages and the page.live of the changelog come back unreachable; nothing is judged
	if n := len(f.checksOf("judge.supports")); n != 0 {
		t.Fatalf("first step sent %d judgement(s)", n)
	}
	if code := e.witnessWith(t, "--dry-run"); code != 0 {
		t.Fatalf("exit %d\n%s\n%s", code, e.stdout.String(), e.stderr.String())
	}
	var held string
	for _, line := range strings.Split(e.stdout.String(), "\n") {
		if strings.HasPrefix(line, "held: C-001 judge.supports:") {
			held = line
		}
	}
	const why = "the saved copy of " + awPricing + " was not confirmed against the live page"
	const whyLive = "the witness has no observation of " + awLive
	if n := strings.Count(held, why); n != 1 {
		t.Fatalf("the held reason names the unconfirmed page %d time(s), want once:\n%s", n, held)
	}
	if n := strings.Count(held, whyLive); n != 1 {
		t.Fatalf("the held reason names the unobserved changelog %d time(s), want once:\n%s", n, held)
	}
	// the step itself writes the same reasons on the line
	e.witness(t)
	if jl := judgeLines(e.lines(t), "C-001"); len(jl) != 1 || strings.Count(jl[0].Note, why) != 1 || strings.Count(jl[0].Note, whyLive) != 1 {
		t.Fatalf("C-001 lines %+v", jl)
	}
}
