// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const (
	awRefDay  = `{"ref":"sources/example.com-index.html#L2","quote":"We ship every Friday."}`
	awRefLog  = `{"ref":"repo/CHANGELOG.md#L2-3","quote":"Friday 2026-11-27: release 1.4."}`
	awSplitC1 = `{"id":"C-001","action":"split","facts":[{"fact":"We ship.","refs":[` + awRefLog + `]},{"fact":"We ship on Fridays.","refs":[` + awRefLog + `]}],"refs":[],"wording":null,"note":"Two parts.","missing":"every Friday","at":"2026-12-02T12:00:00Z"}`
)

func writeAskback(t *testing.T, run, name, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Join(run, "askback"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(run, "askback", name), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

// D104 A: a claim its author split into facts is judged fact by fact; a fact is not the page's words, so it gets no quote
// check, and the claim as written is still judged too.
func TestASplitClaimIsJudgedFactByFact(t *testing.T) {
	f := &awFake{}
	e := awStart(t, f, true, true)
	writeAskback(t, e.run, "revised.jsonl", awSplitC1+"\n")
	if code := e.witness(t); code != 0 {
		t.Fatalf("witness exit %d\n%s\n%s", code, e.stdout.String(), e.stderr.String())
	}
	judged := map[string]string{}
	for _, c := range f.checksOf("judge.supports") {
		judged[c.Statement] = c.Statement
	}
	for _, words := range []string{"We ship every Friday.", "We ship.", "We ship on Fridays."} {
		if _, ok := judged[words]; !ok {
			t.Errorf("%q was not judged; judged: %v", words, judged)
		}
	}
	for _, c := range f.checksOf("quote.in-source") {
		if c.Quote == "We ship." || c.Quote == "We ship on Fridays." {
			t.Errorf("a fact's words were looked for on the page: %q", c.Quote)
		}
	}
	ids := map[string]bool{}
	for _, l := range e.lines(t) {
		if l.Method == "judge.supports" && l.answered() {
			ids[l.ClaimID] = true
		}
	}
	for _, id := range []string{"C-001", "C-001.1", "C-001.2"} {
		if !ids[id] {
			t.Errorf("witness.jsonl has no answered judgement for %s: %v", id, ids)
		}
	}
	rows := readFile(t, filepath.Join(e.run, "onedroid-claims.jsonl"))
	if strings.Contains(rows, "C-001.1") {
		t.Errorf("a fact went into the claim rows as the page's words:\n%s", rows)
	}
}

// Evidence an author adds joins the claim's references, so the claim is judged again with it.
func TestAddedEvidenceAsksTheClaimAgain(t *testing.T) {
	f := &awFake{byEvidence: true}
	e := awStart(t, f, true, true)
	if code := e.witness(t); code != 0 {
		t.Fatalf("witness exit %d\n%s", code, e.stderr.String())
	}
	before := len(f.checksOf("judge.supports"))
	writeAskback(t, e.run, "revised.jsonl", `{"id":"C-001","action":"evidence","facts":[],"refs":[`+awRefDay+`,{"ref":"repo/CHANGELOG.md#L1","quote":"# Changelog"}],"wording":null,"note":"Line 1.","missing":"x","at":"t"}`+"\n")
	if code := e.witness(t); code != 0 {
		t.Fatalf("witness exit %d\n%s", code, e.stderr.String())
	}
	if after := len(f.checksOf("judge.supports")); after != before+1 {
		t.Fatalf("judge.supports calls: %d before, %d after; want one more for C-001", before, after)
	}
	last := f.checksOf("judge.supports")[before]
	if last.Statement != "We ship every Friday." {
		t.Errorf("the claim asked again is %q", last.Statement)
	}
}

// awRepoRefs writes repo/<name>.md for each name, gives C-001 the refs of the first earlier of them as its prove refs, and
// returns every name's ref.
func awRepoRefs(t *testing.T, e *awEnv, names []string, earlier int) []string {
	t.Helper()
	var refs []string
	for _, name := range names {
		if err := os.WriteFile(filepath.Join(e.run, "repo", name+".md"), []byte("file "+name+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		refs = append(refs, `{"ref":"repo/`+name+`.md#L1","quote":"file `+name+`"}`)
	}
	prove := `{"id":"C-001","evidence":"artefact","refs":[` + strings.Join(refs[:earlier], ",") + `],"note":"The files."}` + "\n" +
		`{"id":"C-002","evidence":"restated","refs":[],"note":"Only the page itself says so."}` + "\n" +
		`{"id":"C-003","evidence":"none","refs":[],"note":"Nothing backs it."}` + "\n"
	if err := os.WriteFile(filepath.Join(e.run, "prove.jsonl"), []byte(prove), 0o644); err != nil {
		t.Fatal(err)
	}
	return refs
}

// awReviseJudged runs the witness step, has C-001's author add refs, runs it again, and returns the evidence names of the
// judgement sent again (fatal when it is not sent again).
func awReviseJudged(t *testing.T, f *awFake, e *awEnv, added []string) []string {
	t.Helper()
	var names []string
	for _, ev := range awReviseJudgedEvidence(t, f, e, added) {
		names = append(names, ev.Name)
	}
	return names
}

// awReviseJudgedEvidence is awReviseJudged, with the evidence items of the judgement sent again.
func awReviseJudgedEvidence(t *testing.T, f *awFake, e *awEnv, added []string) []awEv {
	t.Helper()
	if code := e.witness(t); code != 0 {
		t.Fatalf("witness exit %d\n%s", code, e.stderr.String())
	}
	before := len(f.checksOf("judge.supports"))
	writeAskback(t, e.run, "revised.jsonl", `{"id":"C-001","action":"evidence","facts":[],"refs":[`+strings.Join(added, ",")+`],"wording":null,"note":"More.","missing":"x","at":"t"}`+"\n")
	if code := e.witness(t); code != 0 {
		t.Fatalf("witness exit %d\n%s", code, e.stderr.String())
	}
	if after := len(f.checksOf("judge.supports")); after != before+1 {
		t.Fatalf("judge.supports calls: %d before, %d after; want one more for C-001, with what was added\n%s", before, after, e.stdout.String())
	}
	return f.checksOf("judge.supports")[before].Evidence
}

// A judgement goes with at most auditMaxItems items, in the order of the refs. The references an author adds go first: added
// at the end, a claim whose refs already filled the items was judged again with nothing new, and the earlier answer reused
// (a real run: 9 refs on 5 saved pages; trilix, 10 Dec 2026).
func TestAddedEvidenceIsSentWhenTheRefsFillTheItems(t *testing.T) {
	f := &awFake{byEvidence: true}
	e := awStart(t, f, true, true)
	refs := awRepoRefs(t, e, []string{"a", "b", "c", "d", "e", "f"}, auditMaxItems)
	names := awReviseJudged(t, f, e, refs[5:])
	if len(names) != auditMaxItems || names[0] != "repo/f.md:1-1" {
		t.Errorf("C-001 was sent with %v; want %d items, the added file first", names, auditMaxItems)
	}
}

// An author who cites again the places already sent and adds a new one: the new one goes before the ones cited again, so
// the items they fill do not cut it (trilix, 10 Dec 2026).
func TestANewPlaceAddedWithTheSentOnesCitedAgainIsSent(t *testing.T) {
	f := &awFake{byEvidence: true}
	e := awStart(t, f, true, true)
	refs := awRepoRefs(t, e, []string{"a", "b", "c", "d", "e", "f"}, auditMaxItems)
	names := awReviseJudged(t, f, e, refs)
	if len(names) != auditMaxItems || names[0] != "repo/f.md:1-1" {
		t.Errorf("C-001 was sent with %v; want %d items, the new file first", names, auditMaxItems)
	}
}

// A place the earlier refs cite but the limit cut was never sent: an author who cites it again with the sent ones adds it,
// and it goes first.
func TestAPlaceTheLimitCutIsNotTakenAsSent(t *testing.T) {
	f := &awFake{byEvidence: true}
	e := awStart(t, f, true, true)
	refs := awRepoRefs(t, e, []string{"a", "b", "c", "d", "e", "f"}, 6) // f is the sixth: cut
	names := awReviseJudged(t, f, e, refs)
	if len(names) != auditMaxItems || names[0] != "repo/f.md:1-1" {
		t.Errorf("C-001 was sent with %v; want %d items, the file the limit cut before first", names, auditMaxItems)
	}
}

// A ref the limit cuts says so, with the limit: it is never left as a bare "not sent".
func TestARefTheLimitCutsSaysSo(t *testing.T) {
	e := awStart(t, &awFake{}, true, true)
	awRepoRefs(t, e, []string{"a", "b", "c", "d", "e", "f"}, 6)
	set, err := loadAuditSettings(e.run)
	if err != nil {
		t.Fatal(err)
	}
	run, err := loadAuditRun(e.run, set)
	if err != nil {
		t.Fatal(err)
	}
	noted := map[string]string{}
	a := &witnessSession{r: run, byKey: map[string]*witnessLine{}}
	run.judgeClaimNoting(a, run.claims[0], true, run.judgeRefs("C-001", true), noted)
	want := "not sent: a judgement goes with at most 5 evidence items, and the refs before it filled them"
	if got := noted["repo/f.md#L1"]; got != want {
		t.Errorf("the sixth ref: %q, want %q (all: %v)", got, want, noted)
	}
	if got := noted["repo/a.md#L1"]; !strings.HasPrefix(got, "sent as repo/a.md:1-1 sha256:") {
		t.Errorf("the first ref: %q", got)
	}
}

// An added reference on a page the judgement is already sent whole changes nothing the judge sees: the earlier answer
// stands, nothing is paid, and the witness step says why instead of keeping it in silence. A second ref on that page says
// it went as the same observation, never "not sent".
func TestAddedEvidenceOnAPageAlreadySentSaysWhyTheAnswerStands(t *testing.T) {
	f := &awFake{byEvidence: true}
	e := awStart(t, f, true, true)
	if code := e.witness(t); code != 0 {
		t.Fatalf("witness exit %d\n%s", code, e.stderr.String())
	}
	before := len(f.checksOf("judge.supports"))
	writeAskback(t, e.run, "revised.jsonl", `{"id":"C-001","action":"evidence","facts":[],"refs":[{"ref":"https://example.com/changelog#300","quote":"release 1.4"},{"ref":"https://example.com/changelog#400","quote":"release 1.4"}],"wording":null,"note":"Same page.","missing":"x","at":"t"}`+"\n")
	if code := e.witness(t); code != 0 {
		t.Fatalf("witness exit %d\n%s", code, e.stderr.String())
	}
	if after := len(f.checksOf("judge.supports")); after != before {
		t.Errorf("judge.supports calls: %d before, %d after; the judge would be sent the same evidence", before, after)
	}
	out := e.stdout.String()
	for _, want := range []string{
		"C-001 judge.supports: the earlier answer stands: the evidence its author added changes nothing the judge is sent (",
		"https://example.com/changelog#300: sent as observation ",
		"https://example.com/changelog#400: sent as observation ",
		" (its whole page, which another ref also cites)",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("the witness step does not say %q:\n%s", want, out)
		}
	}
}

// awSavedPages adds a saved web page for each name (sources/<name>.html, its corpus text of 3 lines, its row in the
// corpus index at https://example.org/<name>), gives C-001 a ref to line 1 of the first earlier of them, and returns each
// page's address.
func awSavedPages(t *testing.T, e *awEnv, names []string, earlier int) []string {
	t.Helper()
	var rows []auditIndexRow
	b, err := os.ReadFile(filepath.Join(e.run, "corpus", "index.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(b, &rows); err != nil {
		t.Fatal(err)
	}
	var urls, refs []string
	for _, name := range names {
		u := "https://example.org/" + name
		text := "page " + name + " line 1\npage " + name + " line 2\npage " + name + " line 3\n"
		for _, w := range []struct{ dir, file, body string }{{"sources", name + ".html", "<p>" + text + "</p>"}, {"corpus", name + ".html.txt", text}} {
			if err := os.WriteFile(filepath.Join(e.run, w.dir, w.file), []byte(w.body), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		rows = append(rows, auditIndexRow{File: name + ".html", URL: &u})
		urls = append(urls, u)
		refs = append(refs, awPageRef(name, 1))
	}
	b, _ = json.Marshal(rows)
	if err := os.WriteFile(filepath.Join(e.run, "corpus", "index.json"), b, 0o644); err != nil {
		t.Fatal(err)
	}
	prove := `{"id":"C-001","evidence":"artefact","refs":[` + strings.Join(refs[:earlier], ",") + `],"note":"The pages."}` + "\n" +
		`{"id":"C-002","evidence":"restated","refs":[],"note":"Only the page itself says so."}` + "\n" +
		`{"id":"C-003","evidence":"none","refs":[],"note":"Nothing backs it."}` + "\n"
	if err := os.WriteFile(filepath.Join(e.run, "prove.jsonl"), []byte(prove), 0o644); err != nil {
		t.Fatal(err)
	}
	return urls
}

func awPageRef(name string, line int) string {
	return fmt.Sprintf(`{"ref":"sources/%s.html#L%d","quote":"page %s line %d"}`, name, line, name, line)
}

// The shape of a real run (C-025: every ref on a saved page): the author cites other lines of the 5 saved pages already
// sent, and a line of a 6th. A saved page is one place, by its address, whatever line is cited, so the lines re-cited are
// not new and the 6th page goes first (trilix, 10 Dec 2026: keyed by the ref, each re-cited line counted as new and cut
// the 6th page again).
func TestANewSavedPageAddedWithTheSentOnesCitedAgainIsSent(t *testing.T) {
	f := &awFake{byEvidence: true}
	e := awStart(t, f, true, true)
	names := []string{"pa", "pb", "pc", "pd", "pe", "pf"}
	urls := awSavedPages(t, e, names, auditMaxItems)
	var added []string
	for _, name := range names[:auditMaxItems] {
		added = append(added, awPageRef(name, 2))
	}
	added = append(added, awPageRef("pf", 1))
	f2 := awReviseJudgedEvidence(t, f, e, added)
	var ids []string
	for _, ev := range f2 {
		ids = append(ids, ev.ID)
	}
	if len(ids) != auditMaxItems || ids[0] != f.obs(urls[5]) {
		t.Errorf("C-001 was sent with observations %v; want %d, the 6th page's (%s) first", ids, auditMaxItems, f.obs(urls[5]))
	}
}

// Two added lines of one saved page that was already sent: the first goes as its observation, and the second says it went
// as that same observation, the whole page, never "not sent".
func TestASecondAddedLineOfASentSavedPageSaysItWentWhole(t *testing.T) {
	f := &awFake{byEvidence: true}
	e := awStart(t, f, true, true)
	urls := awSavedPages(t, e, []string{"pa", "pb"}, 2)
	if code := e.witness(t); code != 0 {
		t.Fatalf("witness exit %d\n%s", code, e.stderr.String())
	}
	writeAskback(t, e.run, "revised.jsonl", `{"id":"C-001","action":"evidence","facts":[],"refs":[`+awPageRef("pa", 2)+`,`+awPageRef("pa", 3)+`],"wording":null,"note":"Same page.","missing":"x","at":"t"}`+"\n")
	if code := e.witness(t); code != 0 {
		t.Fatalf("witness exit %d\n%s", code, e.stderr.String())
	}
	out := e.stdout.String()
	for _, want := range []string{
		"sources/pa.html#L2: sent as observation " + f.obs(urls[0]) + ";",
		"sources/pa.html#L3: sent as observation " + f.obs(urls[0]) + " (its whole page, which another ref also cites)",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("the witness step does not say %q:\n%s", want, out)
		}
	}
}

// Why the earlier answer stands is kept on the judgement's line in witness.jsonl and shown in the report, which is what a
// publisher reads; it goes when the revision does (trilix, 10 Dec 2026).
func TestWhyTheAnswerStandsIsInTheReport(t *testing.T) {
	f := &awFake{byEvidence: true}
	e := awStart(t, f, true, true)
	if code := e.witness(t); code != 0 {
		t.Fatalf("witness exit %d\n%s", code, e.stderr.String())
	}
	writeAskback(t, e.run, "revised.jsonl", `{"id":"C-001","action":"evidence","facts":[],"refs":[{"ref":"https://example.com/changelog#300","quote":"release 1.4"}],"wording":null,"note":"Same page.","missing":"x","at":"t"}`+"\n")
	if code := e.witness(t); code != 0 {
		t.Fatalf("witness exit %d\n%s", code, e.stderr.String())
	}
	l := lineFor(e.lines(t), "C-001", "judge.supports", 0)
	if l == nil || !strings.HasPrefix(l.Stands, "https://example.com/changelog#300: sent as observation ") {
		t.Fatalf("C-001's judgement line in witness.jsonl: %+v", l)
	}
	if code := run([]string{"audit", "report", e.run}, strings.NewReader(""), &e.stdout, &e.stderr); code != 0 {
		t.Fatalf("report exit %d %s", code, e.stderr.String())
	}
	md := readFile(t, filepath.Join(e.run, "audit-report.md"))
	want := "Its author added evidence, but it changes nothing the judge is sent, so the earlier answer stands: https://example.com/changelog#300: sent as observation "
	if !strings.Contains(md, want) {
		t.Errorf("the report lacks %q:\n%s", want, md)
	}
	if err := os.Remove(filepath.Join(e.run, "askback", "revised.jsonl")); err != nil {
		t.Fatal(err)
	}
	if code := e.witness(t); code != 0 {
		t.Fatalf("witness exit %d\n%s", code, e.stderr.String())
	}
	if l := lineFor(e.lines(t), "C-001", "judge.supports", 0); l == nil || l.Stands != "" {
		t.Errorf("with the revision gone, the line still says why it stands: %+v", l)
	}
}

// The answer stands only when the evidence with the added refs is what it would be without them. An answer judged on what
// the author added is that evidence's own answer: a rerun with nothing changed, or the same refs added again after being
// taken back, reuses it and never says the added refs change nothing (trilix, 10 Dec 2026: compared with the last run,
// every rerun after a revision that changed the evidence said so, and the report printed it).
func TestAnAnswerJudgedOnTheAddedRefsNeverSaysItStands(t *testing.T) {
	stands := func(t *testing.T, e *awEnv, when string) {
		t.Helper()
		if strings.Contains(e.stdout.String(), "the earlier answer stands") {
			t.Errorf("%s: the witness step says the answer stands:\n%s", when, e.stdout.String())
		}
		if l := lineFor(e.lines(t), "C-001", "judge.supports", 0); l == nil || l.Stands != "" {
			t.Errorf("%s: C-001's judgement line: %+v", when, l)
		}
	}
	setup := func(t *testing.T) (*awFake, *awEnv) {
		f := &awFake{byEvidence: true}
		e := awStart(t, f, true, true)
		refs := awRepoRefs(t, e, []string{"a", "b", "c"}, 2)
		awReviseJudged(t, f, e, refs[2:]) // judged again, with c
		stands(t, e, "the revision")
		return f, e
	}
	t.Run("a rerun with nothing changed", func(t *testing.T) {
		f, e := setup(t)
		before := len(f.checksOf("judge.supports"))
		if code := e.witness(t); code != 0 {
			t.Fatalf("witness exit %d\n%s", code, e.stderr.String())
		}
		if after := len(f.checksOf("judge.supports")); after != before {
			t.Errorf("judge.supports calls: %d before, %d after the rerun", before, after)
		}
		stands(t, e, "the rerun")
	})
	t.Run("the refs taken back and added again", func(t *testing.T) {
		_, e := setup(t)
		revised := readFile(t, filepath.Join(e.run, "askback", "revised.jsonl"))
		if err := os.Remove(filepath.Join(e.run, "askback", "revised.jsonl")); err != nil {
			t.Fatal(err)
		}
		if code := e.witness(t); code != 0 {
			t.Fatalf("witness exit %d\n%s", code, e.stderr.String())
		}
		writeAskback(t, e.run, "revised.jsonl", revised)
		if code := e.witness(t); code != 0 {
			t.Fatalf("witness exit %d\n%s", code, e.stderr.String())
		}
		stands(t, e, "added again")
		if code := run([]string{"audit", "report", e.run}, strings.NewReader(""), &e.stdout, &e.stderr); code != 0 {
			t.Fatalf("report exit %d %s", code, e.stderr.String())
		}
		if md := readFile(t, filepath.Join(e.run, "audit-report.md")); strings.Contains(md, "so the earlier answer stands") {
			t.Errorf("the report says the answer stands:\n%s", md)
		}
	})
}

// An author who cites again, word for word, a ref the claim already had adds nothing: the answer stands, and says so. The
// claim without the added refs is its refs before the revision, never its refs less the added ones, which would drop that
// ref from the comparison and hide why the answer stands (trilix, 10 Dec 2026).
func TestAnAddedRefTheClaimAlreadyHadLeavesTheAnswerStanding(t *testing.T) {
	f := &awFake{byEvidence: true}
	e := awStart(t, f, true, true)
	refs := awRepoRefs(t, e, []string{"a", "b", "c"}, 3)
	if code := e.witness(t); code != 0 {
		t.Fatalf("witness exit %d\n%s", code, e.stderr.String())
	}
	before := len(f.checksOf("judge.supports"))
	writeAskback(t, e.run, "revised.jsonl", `{"id":"C-001","action":"evidence","facts":[],"refs":[`+refs[0]+`],"wording":null,"note":"The same.","missing":"x","at":"t"}`+"\n")
	if code := e.witness(t); code != 0 {
		t.Fatalf("witness exit %d\n%s", code, e.stderr.String())
	}
	if after := len(f.checksOf("judge.supports")); after != before {
		t.Errorf("judge.supports calls: %d before, %d after; nothing new is sent", before, after)
	}
	if want := "C-001 judge.supports: the earlier answer stands: the evidence its author added changes nothing the judge is sent (repo/a.md#L1: sent as repo/a.md:1-1 sha256:"; !strings.Contains(e.stdout.String(), want) {
		t.Errorf("the witness step does not say %q:\n%s", want, e.stdout.String())
	}
	if l := lineFor(e.lines(t), "C-001", "judge.supports", 0); l == nil || !strings.HasPrefix(l.Stands, "repo/a.md#L1: sent as repo/a.md:1-1 sha256:") {
		t.Errorf("C-001's judgement line: %+v", l)
	}
}

// A proposal and an unproven mark change nothing the witness is asked.
func TestAProposalIsNeverJudgedInPlaceOfTheClaim(t *testing.T) {
	f := &awFake{}
	e := awStart(t, f, true, true)
	writeAskback(t, e.run, "revised.jsonl", `{"id":"C-001","action":"propose","facts":[],"refs":[],"wording":"We ship most Fridays.","note":"Weaker.","missing":"x","at":"t"}`+"\n")
	if code := e.witness(t); code != 0 {
		t.Fatalf("witness exit %d\n%s", code, e.stderr.String())
	}
	for _, c := range f.checksOf("") {
		if strings.Contains(c.Statement+c.Quote, "most Fridays") {
			t.Errorf("the proposed words were sent: %+v", c)
		}
	}
}

// Every can't-tell goes back (D104 A); one whose second question named nothing missing says so, never `"" missing`.
func TestACantTellSentBackWithNoMissingFactSaysSo(t *testing.T) {
	h := historyRow{ClaimID: "C-001", At: "2026-12-02T13:00:00Z", Kind: "revision", Action: "unproven", Note: "Looked."}
	want := "2026-12-02T13:00:00Z sent back with no missing part named (the second agent found every part shown); the author marked it unproven (Looked.)"
	if got := h.line(); got != want {
		t.Errorf("line:\n got %q\nwant %q", got, want)
	}
	h.Missing = "since 1990"
	if got := h.line(); !strings.Contains(got, `sent back with "since 1990" missing; the author marked it unproven`) {
		t.Errorf("with a missing fact: %q", got)
	}
}

// The report shows a split claim's facts under it, never on their own, with the result: shown only when every fact is.
// Run 11's shape (2 Dec 2026): EVIDENCED by the prove pass, the witness could not tell, the author marked it unproven.
// The claim's verdict in the report, and the count in its totals, must not stay EVIDENCED.
func TestAnUnprovenAnswerIsTheClaimsVerdictInTheReport(t *testing.T) {
	f := &awFake{silent: map[string]bool{"We ship every Friday.": true}}
	e := awStart(t, f, true, true)
	if code := e.witness(t); code != 0 {
		t.Fatalf("witness exit %d\n%s", code, e.stderr.String())
	}
	writeAskback(t, e.run, "revised.jsonl", `{"id":"C-001","action":"unproven","facts":[],"refs":[],"wording":null,"note":"Nothing shows a weekly release.","missing":"We ship every Friday.","at":"2026-12-02T15:22:33Z"}`+"\n")
	writeAskback(t, e.run, "history.jsonl", `{"claim_id":"C-001","at":"2026-12-02T15:22:33Z","kind":"revision","action":"unproven","missing":"We ship every Friday.","note":"Nothing shows a weekly release."}`+"\n")
	if code := run([]string{"audit", "report", e.run}, strings.NewReader(""), &e.stdout, &e.stderr); code != 0 {
		t.Fatalf("report exit %d %s", code, e.stderr.String())
	}
	md := readFile(t, filepath.Join(e.run, "audit-report.md"))
	c1, _, _ := strings.Cut(md[strings.Index(md, "### C-001"):], "\n### ")
	for _, want := range []string{
		"- argus verdict: UNPROVEN (its author's answer)\n",
		"| judge.supports | CANNOT WITNESS |",
		"Its author marked it unproven: Nothing shows a weekly release.",
		"Every attempt, oldest first:",
	} {
		if !strings.Contains(c1, want) {
			t.Errorf("C-001's section lacks %q:\n%s", want, c1)
		}
	}
	if want := "argus verdicts: CONTRADICTED 1, NO EVIDENCE PUBLISHED 1, UNPROVEN (its author's answer) 1"; !strings.Contains(md, want) {
		t.Errorf("totals lack %q:\n%s", want, md)
	}
	if strings.Contains(md, "EVIDENCED 1") {
		t.Errorf("an unproven claim is still counted EVIDENCED:\n%s", md)
	}
}

func TestTheReportShowsTheFactsUnderTheirClaim(t *testing.T) {
	f := &awFake{}
	e := awStart(t, f, true, true)
	writeAskback(t, e.run, "revised.jsonl", awSplitC1+"\n")
	writeAskback(t, e.run, "history.jsonl", `{"claim_id":"C-001","at":"2026-12-02T12:00:00Z","kind":"revision","action":"split","missing":"every Friday","facts":["We ship.","We ship on Fridays."],"note":"Two parts."}`+"\n")
	if code := e.witness(t); code != 0 {
		t.Fatalf("witness exit %d\n%s", code, e.stderr.String())
	}
	var red string
	for _, l := range e.lines(t) {
		if l.ClaimID == "C-001.2" && l.Method == "judge.supports" {
			red = `{"id":"C-001.2","question":"yes","record_id":"` + l.RecordID + `","facts":["We ship on Fridays."],"not_shown":"We ship on Fridays.","note":"A changelog line is one Friday.","at":"t"}` + "\n"
		}
	}
	writeAskback(t, e.run, "breaker.jsonl", red)
	if code := run([]string{"audit", "report", e.run}, strings.NewReader(""), &e.stdout, &e.stderr); code != 0 {
		t.Fatalf("report exit %d %s", code, e.stderr.String())
	}
	md := readFile(t, filepath.Join(e.run, "audit-report.md"))
	if strings.Contains(md, "### C-001.1") || strings.Contains(md, "### C-001.2") {
		t.Errorf("a fact has a section of its own:\n%s", md)
	}
	for _, want := range []string{
		"The claim came back split into parts, one checkable statement each",
		"result: NOT shown (split into 2 parts; not shown: C-001.1 (the second question is not asked yet), C-001.2 (RED: the second agent found a part not shown))",
		"Every attempt, oldest first:",
		`sent back with "every Friday" missing; the author split it into 2 parts: We ship. | We ship on Fridays. (Two parts.)`,
		// #40: the split has a fact not shown, so the claim is no longer counted EVIDENCED (it was, before)
		"argus verdicts: CONTRADICTED 1, NO EVIDENCE PUBLISHED 1, UNPROVEN (a part not shown) 1",
	} {
		if !strings.Contains(md, want) {
			t.Errorf("report.md lacks %q", want)
		}
	}
}
