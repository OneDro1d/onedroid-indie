// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

// `onedroid audit witness RUN --resend page-not-loaded` and `--dry-run`, against the fake witness of auditwitness_test.go.

const (
	awShip  = "We ship every Friday."   // C-001, judged as supported
	awTrial = "There is no free trial." // C-003, judged as contradicted
)

func (e *awEnv) witnessWith(t *testing.T, extra ...string) int {
	t.Helper()
	e.stdout.Reset()
	e.stderr.Reset()
	return run(append([]string{"audit", "witness"}, append(extra, e.run)...), strings.NewReader(""), &e.stdout, &e.stderr)
}

// treeHash is every path under dir with the sha256 of its bytes (a folder by its name alone), sorted.
func treeHash(t *testing.T, dir string) string {
	t.Helper()
	var out []string
	err := filepath.Walk(dir, func(p string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(dir, p)
		if info.IsDir() {
			out = append(out, rel+"/")
			return nil
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		sum := sha256.Sum256(b)
		out = append(out, rel+" "+hex.EncodeToString(sum[:])+" "+info.Mode().String())
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	sort.Strings(out)
	return strings.Join(out, "\n")
}

// judgeLines are the judge.supports lines of a claim in witness.jsonl, in file order.
func judgeLines(ls []witnessLine, claim string) []witnessLine {
	var out []witnessLine
	for _, l := range ls {
		if l.ClaimID == claim && l.Method == "judge.supports" {
			out = append(out, l)
		}
	}
	return out
}

func keyOf(c awCall) string { s, _ := c.Args["idempotency_key"].(string); return s }

// a first run whose C-001 judgement came back page-not-loaded; C-003 is answered (SUPPORTED by default)
func awNotLoaded(t *testing.T, f *awFake) *awEnv {
	t.Helper()
	if f.notLoaded == nil {
		f.notLoaded = map[string]bool{awShip: true}
	}
	e := awStart(t, f, true, true)
	if code := e.witness(t); code != 0 {
		t.Fatalf("first run: exit %d\n%s\n%s", code, e.stdout.String(), e.stderr.String())
	}
	if l := judgeLines(e.lines(t), "C-001"); len(l) != 1 || l[0].Outcome != "CANNOT_WITNESS" || l[0].Finding != "page-not-loaded" {
		t.Fatalf("first run: C-001 lines %+v", l)
	}
	return e
}

func TestAuditWitnessResendSendsOnlyThePageNotLoadedJudgementAgainAndKeepsTheEarlierRecord(t *testing.T) {
	f := &awFake{}
	e := awNotLoaded(t, f)
	first := f.checksOf("judge.supports")
	oldKey := ""
	for _, c := range first {
		if c.Statement == awShip {
			oldKey = keyOf(c)
		}
	}
	before := len(f.checksOf(""))
	f.notLoaded = nil // the witness can load the page now
	f.version = "1.14.0"
	if code := e.witnessWith(t, "--resend", "page-not-loaded"); code != 0 {
		t.Fatalf("exit %d\n%s\n%s", code, e.stdout.String(), e.stderr.String())
	}
	sent := f.checksOf("")[before:]
	if len(sent) != 1 || sent[0].Method != "judge.supports" || sent[0].Statement != awShip {
		t.Fatalf("sent %v, want only C-001's judgement", methods(sent))
	}
	if keyOf(sent[0]) == oldKey || keyOf(sent[0]) == "" {
		t.Fatalf("the re-send carries the first send's idempotency key %q: the witness would replay the old answer", oldKey)
	}
	ls := judgeLines(e.lines(t), "C-001")
	if len(ls) != 2 {
		t.Fatalf("C-001 lines %+v, want the new answer and the earlier record", ls)
	}
	if ls[0].Outcome != "SUPPORTED" || ls[0].Superseded != "" || ls[0].Attempt != 1 || ls[0].MethodVersion != "1.14.0" {
		t.Fatalf("the new answer: %+v", ls[0])
	}
	if ls[1].Finding != "page-not-loaded" || ls[1].Superseded != resentPageNotLoaded || ls[1].Attempt != 0 {
		t.Fatalf("the earlier record: %+v", ls[1])
	}
	if l := judgeLines(e.lines(t), "C-003"); len(l) != 1 || l[0].Outcome != "SUPPORTED" {
		t.Fatalf("C-003 lines %+v", l)
	}
	// a later plain step takes the new answer as the current one and sends nothing
	before = len(f.checksOf(""))
	if code := e.witness(t); code != 0 || len(f.checksOf("")) != before {
		t.Fatalf("exit %d, %d calls on a plain rerun\n%s", code, len(f.checksOf(""))-before, e.stderr.String())
	}
	if ls := judgeLines(e.lines(t), "C-001"); len(ls) != 2 || ls[0].Outcome != "SUPPORTED" || ls[0].Superseded != "" {
		t.Fatalf("after a plain rerun: %+v", ls)
	}
}

func TestAuditWitnessResendsNothingWithoutTheFlag(t *testing.T) {
	f := &awFake{}
	e := awNotLoaded(t, f)
	before := len(f.checksOf(""))
	f.notLoaded = nil
	if code := e.witness(t); code != 0 {
		t.Fatalf("exit %d\n%s\n%s", code, e.stdout.String(), e.stderr.String())
	}
	if n := len(f.checksOf("")) - before; n != 0 {
		t.Fatalf("%d calls sent without --resend", n)
	}
	if f.methodGets != 0 {
		t.Fatalf("the method list was read %d time(s) without --resend or --dry-run", f.methodGets)
	}
}

func TestAuditWitnessResendNeverSendsAnotherFindingOrOutcome(t *testing.T) {
	// C-001 judged-silent (CANNOT_WITNESS, another finding), C-003 SUPPORTED: nothing is page-not-loaded
	f := &awFake{silent: map[string]bool{awShip: true}, notLoaded: map[string]bool{}}
	e := awStart(t, f, true, true)
	if code := e.witness(t); code != 0 {
		t.Fatalf("first run: exit %d\n%s\n%s", code, e.stdout.String(), e.stderr.String())
	}
	before := len(f.checksOf(""))
	if code := e.witnessWith(t, "--resend", "page-not-loaded"); code != 0 {
		t.Fatalf("exit %d\n%s\n%s", code, e.stdout.String(), e.stderr.String())
	}
	if n := len(f.checksOf("")) - before; n != 0 {
		t.Fatalf("%d calls re-sent; a judged-silent or SUPPORTED answer is never re-sent", n)
	}
}

func TestAuditWitnessResendSkipsALineTheCurrentVersionAnswered(t *testing.T) {
	f := &awFake{version: "1.13.0"}
	e := awNotLoaded(t, f)
	if l := judgeLines(e.lines(t), "C-001"); l[0].MethodVersion != "1.13.0" {
		t.Fatalf("the answering version is not on the line: %+v", l[0])
	}
	before := len(f.checksOf(""))
	if code := e.witnessWith(t, "--resend", "page-not-loaded"); code != 0 {
		t.Fatalf("exit %d\n%s\n%s", code, e.stdout.String(), e.stderr.String())
	}
	if n := len(f.checksOf("")) - before; n != 0 {
		t.Fatalf("%d calls re-sent although the witness's judge.supports is still the version that answered", n)
	}
	if !strings.Contains(e.stdout.String(), "1.13.0") {
		t.Fatalf("the skip is not explained:\n%s", e.stdout.String())
	}
	f.version, f.notLoaded = "1.14.0", nil
	if code := e.witnessWith(t, "--resend", "page-not-loaded"); code != 0 {
		t.Fatalf("exit %d\n%s\n%s", code, e.stdout.String(), e.stderr.String())
	}
	if n := len(f.checksOf("")) - before; n != 1 {
		t.Fatalf("%d calls re-sent after the witness moved to 1.14.0, want 1", n)
	}
}

// a line written before the version was recorded (no method_version) is not re-sent when its kept record copy
// (records/<record_id>.json) names the version the witness still serves; with no copy either, it is re-sent
func TestAuditWitnessResendReadsTheVersionFromTheKeptRecordCopy(t *testing.T) {
	f := &awFake{version: "1.13.0"}
	e := awNotLoaded(t, f)
	l := judgeLines(e.lines(t), "C-001")[0]
	rec := filepath.Join(e.run, "records", l.RecordID+".json")
	if !fileExists(rec) {
		t.Fatalf("the fixture kept no copy of %s", l.RecordID)
	}
	file := filepath.Join(e.run, "witness.jsonl")
	raw := readFile(t, file)
	old := strings.ReplaceAll(raw, `,"method_version":"1.13.0"`, "")
	if old == raw || strings.Contains(old, "method_version") {
		t.Fatalf("could not make the line an older one:\n%s", raw)
	}
	if err := os.WriteFile(file, []byte(old), 0o600); err != nil {
		t.Fatal(err)
	}
	before := len(f.checksOf(""))
	if code := e.witnessWith(t, "--resend", "page-not-loaded"); code != 0 {
		t.Fatalf("exit %d\n%s\n%s", code, e.stdout.String(), e.stderr.String())
	}
	if n := len(f.checksOf("")) - before; n != 0 {
		t.Fatalf("%d calls re-sent although the kept record copy names the version the witness still serves", n)
	}
	if out := e.stdout.String(); !strings.Contains(out, "not sent again") || !strings.Contains(out, "1.13.0") {
		t.Fatalf("the skip does not name the version:\n%s", out)
	}
	// no version on the line and no kept copy: nothing tells the version, so it is sent again
	if err := os.WriteFile(file, []byte(old), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(rec); err != nil {
		t.Fatal(err)
	}
	judged := len(f.checksOf("judge.supports"))
	if code := e.witnessWith(t, "--resend", "page-not-loaded"); code != 0 {
		t.Fatalf("exit %d\n%s\n%s", code, e.stdout.String(), e.stderr.String())
	}
	if n := len(f.checksOf("judge.supports")) - judged; n != 1 {
		t.Fatalf("%d judgements sent for a line with no version and no kept copy, want 1", n)
	}
}

func TestAuditWitnessASecondResendUsesAttemptTwo(t *testing.T) {
	f := &awFake{} // the page stays not loaded, and the records name no version: each --resend sends it again
	e := awNotLoaded(t, f)
	keys := map[string]bool{}
	for _, c := range f.checksOf("judge.supports") {
		if c.Statement == awShip {
			keys[keyOf(c)] = true
		}
	}
	for want := 1; want <= 2; want++ {
		if code := e.witnessWith(t, "--resend", "page-not-loaded"); code != 0 {
			t.Fatalf("resend %d: exit %d\n%s\n%s", want, code, e.stdout.String(), e.stderr.String())
		}
		ls := judgeLines(e.lines(t), "C-001")
		if len(ls) != want+1 || ls[0].Attempt != want || ls[0].Superseded != "" {
			t.Fatalf("after resend %d: %+v", want, ls)
		}
		all := f.checksOf("judge.supports")
		keys[keyOf(all[len(all)-1])] = true
	}
	if len(keys) != 3 {
		t.Fatalf("%d distinct keys over the first send and two re-sends, want 3", len(keys))
	}
}

func TestAuditWitnessARefusedResendKeepsTheEarlierAnswer(t *testing.T) {
	f := &awFake{}
	e := awNotLoaded(t, f)
	f.notLoaded = nil
	f.refuse = func(int, awCall) (int, string) { return 503, "busy" }
	if code := e.witnessWith(t, "--resend", "page-not-loaded"); code != 1 {
		t.Fatalf("exit %d, want 1\n%s\n%s", code, e.stdout.String(), e.stderr.String())
	}
	ls := judgeLines(e.lines(t), "C-001")
	if len(ls) != 1 || ls[0].Finding != "page-not-loaded" || ls[0].Attempt != 0 || ls[0].Superseded != "" || !strings.HasPrefix(ls[0].Note, "kept; the re-send was not answered") {
		t.Fatalf("after a refused re-send: %+v", ls)
	}
	// the next --resend sends attempt 1 again: the same call, so a refusal that did reach the witness is not paid twice
	refusedKey := keyOf(f.checksOf("judge.supports")[len(f.checksOf("judge.supports"))-1])
	f.refuse = nil
	if code := e.witnessWith(t, "--resend", "page-not-loaded"); code != 0 {
		t.Fatalf("exit %d\n%s\n%s", code, e.stdout.String(), e.stderr.String())
	}
	all := f.checksOf("judge.supports")
	if keyOf(all[len(all)-1]) != refusedKey {
		t.Fatal("the retry of a refused re-send has another key")
	}
	if ls := judgeLines(e.lines(t), "C-001"); len(ls) != 2 || ls[0].Outcome != "SUPPORTED" || ls[0].Attempt != 1 || ls[1].Superseded != resentPageNotLoaded {
		t.Fatalf("after the retry: %+v", ls)
	}
}

func TestAuditWitnessResendEstimateCountsOnlyTheResends(t *testing.T) {
	f := &awFake{}
	e := awNotLoaded(t, f)
	if code := e.witnessWith(t, "--resend", "page-not-loaded", "--dry-run"); code != 0 {
		t.Fatalf("exit %d\n%s\n%s", code, e.stdout.String(), e.stderr.String())
	}
	if !strings.Contains(e.stdout.String(), "estimate: 0 quote check(s) x 1 + 1 judged claim(s) x 12") {
		t.Fatalf("the estimate does not count exactly the one re-send:\n%s", e.stdout.String())
	}
}

func TestAuditWitnessDryRunSendsNothingAndLeavesTheRunFolderAsItWas(t *testing.T) {
	for _, tc := range []struct {
		name  string
		first bool // a witness step ran before
		extra []string
		lines []string // what the plan prints
	}{
		{"a run never witnessed", false, []string{"--dry-run"}, []string{"would send: C-001 judge.supports", "would send: C-003 judge.supports", "quote.in-source", "match.text", "page.live"}},
		{"a re-send", true, []string{"--dry-run", "--resend", "page-not-loaded"}, []string{"would send: C-001 judge.supports (re-send: page-not-loaded, attempt 1)"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := &awFake{version: "1.14.0", notLoaded: map[string]bool{}}
			var e *awEnv
			if tc.first {
				f.notLoaded[awShip], f.version = true, "1.13.0"
				e = awNotLoaded(t, f)
				f.notLoaded, f.version = nil, "1.14.0" // the witness was fixed since
			} else {
				e = awStart(t, f, true, true)
			}
			before, calls := treeHash(t, e.runs), len(f.calls)
			keeps, shares := f.count("claim_keep"), f.count("claim_share_create")
			if code := e.witnessWith(t, tc.extra...); code != 0 {
				t.Fatalf("exit %d\n%s\n%s", code, e.stdout.String(), e.stderr.String())
			}
			if after := treeHash(t, e.runs); after != before {
				t.Fatalf("the dry run changed the run folder:\nbefore\n%s\nafter\n%s", before, after)
			}
			if n := len(f.calls) - calls; n != 0 || f.count("claim_keep") != keeps || f.count("claim_share_create") != shares {
				t.Fatalf("the dry run made %d call(s): %v", n, f.tools()[calls:])
			}
			out := e.stdout.String()
			for _, want := range append(tc.lines, "judge.supports 1.14.0", "estimate:", "Nothing was sent") {
				if !strings.Contains(out, want) {
					t.Fatalf("the dry run does not print %q:\n%s", want, out)
				}
			}
		})
	}
}

func TestAuditWitnessDryRunOverTheCeilingSaysSoAndExitsTwo(t *testing.T) {
	f := &awFake{}
	e := awStart(t, f, true, true)
	var s auditSettings
	if err := json.Unmarshal([]byte(readFile(t, filepath.Join(e.runs, "a-fixture.onedroid.json"))), &s); err != nil {
		t.Fatal(err)
	}
	s.MaxCredits = 1
	e.setSettings(t, s)
	before := treeHash(t, e.runs)
	if code := e.witnessWith(t, "--dry-run"); code != 2 {
		t.Fatalf("exit %d, want 2\n%s\n%s", code, e.stdout.String(), e.stderr.String())
	}
	if !strings.Contains(e.stderr.String(), "over the ceiling") || len(f.calls) != 0 || treeHash(t, e.runs) != before {
		t.Fatalf("stderr %s, %d calls", e.stderr.String(), len(f.calls))
	}
}

func TestAuditWitnessRefusesAnUnknownFlagOrResendValue(t *testing.T) {
	for _, extra := range [][]string{
		{"--resend", "judged-silent"},
		{"--resend"},
		{"--resend=everything"},
		{"--max-credits", "80"},
		{"--bogus"},
	} {
		t.Run(strings.Join(extra, " "), func(t *testing.T) {
			f := &awFake{}
			e := awStart(t, f, true, true)
			before := treeHash(t, e.runs)
			e.stdout.Reset()
			e.stderr.Reset()
			code := run(append([]string{"audit", "witness", e.run}, extra...), strings.NewReader(""), &e.stdout, &e.stderr)
			if code != 2 || len(f.calls) != 0 || treeHash(t, e.runs) != before {
				t.Fatalf("exit %d, %d calls\n%s", code, len(f.calls), e.stderr.String())
			}
			if !strings.Contains(e.stderr.String(), "usage: onedroid audit witness") {
				t.Fatalf("no usage line: %s", e.stderr.String())
			}
		})
	}
	// the flag form with = works, before or after RUN
	f := &awFake{}
	e := awStart(t, f, true, true)
	e.stdout.Reset()
	e.stderr.Reset()
	if code := run([]string{"audit", "witness", e.run, "--resend=page-not-loaded", "--dry-run"}, strings.NewReader(""), &e.stdout, &e.stderr); code != 0 {
		t.Fatalf("exit %d\n%s", code, e.stderr.String())
	}
}

// the idempotency keys of a first witness step on the fixture, as v0.6.16 sent them (computed on main 3ef4db0 before the
// re-send was added): a first send is attempt 0, and its key must never move, or a resend after an upgrade would make a
// second record of a call the witness already answered
var awFirstKeys = []string{
	"match.text 9934e66382def2e83a1abd28d277d2820b472af4ade3396edaf85f7f531848e6",
	"match.text 31941aecd86853881afe10ae6793c9d78f20d3b27da59e2194502bd70d0cfd3a",
	"page.live 49f11c2fa4e993900a155b64fa68b8ee32468897b750e4c291cd69a4c907a6ea",
	"quote.in-source b4af3bf25d4c470755c08742d90b5d3ce0e1336678b5b21f54d665bd127e51b9",
	"quote.in-source 83a66160607d1a474aa3e3a2dade31e10c008797af04d6ac44b3bcd7ec106063",
	"quote.in-source 5f7842a4ca66e5754c496db99f406035a484a24baeefdb994ad407e37bde0d1a",
	"quote.in-source 4e9dde46d7cf6e94bea84867b581d52985706e6a16c3ba73a3d1ed86daab04b2",
	"judge.supports db3a07dc7a086b5bf818f578e8a53e8689528a78c851937e6873e05aa71521bc",
	"judge.supports 6c959d1b1499567b026baa2a8c3471d8f4d11cf5eb9f95be1133294a30f850b4",
}

func TestAuditWitnessFirstSendKeysAreTheOnesV0616Sent(t *testing.T) {
	f := &awFake{}
	e := awStart(t, f, true, true)
	if code := e.witness(t); code != 0 {
		t.Fatalf("exit %d\n%s\n%s", code, e.stdout.String(), e.stderr.String())
	}
	var got []string
	for _, c := range f.checksOf("") {
		got = append(got, c.Method+" "+keyOf(c))
	}
	if strings.Join(got, "\n") != strings.Join(awFirstKeys, "\n") {
		t.Fatalf("first-send keys moved:\ngot\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(awFirstKeys, "\n"))
	}
	raw := readFile(t, filepath.Join(e.run, "witness.jsonl"))
	if strings.Contains(raw, `"attempt"`) || strings.Contains(raw, `"method_version"`) {
		t.Fatalf("a first send with no version writes the new fields:\n%s", raw)
	}
}
