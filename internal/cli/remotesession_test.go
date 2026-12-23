// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"bufio"
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/OneDro1d/onedroid-indie/internal/recorder"
	"github.com/OneDro1d/onedroid-indie/record"
)

// B14: the claim witness for one session and for some kinds of output only, and the word at every turn end whose
// claims it did not check.

const (
	b14Session = "aaaaaaaa-1111-2222-3333-444444444444" // the session the cli hook tests record (cliHook)
	b14Other   = "bbbbbbbb-1111-2222-3333-444444444444"
)

// b14Start is rcStart with the check off for the home, but the fake witness's address stored for it (--url is the
// home's): `show --url … --yes`, then `off`.
func b14Start(t *testing.T, f *rcFake) (dir, tp string) {
	t.Helper()
	dir, tp, srv := rcStart(t, f, nil, "")
	if code, out, errs := rcRun(t, "", "show", "--url", srv.URL+"/mcp", "--yes"); code != 0 {
		t.Fatalf("show --url: %d %s %s", code, out, errs)
	}
	if code, out, errs := rcRun(t, "", "off"); code != 0 {
		t.Fatalf("off: %d %s %s", code, out, errs)
	}
	return dir, tp
}

func b14Doc(t *testing.T, dir, tp string) {
	t.Helper()
	cliHook(t, "PreToolUse", map[string]any{"tool_name": "Write", "tool_use_id": "toolu_doc", "cwd": dir, "transcript_path": tp,
		"tool_input": map[string]any{"file_path": filepath.Join(dir, "guide.md"), "content": "# Guide\n"}})
}

// b14Witness are the session's words on the witness as `onedroid show` prints them, oldest first.
func b14Witness(t *testing.T, session string) []string {
	t.Helper()
	var o, e bytes.Buffer
	if code := run([]string{"show", session}, strings.NewReader(""), &o, &e); code != 0 {
		t.Fatalf("show: %d %s", code, e.String())
	}
	var out []string
	for _, l := range strings.Split(o.String(), "\n") {
		if f := strings.Fields(l); len(f) > 3 && f[0] == "-" && f[2] == "witness" {
			out = append(out, strings.Join(f[3:], " "))
		}
	}
	return out
}

// The word on the witness never takes a number in the session's record. A plane built on v0.1.0 does not know a new
// kind, and Fleet stores every missing sequence number as a collection_gap, so an entry kept back from it at each turn
// end would read as lost data. The record at a turn end is what it was before B14: it ends with the turn's last message.
func TestTheWitnessWordIsNotAnEntryOfTheRecord(t *testing.T) {
	for _, mode := range []string{"", "show"} { // not checked, checked
		f := &rcFake{reply: rcSupported}
		dir, tp, _ := rcStart(t, f, nil, mode)
		for turn := 1; turn <= 2; turn++ {
			wtStop(t, dir, tp, map[string]any{"last_assistant_message": block(rcRow1)})
			es, err := recorder.SessionEntries(recorder.Store{Dir: recorder.Home()}, b14Session)
			if err != nil || len(es) == 0 {
				t.Fatalf("mode %q: %d entries, %v", mode, len(es), err)
			}
			if last := es[len(es)-1]; last.Kind != record.KindAssistantMessage {
				t.Fatalf("mode %q turn %d: the record ends with %s %q, not the turn's last message", mode, turn, last.Kind, last.Summary)
			}
			for i, e := range es {
				if i > 0 && e.Sequence != es[i-1].Sequence+1 {
					t.Fatalf("mode %q: sequence %d follows %d", mode, e.Sequence, es[i-1].Sequence)
				}
			}
			if w := b14Witness(t, b14Session); len(w) != turn {
				t.Fatalf("mode %q turn %d: show has %q", mode, turn, w)
			}
		}
	}
}

func TestSessionOwnSettingSendsOnlyThatSession(t *testing.T) {
	f := &rcFake{reply: rcSupported}
	dir, tp := b14Start(t, f)

	// another session turned on: this one is not sent, and says the witness is off
	if code, out, errs := rcRun(t, "", "releases", "--session", b14Other, "--yes"); code != 0 || !strings.Contains(out, "for session "+b14Other+": releases") {
		t.Fatalf("releases --session other: %d %s %s", code, out, errs)
	}
	wtRelease(t, dir, tp)
	a := wtStop(t, dir, tp, map[string]any{"last_assistant_message": block(rcRow1)})
	if len(f.rpcs) != 0 || !strings.HasSuffix(a["systemMessage"], "\n"+wtOff) {
		t.Fatalf("another session's setting sent this one: rpcs=%v %v", f.rpcs, a)
	}

	// this session turned on: its release turn is witnessed
	t.Setenv(sessionEnv, b14Session)
	if code, out, errs := rcRun(t, "", "releases", "--session", "--yes"); code != 0 || !strings.Contains(out, "This is for session "+b14Session+" only") {
		t.Fatalf("releases --session: %d %s %s", code, out, errs)
	}
	wtRelease(t, dir, tp)
	a = wtStop(t, dir, tp, map[string]any{"last_assistant_message": block(rcRow1)})
	if len(f.rpcs) == 0 || !strings.Contains(a["systemMessage"], "witnessed (release: gh release create v0.7.0): 1 supported") {
		t.Fatalf("session on: rpcs=%v %v", f.rpcs, a)
	}
	if w := b14Witness(t, b14Session); len(w) != 2 || w[0] != wtOff || !strings.HasPrefix(w[1], "checked=1 supported=1 not_supported=0 cannot_witness=0 credits=") {
		t.Fatalf("show: %q", w)
	}

	// off for this session wins over its own earlier setting
	n := len(f.rpcs)
	if code, _, errs := rcRun(t, "", "off", "--session"); code != 0 {
		t.Fatalf("off --session: %s", errs)
	}
	wtRelease(t, dir, tp)
	a = wtStop(t, dir, tp, map[string]any{"last_assistant_message": block(rcRow1)})
	if len(f.rpcs) != n || !strings.HasSuffix(a["systemMessage"], "\nclaims not checked by witness (witness off for this session)") {
		t.Fatalf("off --session: rpcs=%d->%d %v", n, len(f.rpcs), a)
	}

	// default: the home's setting (off) again
	if code, out, errs := rcRun(t, "", "default", "--session"); code != 0 || !strings.Contains(out, "follows the home's claims remote setting again (off)") {
		t.Fatalf("default --session: %d %s %s", code, out, errs)
	}
	if r, err := recorder.SessionRemoteState(recorder.Store{Dir: recorder.Home()}, b14Session); r != nil || err != nil {
		t.Fatalf("default left a setting: %+v %v", r, err)
	}
	wtRelease(t, dir, tp)
	a = wtStop(t, dir, tp, map[string]any{"last_assistant_message": block(rcRow1)})
	if len(f.rpcs) != n || !strings.HasSuffix(a["systemMessage"], "\n"+wtOff) {
		t.Fatalf("default: %v", a)
	}
}

func TestSessionOffWinsOverTheHome(t *testing.T) {
	f := &rcFake{reply: rcSupported}
	dir, tp, _ := rcStart(t, f, nil, "releases")
	if code, _, errs := rcRun(t, "", "off", "--session", b14Session); code != 0 {
		t.Fatalf("off --session: %s", errs)
	}
	wtRelease(t, dir, tp)
	a := wtStop(t, dir, tp, map[string]any{"last_assistant_message": block(rcRow1)})
	if len(f.rpcs) != 0 || !strings.HasSuffix(a["systemMessage"], "\nclaims not checked by witness (witness off for this session)") {
		t.Fatalf("home releases, session off: rpcs=%v %v", f.rpcs, a)
	}
	// the home's off says the sessions that keep their own setting on
	if code, _, _ := rcRun(t, "", "releases", "--session", b14Other, "--yes"); code != 0 {
		t.Fatal("releases --session other")
	}
	if _, out, _ := rcRun(t, "", "off"); !strings.Contains(out, "1 session(s) have their own setting") {
		t.Fatalf("home off: %s", out)
	}
}

func TestEgressNamesSessionsTurnedOnForThemselves(t *testing.T) {
	f := &rcFake{reply: rcSupported}
	b14Start(t, f) // the home is off
	var o, e bytes.Buffer
	if run([]string{"egress"}, strings.NewReader(""), &o, &e); strings.Contains(o.String(), "turned the claim witness on for themselves") {
		t.Fatalf("no session on yet: %s", o.String())
	}
	if code, _, _ := rcRun(t, "", "releases", "--session", b14Other, "--yes"); code != 0 {
		t.Fatal("releases --session")
	}
	o.Reset()
	run([]string{"egress"}, strings.NewReader(""), &o, &e)
	if !strings.Contains(o.String(), "Also, 1 session(s) turned the claim witness on for themselves") {
		t.Fatalf("egress: %s", o.String())
	}
	o.Reset()
	run([]string{"egress", "--json"}, strings.NewReader(""), &o, &e)
	if !strings.Contains(o.String(), `"claim_witness_sessions"`) {
		t.Fatalf("egress --json: %s", o.String())
	}
}

func TestOnlyDocumentTurnsAreChecked(t *testing.T) {
	f := &rcFake{reply: rcSupported}
	dir, tp := b14Start(t, f)
	code, out, errs := rcRun(t, "", "releases", "--only", "document", "--session", b14Session, "--yes")
	if code != 0 || !strings.Contains(out, "releases (only document)") {
		t.Fatalf("releases --only document: %d %s %s", code, out, errs)
	}
	if !strings.HasPrefix(out, "When a turn ends that made a document (a Markdown") || strings.Contains(out, "gh release create") {
		t.Errorf("the consent text names only documents: %s", out)
	}

	// a release turn is not checked, and says why
	wtRelease(t, dir, tp)
	a := wtStop(t, dir, tp, map[string]any{"last_assistant_message": block(rcRow1)})
	if len(f.rpcs) != 0 || !strings.HasSuffix(a["systemMessage"], "\nclaims not checked by witness (only document turns are checked)") {
		t.Fatalf("release turn under --only document: rpcs=%v %v", f.rpcs, a)
	}
	// a document turn is
	b14Doc(t, dir, tp)
	a = wtStop(t, dir, tp, map[string]any{"last_assistant_message": block(rcRow1)})
	if len(f.rpcs) == 0 || !strings.Contains(a["systemMessage"], "witnessed (document: ") {
		t.Fatalf("document turn: rpcs=%v %v", f.rpcs, a)
	}
}

func TestOnlyForTheHomeAndItsStatus(t *testing.T) {
	f := &rcFake{reply: rcSupported}
	_, _, srv := rcStart(t, f, nil, "")
	if code, out, errs := rcRun(t, "", "releases", "--only", "deploy,release", "--url", srv.URL+"/mcp", "--yes"); code != 0 || !strings.Contains(out, "releases (only release and deploy)") {
		t.Fatalf("home --only: %d %s %s", code, out, errs)
	}
	t.Setenv(sessionEnv, b14Session)
	_, st, _ := rcRun(t, "")
	if !strings.Contains(st, "only: release and deploy turns") || !strings.Contains(st, "this session ("+b14Session+"): follows the home's setting") {
		t.Fatalf("status: %s", st)
	}
	if code, _, _ := rcRun(t, "", "releases", "--only", "document", "--session", "--yes"); code != 0 {
		t.Fatal("releases --only document --session")
	}
	if _, st, _ = rcRun(t, ""); !strings.Contains(st, "this session ("+b14Session+"): releases, only document turns (its own setting; consent given ") {
		t.Fatalf("status with the session's own setting: %s", st)
	}
	// releases without --only is all four again
	if code, _, _ := rcRun(t, "", "releases", "--yes"); code != 0 || len(recorder.LoadConfig(recorder.Store{Dir: recorder.Home()}).ClaimsRemoteOnly) != 0 {
		t.Fatal("releases without --only kept the list")
	}
}

func TestRemoteSessionArgumentsRefused(t *testing.T) {
	f := &rcFake{reply: rcSupported}
	rcStart(t, f, nil, "")
	t.Setenv(sessionEnv, "")
	for _, c := range []struct {
		args []string
		want string
	}{
		{[]string{"releases", "--session", "--yes"}, "no session id"},
		{[]string{"releases", "--session", "../x", "--yes"}, "not a session id"},
		{[]string{"releases", "--session", b14Session, "--url", "http://127.0.0.1:1/mcp", "--yes"}, "--url and --rounds are the home's"},
		{[]string{"fix", "--session", b14Session, "--rounds", "2", "--yes"}, "--url and --rounds are the home's"},
		{[]string{"show", "--only", "document", "--yes"}, "--only goes with releases"},
		{[]string{"releases", "--only", "docs", "--yes"}, `not "docs"`},
		{[]string{"default"}, "usage:"},
		{[]string{"off", "extra"}, "usage:"},
	} {
		code, out, errs := rcRun(t, "", c.args...)
		if code != 2 || !strings.Contains(errs, c.want) {
			t.Errorf("%v: %d %q %q (want %q)", c.args, code, out, errs, c.want)
		}
	}
	if _, err := os.Stat(filepath.Join(recorder.Home(), "claims-remote", "sessions")); err == nil {
		t.Error("a refused command wrote a session setting")
	}
}

func TestSessionSettingIsNeverReadThroughALink(t *testing.T) {
	f := &rcFake{reply: rcSupported}
	dir, tp, _ := rcStart(t, f, nil, "releases")
	sd := filepath.Join(recorder.Home(), "claims-remote", "sessions")
	elsewhere := t.TempDir()
	os.WriteFile(filepath.Join(elsewhere, b14Session+".json"), []byte(`{"mode":"off"}`), 0o600)
	if err := os.Symlink(elsewhere, sd); err != nil {
		t.Skip("no symlinks here:", err)
	}
	if code, _, errs := rcRun(t, "", "off", "--session", b14Session); code != 1 || !strings.Contains(errs, "symlink") {
		t.Fatalf("off --session through a link: %d %s", code, errs)
	}
	// at the turn end an unreadable setting counts as off for the session: nothing is sent
	wtRelease(t, dir, tp)
	a := wtStop(t, dir, tp, map[string]any{"last_assistant_message": block(rcRow1)})
	if len(f.rpcs) != 0 || !strings.HasSuffix(a["systemMessage"], "\nclaims not checked by witness (witness off for this session)") {
		t.Fatalf("a linked folder: rpcs=%v %v", f.rpcs, a)
	}
}

func TestEveryTurnEndWithClaimsSaysWhetherTheWitnessChecked(t *testing.T) {
	f := &rcFake{reply: rcSupported}
	dir, tp, _ := rcStart(t, f, nil, "") // key stored, never turned on

	// claims, no release: the line, `onedroid show` and the saved audit all say it
	a := wtStop(t, dir, tp, map[string]any{"last_assistant_message": block(rcRow1)})
	if !strings.HasSuffix(a["systemMessage"], "\n"+wtOff) {
		t.Fatalf("line: %v", a)
	}
	if w := b14Witness(t, b14Session); len(w) != 1 || w[0] != wtOff {
		t.Fatalf("show: %q", w)
	}
	af, err := os.Open(auditFile(recorder.Store{Dir: recorder.Home()}, b14Session, ".jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	defer af.Close()
	var last struct {
		Witness string `json:"witness"`
	}
	sc := bufio.NewScanner(af)
	sc.Buffer(make([]byte, 0, 1<<20), 8<<20)
	for sc.Scan() {
		json.Unmarshal(sc.Bytes(), &last)
	}
	if last.Witness != wtOff {
		t.Fatalf("saved audit: %q", last.Witness)
	}

	// no claims block: no witness line, nothing in show
	a = wtStop(t, dir, tp, nil)
	if strings.Contains(a["systemMessage"], "witness") {
		t.Fatalf("no claims: %v", a)
	}
	if w := b14Witness(t, b14Session); len(w) != 1 {
		t.Fatalf("no claims, yet show has a word: %q", w)
	}
}

func TestShowModeTurnWithoutReleaseKeepsB9Lines(t *testing.T) {
	// show checks every turn with claims: B9's own lines say it, no B14 line, and `onedroid show` has the counts
	f := &rcFake{reply: rcSupported}
	dir, tp, _ := rcStart(t, f, nil, "show")
	a := wtStop(t, dir, tp, map[string]any{"last_assistant_message": block(rcRow1)})
	if m := a["systemMessage"]; strings.Contains(m, notCheckedLead) || !strings.Contains(m, "Claim witness:") {
		t.Fatalf("show: %v", a)
	}
	if w := b14Witness(t, b14Session); len(w) != 1 || !strings.HasPrefix(w[0], "checked=1 supported=1") {
		t.Fatalf("show: %q", w)
	}
}

func TestParseOnlyAndKindsText(t *testing.T) {
	got, err := parseOnly(" Document , release,document")
	if err != nil || strings.Join(got, "|") != "release|document" {
		t.Fatalf("parseOnly: %v %v", got, err)
	}
	if _, err := parseOnly("release,"); err == nil {
		t.Error("an empty word is refused")
	}
	if got := kindsText([]string{"release", "pull request", "deploy"}); got != "release, pull request and deploy" {
		t.Errorf("kindsText: %q", got)
	}
}
