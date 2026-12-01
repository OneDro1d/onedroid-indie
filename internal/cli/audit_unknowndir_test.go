// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"bytes"
	"strings"
	"testing"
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
