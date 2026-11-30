// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"bytes"
	"path/filepath"
	"strings"
	"testing"
)

// Private holdouts for the 8th independent check (20 Nov): kept out of git until it returns.
func TestHoldouts5(t *testing.T) {
	h := sha("abc")
	for _, c := range []struct {
		name, cited, ran, ranDir string
		want                     bool
	}{
		{"quoted folder with a space, cited quoted", "cd '/wd/a b' && ls", "ls", "/wd/a b", true},
		{"double-quoted folder, ran plain in it", `cd "/wd/a b" && ls`, "ls", "/wd/a b", true},
		{"empty quotes are no folder", "cd '' && ls", "ls", "/wd", false},
		{"dotdot folder cleans", "cd sub/.. && ls", "ls", "/wd", true},
		{"two cds: one prefix is taken off each side, so this fails closed", "cd /a && cd /b && ls", "cd /b && ls", "/a", false},
		{"tab after cd is not the form", "cd\t/xd && ls", "ls", "/xd", false},
		{"trailing && with no command", "cd /xd && ", "", "/xd", false},
		{"cd only", "cd /xd", "cd /xd", "/wd", true},
	} {
		if got := hashOfRunIn(h, c.cited, c.ran, "abc", "/wd", c.ranDir); got != c.want {
			t.Errorf("%s: hashOfRunIn(cited %q, ran %q in %q): %v, want %v", c.name, c.cited, c.ran, c.ranDir, got, c.want)
		}
	}
	// a run after the block's turn end is not evidence; claims hash (no turn end) still finds it
	dir, tp := auditSession(t, []auditCall{{id: "toolu_1", cmd: "pwd", out: "/one\n"}})
	chdirTest(t, dir)
	a := stopWith(t, dir, tp, block(`{"id":"C-001","text":"x","kind":"process","evidence":[{"command":"pwd","output_sha256":"`+sha("/one\n")+`"}]}`))
	if !strings.Contains(a["systemMessage"], "🟢 C-001") {
		t.Fatalf("the plain run is not 🟢: %v", a)
	}
	// the hash of a run in a third folder, cited with the cd of a second folder: not 🟢
	dir2, tp2 := auditSession(t, []auditCall{
		{id: "toolu_a", cmd: "ls", out: "A\n", cwd: "a"},
		{id: "toolu_b", cmd: "ls", out: "B\n", cwd: "b"},
	})
	chdirTest(t, dir2)
	a = stopWith(t, dir2, tp2, block(`{"id":"C-002","text":"x","kind":"process","evidence":[{"command":"`+jsonText("cd "+shellPath(filepath.Join(dir2, "b"))+" && ls")+`","output_sha256":"`+sha("A\n")+`"}]}`))
	if strings.Contains(a["systemMessage"], "🟢 C-002") {
		t.Errorf("folder a's output is 🟢 for `cd b && ls`: %v", a)
	}
	var o, e bytes.Buffer
	if code := run([]string{"claims", "hash", "cd " + shellPath(filepath.Join(dir2, "a")) + " && ls"}, nil, &o, &e); code != 0 || !strings.HasPrefix(o.String(), sha("A\n")) {
		t.Errorf("claims hash for folder a: %d %q %q", code, o.String(), e.String())
	}
}
