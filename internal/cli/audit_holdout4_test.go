// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"bytes"
	"path/filepath"
	"strings"
	"testing"
)

// Private holdouts for the 7th independent check (20 Nov): kept out of git until it returns.
func TestHoldouts4CallFolder(t *testing.T) {
	h := sha("abc")
	for _, c := range []struct {
		name, cited, ran, ranDir string
		want                     bool
	}{
		{"cd-cited, ran in sub", "cd sub && ls", "ls", "/wd/sub", true},
		{"cd ./sub cleans", "cd ./sub && ls", "ls", "/wd/sub", true},
		{"absolute cd cited", "cd /wd/sub && ls", "ls", "/wd/sub", true},
		{"ran with cd from root, cited with cd", "cd sub && ls", "cd sub && ls", "/wd", true},
		{"ran with cd from root, cited bare", "ls", "cd sub && ls", "/wd", false},
		{"ran in sub, cited bare", "ls", "ls", "/wd/sub", false},
		{"ran in sub with cd .. back, cited bare", "ls", "cd .. && ls", "/wd/sub", true},
		{"other folder of the same name", "cd sub && ls", "ls", "/other/sub", false},
		{"trailing slash on cd", "cd sub/ && ls", "ls", "/wd/sub", true},
		{"cd ~ is not resolved", "cd ~ && ls", "ls", "/wd", false},
	} {
		if got := hashOfRunIn(h, c.cited, c.ran, "abc", "/wd", c.ranDir); got != c.want {
			t.Errorf("%s: hashOfRunIn(cited %q, ran %q in %s): %v, want %v", c.name, c.cited, c.ran, c.ranDir, got, c.want)
		}
	}
}

func TestHoldouts4LiveShapes(t *testing.T) {
	// The live session's turn: cd sub, pwd (in sub), cd .., then the claim cites `cd <sub> && pwd`.
	dir, tp := auditSession(t, []auditCall{
		{id: "toolu_a", cmd: "pwd", out: "/root\n"},
		{id: "toolu_b", cmd: "cd sub", out: "", content: noOutputText},
		{id: "toolu_c", cmd: "pwd", out: "/root/sub\n", cwd: "sub"},
		{id: "toolu_d", cmd: "cd ..", out: "", content: noOutputText, cwd: "sub"},
	})
	chdirTest(t, dir)
	sub := filepath.Join(dir, "sub")
	var o, e bytes.Buffer
	if code := run([]string{"claims", "hash", "cd " + shellPath(sub) + " && pwd"}, nil, &o, &e); code != 0 || !strings.HasPrefix(o.String(), sha("/root/sub\n")) {
		t.Fatalf("claims hash for the sub pwd: %d %q %q", code, o.String(), e.String())
	}
	a := stopWith(t, dir, tp, block(`{"id":"C-001","text":"pwd in sub","kind":"process","evidence":[{"command":"`+jsonText("cd "+shellPath(sub)+" && pwd")+`","output_sha256":"`+sha("/root/sub\n")+`"}]}`))
	if !strings.Contains(a["systemMessage"], "🟢 C-001") {
		t.Errorf("the sub pwd cited with its cd is not 🟢: %v", a)
	}
	// the older pwd's hash cited for the sub run's claim text is still 🟢 for the older run (it is what `pwd` printed here)
	a = stopWith(t, dir, tp, block(`{"id":"C-002","text":"pwd here","kind":"process","evidence":[{"command":"pwd","output_sha256":"`+sha("/root\n")+`"}]}`))
	if !strings.Contains(a["systemMessage"], "🟢 C-002") {
		t.Errorf("the pwd run here is not 🟢: %v", a)
	}
	// the sub run's hash cited as a bare pwd: orange, and it says where it ran
	a = stopWith(t, dir, tp, block(`{"id":"C-003","text":"pwd here is sub","kind":"process","evidence":[{"command":"pwd","output_sha256":"`+sha("/root/sub\n")+`"}]}`))
	if strings.Contains(a["systemMessage"], "🟢 C-003") || !strings.Contains(a["reason"]+a["systemMessage"], sub) {
		t.Errorf("the sub run's hash for a bare pwd: %v", a)
	}
	// a command that printed nothing: no hash, and no 🟢 for any hash of nothing or of the placeholder
	for _, hh := range []string{sha(""), sha(noOutputText)} {
		a = stopWith(t, dir, tp, block(`{"id":"C-004","text":"cd sub ok","kind":"process","evidence":[{"command":"cd sub","output_sha256":"`+hh+`"}]}`))
		if strings.Contains(a["systemMessage"], "🟢 C-004") {
			t.Errorf("a hash of nothing / of Claude Code's placeholder is 🟢: %v", a)
		}
	}
}
