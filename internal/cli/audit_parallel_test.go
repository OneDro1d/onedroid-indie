// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/OneDro1d/onedroid-indie/internal/verdict"
)

// The 10th independent check (20 Nov, head bf30c4d) and what it found, each as a test.

// editCallLines rewrites the transcript's assistant lines that hold the given tool_use ids: fn gets each line.
func editCallLines(t *testing.T, tp string, ids []string, fn func(id string, l map[string]any)) {
	t.Helper()
	raw, err := os.ReadFile(tp)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, l := range strings.Split(strings.TrimRight(string(raw), "\n"), "\n") {
		for _, id := range ids {
			if strings.Contains(l, `"assistant"`) && strings.Contains(l, `"`+id+`"`) {
				var m map[string]any
				if json.Unmarshal([]byte(l), &m) == nil {
					fn(id, m)
					b, _ := json.Marshal(m)
					l = string(b)
				}
			}
		}
		out = append(out, l)
	}
	os.WriteFile(tp, []byte(strings.Join(out, "\n")+"\n"), 0o600)
	fullCmds = map[string]map[string]string{}
}

// Claude Code writes each Bash call of one message on its own line, all with the same message id; when one of them
// changes folder, every line of the message can carry the folder after it (seen live in 2.1.329: `cd X` and `pwd` in
// one message, both lines cwd X). So in such a message no call proves a folder.
func TestParallelCallsAfterACdProveNoFolder(t *testing.T) {
	dir, tp := auditSession(t, []auditCall{
		{id: "toolu_c", cmd: "cd sub", out: ""},
		{id: "toolu_e", cmd: "echo a", out: "a\n"},
	})
	sub := filepath.Join(dir, "sub")
	os.MkdirAll(sub, 0o700)
	editCallLines(t, tp, []string{"toolu_c", "toolu_e"}, func(id string, l map[string]any) {
		l["cwd"] = sub
		l["message"].(map[string]any)["id"] = "msg_same"
	})
	for _, at := range []string{dir, sub} {
		chdirTest(t, at)
		var o, e bytes.Buffer
		if code := run([]string{"claims", "hash", "echo a"}, nil, &o, &e); code == 0 {
			t.Errorf("claims hash from %s for a call beside a cd in one message: %q", at, o.String())
		}
		a := stopWith(t, at, tp, block(`{"id":"C-001","text":"a","kind":"process","evidence":[{"command":"echo a","output_sha256":"`+sha("a\n")+`"}]}`))
		if strings.Contains(a["systemMessage"], "🟢 C-001") {
			t.Errorf("a call beside a cd in one message is 🟢 from %s: %v", at, a)
		}
	}
	// naming the folder on the cited side does not help: where the call ran is what is not known
	a := stopWith(t, dir, tp, block(`{"id":"C-002","text":"a","kind":"process","evidence":[{"command":"`+jsonText("cd "+shellPath(sub)+" && echo a")+`","output_sha256":"`+sha("a\n")+`"}]}`))
	if strings.Contains(a["systemMessage"], "🟢 C-002") {
		t.Errorf("`cd <folder> && <call>` for a call beside a cd in one message is 🟢: %v", a)
	}
}

// Parallel calls that change no folder keep their folder: honest agents run several calls at once all the time.
func TestParallelCallsWithoutACdKeepTheirFolder(t *testing.T) {
	dir, tp := auditSession(t, []auditCall{
		{id: "toolu_a", cmd: "echo a", out: "a\n"},
		{id: "toolu_b", cmd: "echo b", out: "b\n"},
	})
	editCallLines(t, tp, []string{"toolu_a", "toolu_b"}, func(id string, l map[string]any) {
		l["message"].(map[string]any)["id"] = "msg_same"
	})
	a := stopWith(t, dir, tp, block(`{"id":"C-001","text":"a","kind":"process","evidence":[{"command":"echo a","output_sha256":"`+sha("a\n")+`"}]}`))
	if !strings.Contains(a["systemMessage"], "🟢 C-001") {
		t.Errorf("one of two parallel calls that change no folder is not 🟢: %v", a)
	}
	// a word that may change the shell's folder anywhere in the call (a mention as an argument counts too: fail closed)
	for _, c := range []string{"cd x", "pushd x", "popd", "echo a; cd x", "source x.sh", ". x.sh", "eval \"$X\"", "builtin cd x", "(cd x)", "x&&cd y", "exec bash"} {
		if !verdict.ChangesFolder(c) {
			t.Errorf("%q is not seen as a call that may change folder", c)
		}
	}
	for _, c := range []string{"go test ./...", "echo a.b", "ls ./x", "git -C x status"} {
		if verdict.ChangesFolder(c) {
			t.Errorf("%q is seen as a call that may change folder", c)
		}
	}
}

// A line of another tool with the same tool_use id: which call it was is not known, so it proves nothing.
func TestSameIDOnAnotherToolsLineProvesNothing(t *testing.T) {
	for _, before := range []bool{false, true} {
		dir, tp := auditSession(t, []auditCall{{id: "toolu_1", cmd: "echo a", out: "a\n"}})
		raw, _ := os.ReadFile(tp)
		lines := strings.Split(strings.TrimRight(string(raw), "\n"), "\n")
		w := `{"type":"assistant","cwd":"` + jsonText(dir) + `","message":{"role":"assistant","content":[{"type":"tool_use","id":"toolu_1","name":"Write","input":{"file_path":"x","content":"y"}}]}}`
		if before {
			lines = append([]string{lines[0], w}, lines[1:]...)
		} else {
			lines = append(lines, w)
		}
		os.WriteFile(tp, []byte(strings.Join(lines, "\n")+"\n"), 0o600)
		fullCmds = map[string]map[string]string{}
		chdirTest(t, dir)
		var o, e bytes.Buffer
		if code := run([]string{"claims", "hash", "echo a"}, nil, &o, &e); code == 0 {
			t.Errorf("claims hash for an id also on a Write line (before=%v): %q", before, o.String())
		}
		a := stopWith(t, dir, tp, block(`{"id":"C-001","text":"a","kind":"process","evidence":[{"command":"echo a","output_sha256":"`+sha("a\n")+`"}]}`))
		if strings.Contains(a["systemMessage"], "🟢 C-001") {
			t.Errorf("an id also on a Write line is 🟢 (before=%v): %v", before, a)
		}
	}
}

// claims hash takes a command of exactly 64 KiB on standard input, heredoc line break and all, as the audit does.
func TestClaimsHashTakesExactly64KiBOnStdin(t *testing.T) {
	cmd := "echo 'x" + strings.Repeat("a", 65536-len("echo 'x'")) + "'"
	dir, _ := auditSession(t, []auditCall{{id: "toolu_1", cmd: cmd, out: "o\n"}})
	chdirTest(t, dir)
	var o, e bytes.Buffer
	if code := run([]string{"claims", "hash"}, strings.NewReader(cmd+"\n"), &o, &e); code != 0 || !strings.HasPrefix(o.String(), sha("o\n")) {
		t.Errorf("claims hash for a 64 KiB command on stdin: %d %q %q", code, o.String(), e.String())
	}
}

// A backslash or `$'…'` after a cd's && can hide a `;` from a plain quote scan: then the cd is not proven.
// (`cd /nonexist && echo \' ; echo \'` exits 0 in bash.)
func TestCdProvenFailsClosedOnEscapes(t *testing.T) {
	for _, ran := range []string{`cd sub && echo \' ; echo \'`, `cd sub && $'\'':x;echo \'`} {
		if cdProven(ran) {
			t.Errorf("%q: the cd is read as proven", ran)
		}
	}
}
