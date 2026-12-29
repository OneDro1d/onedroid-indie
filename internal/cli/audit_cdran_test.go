// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/OneDro1d/onedroid-indie/internal/recorder"
)

// The 8th independent check (20 Nov, head 93a2b24) and what it found, each as a test.

// A failed call's leading cd may itself have failed: then it moved no folder and the rest never ran, so the rest is
// not proven by it in that folder. `cd gone && Y`, failed (gone missing), the session later in gone: citing `Y` with
// the error text's hash was 🟢.
func TestFailedCallsCdMovesNoFolder(t *testing.T) {
	errText := "cd: gone: No such file or directory\n"
	dir, tp := auditSession(t, []auditCall{{id: "toolu_f", cmd: "cd gone && Y", out: errText, fail: true}})
	gone := filepath.Join(dir, "gone")
	os.MkdirAll(gone, 0o700)
	chdirTest(t, gone)
	var o, e bytes.Buffer
	if code := run([]string{"claims", "hash", "Y"}, nil, &o, &e); code == 0 {
		t.Errorf("claims hash 'Y' for a call whose cd failed: %q", o.String())
	}
	a := stopWith(t, gone, tp, block(`{"id":"C-001","text":"Y ran","kind":"process","evidence":[{"command":"Y","output_sha256":"`+sha("Exit code 1\n"+errText)+`"},{"command":"Y","output_sha256":"`+sha(errText)+`"}]}`))
	if strings.Contains(a["systemMessage"], "🟢 C-001") {
		t.Errorf("the rest of a failed cd call is 🟢: %v", a)
	}
	// the whole text, from the folder the call started in, is still what it printed
	chdirTest(t, dir)
	o.Reset()
	e.Reset()
	if code := run([]string{"claims", "hash", "cd gone && Y"}, nil, &o, &e); code != 0 || !strings.HasPrefix(o.String(), sha("Exit code 1\n"+errText)) {
		t.Errorf("claims hash for the whole failed line: %d %q %q", code, o.String(), e.String())
	}
}

// One tool_use id on two lines: alike, it is one call; different (command or folder), which ran is not known, so it
// proves nothing.
func TestRepeatedToolUseID(t *testing.T) {
	dir, tp := auditSession(t, []auditCall{
		{id: "toolu_x", cmd: "echo x", out: "x\n", cwd: "a"},
		{id: "toolu_x", cmd: "echo y", out: "y\n", noCwd: true},
	})
	chdirTest(t, filepath.Join(dir, "a"))
	var o, e bytes.Buffer
	for _, c := range []string{"echo y", "echo x"} {
		o.Reset()
		if code := run([]string{"claims", "hash", c}, nil, &o, &e); code == 0 {
			t.Errorf("claims hash %q for an id whose lines differ: %q", c, o.String())
		}
	}
	a := stopWith(t, filepath.Join(dir, "a"), tp, block(`{"id":"C-001","text":"y","kind":"process","evidence":[{"command":"echo y","output_sha256":"`+sha("y\n")+`"}]}`))
	if strings.Contains(a["systemMessage"], "🟢 C-001") {
		t.Errorf("an id whose lines differ is 🟢: %v", a)
	}

	// Claude Code writing the same line twice is one call, and still proves it
	dir2, tp2 := auditSession(t, []auditCall{{id: "toolu_d", cmd: "pwd", out: "/p\n"}})
	raw, _ := os.ReadFile(tp2)
	var callLine string
	for _, l := range strings.Split(string(raw), "\n") {
		if strings.Contains(l, `"toolu_d"`) && strings.Contains(l, `"assistant"`) {
			callLine = l
		}
	}
	f, _ := os.OpenFile(tp2, os.O_APPEND|os.O_WRONLY, 0o600)
	f.WriteString(callLine + "\n")
	f.Close()
	fullCmds = map[string]map[string]string{} // the cache holds the first read
	a = stopWith(t, dir2, tp2, block(`{"id":"C-002","text":"p","kind":"process","evidence":[{"command":"pwd","output_sha256":"`+sha("/p\n")+`"}]}`))
	if !strings.Contains(a["systemMessage"], "🟢 C-002") {
		t.Errorf("a call line written twice, alike, is not 🟢: %v", a)
	}
}

// The signed record must back the transcript's command: a transcript that says more than the record kept proves
// nothing (the transcript is a file the agent can write).
func TestRecordMustBackTheTranscript(t *testing.T) {
	dir, tp := auditSession(t, []auditCall{{id: "toolu_r", cmd: "echo A; echo B", recCmd: "echo A", out: "A\nB\n"}})
	chdirTest(t, dir)
	var o, e bytes.Buffer
	if code := run([]string{"claims", "hash", "echo A; echo B"}, nil, &o, &e); code == 0 {
		t.Errorf("claims hash for a command the record does not hold: %q", o.String())
	}
	a := stopWith(t, dir, tp, block(`{"id":"C-001","text":"AB","kind":"process","evidence":[{"command":"echo A; echo B","output_sha256":"`+sha("A\nB\n")+`"}]}`))
	if strings.Contains(a["systemMessage"], "🟢 C-001") {
		t.Errorf("a transcript the record does not back is 🟢: %v", a)
	}
}

// A run after the claims block's turn end is no evidence for it.
func TestRunsAfterTheTurnEndDoNotCount(t *testing.T) {
	dir, _ := auditSession(t, []auditCall{
		{id: "toolu_1", cmd: "pwd", out: "/one\n"},
		{id: "toolu_2", cmd: "pwd", out: "/two\n"},
	})
	entries, err := recorder.SessionEntries(recorder.Store{Dir: recorder.Home()}, "aaaaaaaa-1111-2222-3333-444444444444")
	if err != nil {
		t.Fatal(err)
	}
	outs := transcriptOutputs("aaaaaaaa-1111-2222-3333-444444444444")
	all := matchRuns(entries, outs, "pwd", dir, 0)
	if len(all.runs) != 2 {
		t.Fatalf("matchRuns: %d runs, want 2", len(all.runs))
	}
	first := matchRuns(entries, outs, "pwd", dir, all.runs[0].en.Sequence)
	if len(first.runs) != 1 || first.runs[0].out != "/one\n" {
		t.Errorf("matchRuns up to the first run's record: %+v", first.runs)
	}
}

// Folders: the same folder through a symlink on either side; and no cd folder starting with a character a shell
// expands at a word's start (zsh: `cd +1` is the directory stack, `cd =ls` the path of ls).
func TestCdFolderSidesAndShellCharacters(t *testing.T) {
	real := t.TempDir()
	link := filepath.Join(t.TempDir(), "lnk")
	if err := os.Symlink(real, link); err != nil {
		t.Skip("no symlinks here:", err)
	}
	h := sha("abc")
	if !hashOfRunIn(h, "cd "+shellPath(link)+" && ls", "ls", "abc", "/w", real) || !hashOfRunIn(h, "cd "+shellPath(real)+" && ls", "ls", "abc", "/w", link) {
		t.Error("a symlink to the folder on the cited side, or on the ran side, is that folder")
	}
	for _, c := range []string{"cd +1 && ls", "cd =ls && ls", "cd @x && ls", "cd %1 && ls", "cd :x && ls", "cd ,x && ls"} {
		if hashOfRunIn(h, c, "ls", "abc", "/w", "/w/"+strings.Fields(c)[1]) {
			t.Errorf("%q is read as a cd into a folder", c)
		}
	}
}

// A line holding several tool_results: its one toolUseResult cannot be each one's output, so each takes its own text.
func TestSeveralResultsInOneLine(t *testing.T) {
	_, tp := auditSession(t, []auditCall{{id: "toolu_1", cmd: "echo one", out: "one\n"}})
	f, _ := os.OpenFile(tp, os.O_APPEND|os.O_WRONLY, 0o600)
	f.WriteString(`{"type":"assistant","message":{"role":"assistant","content":[{"type":"tool_use","id":"toolu_a","name":"Bash","input":{"command":"echo A"}},{"type":"tool_use","id":"toolu_b","name":"Bash","input":{"command":"echo B"}}]}}` + "\n")
	f.WriteString(`{"type":"user","message":{"role":"user","content":[{"type":"tool_result","tool_use_id":"toolu_a","content":"A\n"},{"type":"tool_result","tool_use_id":"toolu_b","content":"B\n"}]},"toolUseResult":{"stdout":"A\n","stderr":""}}` + "\n")
	f.Close()
	outs := transcriptOutputs("aaaaaaaa-1111-2222-3333-444444444444")
	if outs["toolu_a"].Text != "A\n" || outs["toolu_b"].Text != "B\n" {
		t.Errorf("several results in one line: %q %q", outs["toolu_a"], outs["toolu_b"])
	}
}

// claims hash refuses a command on standard input longer than the kit keeps whole, instead of cutting it.
func TestClaimsHashRefusesACommandTooLongToKeep(t *testing.T) {
	dir, _ := auditSession(t, nil)
	chdirTest(t, dir)
	var o, e bytes.Buffer
	long := "echo '" + strings.Repeat("x", 70000) + "'"
	if code := run([]string{"claims", "hash"}, strings.NewReader(long), &o, &e); code == 0 || !strings.Contains(e.String(), "longer than 64 KiB") {
		t.Errorf("claims hash for a 70 KB command: %d %q", code, e.String())
	}
}
