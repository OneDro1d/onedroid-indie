// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"bytes"
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/OneDro1d/onedroid-indie/internal/recorder"
	"github.com/OneDro1d/onedroid-indie/record"
)

// A call beside one that may change folder proves no folder, so it proves nothing (fail closed). That is kept. But
// `onedroid claims hash` and the turn audit said that the command never ran, which is not true and names no way out
// (1 Dec 2026: `git rev-parse HEAD^{tree}` in a message hid the five calls beside it). They say what is not known.
func TestACallWithNoProvenFolderIsNotSaidNotToHaveRun(t *testing.T) {
	calls := []auditCall{
		{id: "toolu_e", cmd: "echo a", out: "a\n"},
		{id: "toolu_g", cmd: "git rev-parse HEAD^{tree}", out: "0123\n"},
	}
	dir, tp := auditSession(t, calls)
	editCallLines(t, tp, []string{"toolu_e", "toolu_g"}, func(id string, l map[string]any) {
		l["message"].(map[string]any)["id"] = "msg_same"
	})
	chdirTest(t, dir)
	// as it ran, and with the folder named on the cited side: both are that run
	for _, cited := range []string{"echo a", "cd " + shellPath(dir) + " && echo a"} {
		var o, e bytes.Buffer
		if code := run([]string{"claims", "hash", cited}, nil, &o, &e); code == 0 || o.Len() > 0 {
			t.Errorf("claims hash %q gives a hash for a call that proves no folder: %q", cited, o.String())
		}
		if s := e.String(); strings.Contains(s, "no call in this session ran") || !strings.Contains(s, "the folder it ran in is not known") {
			t.Errorf("claims hash %q: %q", cited, s)
		}
		a := stopWith(t, dir, tp, block(`{"id":"C-001","text":"a","kind":"process","evidence":[{"command":"`+jsonText(cited)+`","output_sha256":"`+sha("a\n")+`"}]}`))
		s := a["reason"] + a["systemMessage"]
		if !strings.Contains(s, "🟠 C-001") || strings.Contains(s, "🟢 C-001") {
			t.Errorf("%q: the mark is not 🟠: %v", cited, a)
		}
		if strings.Contains(s, "no call in this session ran") || !strings.Contains(s, "the folder it ran in is not known") {
			t.Errorf("%q: the audit's reason: %v", cited, a)
		}
	}
	// a command that did not run at all is still said not to have run, whatever else is in that message
	for _, cited := range []string{"echo b", "echo", "cd " + shellPath(dir) + " && echo b"} {
		var o, e bytes.Buffer
		if code := run([]string{"claims", "hash", cited}, nil, &o, &e); code == 0 || !strings.Contains(e.String(), "no call in this session ran exactly") {
			t.Errorf("claims hash %q: %q %q", cited, o.String(), e.String())
		}
	}
}

// hashSays is what `claims hash` answers for a command it gives no hash for.
func hashSays(t *testing.T, cited string) string {
	t.Helper()
	var o, e bytes.Buffer
	if code := run([]string{"claims", "hash", cited}, nil, &o, &e); code == 0 || o.Len() > 0 {
		t.Errorf("claims hash %q gives a hash: %q", cited, o.String())
	}
	return e.String()
}

// What ran is named as the record has it, never as it is cited: `cd X && Y` did not run when only Y did, in a folder
// that is not known (trilix's check of f23d8e3: "`cd /zz-never && pwd` ran", and no such folder exists).
func TestTheCallNamedIsTheOneThatRan(t *testing.T) {
	dir, tp := auditSession(t, []auditCall{{id: "toolu_p", cmd: "pwd", out: "/w\n", noCwd: true}})
	chdirTest(t, dir)
	for _, folder := range []string{"/zz-never", shellPath(dir)} {
		cited := "cd " + folder + " && pwd"
		a := stopWith(t, dir, tp, block(`{"id":"C-001","text":"a","kind":"process","evidence":[{"command":"`+jsonText(cited)+`","output_sha256":"`+sha("/w\n")+`"}]}`))
		for _, s := range []string{hashSays(t, cited), a["reason"] + a["systemMessage"]} {
			if !strings.Contains(s, "ran `pwd`, but the folder it ran in is not known") || !strings.Contains(s, "so not that it ran in the folder you cite") {
				t.Errorf("%q: %q", cited, s)
			}
			if strings.Contains(s, "&& pwd` (record") || strings.Contains(s, "&& pwd` ran") {
				t.Errorf("%q is said to have run: %q", cited, s)
			}
		}
	}
	if s := hashSays(t, "pwd"); strings.Contains(s, "the folder you cite") {
		t.Errorf("no folder is cited: %q", s)
	}
}

// A command the kit refused is 🔴 also when the same text ran once in a folder that is not known: the reason said for
// the unknown folder comes after every reason that decides a mark.
func TestARefusedCommandStaysRedBesideAnUnknownRun(t *testing.T) {
	dir, tp := auditSession(t, []auditCall{
		{id: "toolu_n", cmd: "echo a", out: "a\n", noCwd: true},
		{id: "toolu_r", cmd: "echo a", noCwd: true, refuse: true},
	})
	chdirTest(t, dir)
	a := stopWith(t, dir, tp, block(`{"id":"C-001","text":"a","kind":"process","evidence":[{"command":"echo a","output_sha256":"`+sha("a\n")+`"}]}`))
	if s := a["reason"] + a["systemMessage"]; !strings.Contains(s, "🔴 C-001") {
		t.Errorf("a refused command is not 🔴: %v", a)
	}
}

// The call is named as it ran, so with text nobody cited (a leading cd): a key of the person's own in it, registered after
// the call, is hidden, and hidden before the text is cut short (a part of a key no longer matches it).
func TestTheCallNamedShowsNoOwnKey(t *testing.T) {
	key := "Xk9mZ2vQw7Lp" + "3Rt8Yb5N"
	for _, pad := range []int{0, 45, 60, 105, 112} { // whole, over the audit's cut (60) and over claims hash's (120)
		line := "cd " + strings.Repeat("d", pad) + "/" + key + " && echo a"
		dir, tp := auditSession(t, []auditCall{{id: "toolu_k", cmd: line, out: "a\n", noCwd: true}})
		chdirTest(t, dir)
		if code := run([]string{"keys", "add", "mine"}, strings.NewReader(key+"\n"), discard{}, discard{}); code != 0 {
			t.Fatalf("keys add: %d", code)
		}
		a := stopWith(t, dir, tp, block(`{"id":"C-001","text":"a","kind":"process","evidence":[{"command":"echo a","output_sha256":"`+sha("a\n")+`"}]}`))
		for _, s := range []string{hashSays(t, "echo a"), a["reason"] + a["systemMessage"]} {
			if strings.Contains(s, key[:4]) {
				t.Errorf("pad %d: the key, or its start, is shown: %q", pad, s)
			}
			want := "the folder it ran in is not known"
			if pad == 0 { // an absolute folder: the sentence for another folder, which showed it too
				want = " ran in another folder, which is not shown"
			}
			if !strings.Contains(s, want) {
				t.Errorf("pad %d: %q", pad, s)
			}
		}
	}
}

// A run in a folder that is known, but that no literal `cd` can name, is not said to be in an unknown one.
func TestAKnownFolderIsNotSaidToBeUnknown(t *testing.T) {
	dir, _ := auditSession(t, []auditCall{{id: "toolu_q", cmd: "echo a", out: "a\n", cwd: "it's"}})
	chdirTest(t, dir)
	if s := hashSays(t, "echo a"); strings.Contains(s, "is not known") {
		t.Errorf("%q", s)
	}
}

// The whole line, when its leading cd proves nothing, is found as it ran.
func TestAWholeLineInAnUnknownFolderIsFound(t *testing.T) {
	line := "cd sub && echo a; echo b"
	dir, _ := auditSession(t, []auditCall{{id: "toolu_l", cmd: line, out: "a\nb\n", noCwd: true}})
	chdirTest(t, dir)
	if s := hashSays(t, line); !strings.Contains(s, "ran `"+line+"`, but the folder it ran in is not known") || strings.Contains(s, "the folder you cite") {
		t.Errorf("%q", s)
	}
}

// Of several runs in unknown folders, the newest is the one named.
func TestTheNewestUnknownRunIsNamed(t *testing.T) {
	dir, _ := auditSession(t, []auditCall{
		{id: "toolu_1", cmd: "echo a", out: "a\n", noCwd: true},
		{id: "toolu_2", cmd: "echo a", out: "a\n", noCwd: true},
	})
	chdirTest(t, dir)
	entries, err := recorder.SessionEntries(recorder.Store{Dir: recorder.Home()}, os.Getenv("CLAUDE_CODE_SESSION_ID"))
	if err != nil {
		t.Fatal(err)
	}
	var newest int64
	for _, en := range entries {
		if en.Kind == record.KindToolCall && en.ToolUseID == "toolu_2" {
			newest = en.Sequence
		}
	}
	if s := hashSays(t, "echo a"); newest == 0 || !strings.Contains(s, fmt.Sprintf("record #%d ", newest)) {
		t.Errorf("the newest run is record #%d: %q", newest, s)
	}
}

// Once the command ran again in a message of its own, that run counts, as before.
func TestARunWithAProvenFolderCountsBesideOneWithout(t *testing.T) {
	dir, tp := auditSession(t, []auditCall{
		{id: "toolu_e", cmd: "echo a", out: "old\n"},
		{id: "toolu_g", cmd: "git rev-parse HEAD^{tree}", out: "0123\n"},
		{id: "toolu_f", cmd: "echo a", out: "a\n"},
	})
	editCallLines(t, tp, []string{"toolu_e", "toolu_g"}, func(id string, l map[string]any) {
		l["message"].(map[string]any)["id"] = "msg_same"
	})
	chdirTest(t, dir)
	var o, e bytes.Buffer
	if code := run([]string{"claims", "hash", "echo a"}, nil, &o, &e); code != 0 || !strings.HasPrefix(o.String(), sha("a\n")) {
		t.Errorf("claims hash: %d %q %q", code, o.String(), e.String())
	}
	a := stopWith(t, dir, tp, block(`{"id":"C-001","text":"a","kind":"process","evidence":[{"command":"echo a","output_sha256":"`+sha("a\n")+`"}]}`))
	if !strings.Contains(a["systemMessage"], "🟢 C-001") {
		t.Errorf("the run with a proven folder is not 🟢: %v", a)
	}
}

// A call the kit refused never ran, whatever its folder: it is not said to have run. A call whose transcript line has no
// folder is.
func TestARefusedCallWithNoFolderDidNotRun(t *testing.T) {
	for _, c := range []struct {
		call auditCall
		ran  bool
	}{
		{auditCall{id: "toolu_r", cmd: "echo a", noCwd: true, refuse: true}, false},
		{auditCall{id: "toolu_n", cmd: "echo a", out: "a\n", noCwd: true}, true},
	} {
		dir, _ := auditSession(t, []auditCall{c.call})
		chdirTest(t, dir)
		var o, e bytes.Buffer
		code := run([]string{"claims", "hash", "echo a"}, nil, &o, &e)
		if code == 0 || strings.Contains(e.String(), "the folder it ran in is not known") != c.ran {
			t.Errorf("%+v: %d %q %q", c.call, code, o.String(), e.String())
		}
	}
}
