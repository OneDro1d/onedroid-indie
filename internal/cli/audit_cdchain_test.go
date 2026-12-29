// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"bytes"
	"os"
	"runtime"
	"strings"
	"testing"

	"github.com/OneDro1d/onedroid-indie/internal/shellcmd"
)

// The 9th independent check (20 Nov, head 903bc18) and what it found, each as a test.

// A call that succeeded proves its leading cd worked only when nothing after the cd's `&&` can end the line with
// success after the cd failed: a `;`, `||`, a lone `&` or a line break can (`cd sub && a; b` exits as `b` did). Then
// the whole line, in the folder the call started in, is what it proves.
func TestCdBeforeASeparatorIsNotProvenBySuccess(t *testing.T) {
	for _, ran := range []string{
		"cd sub && echo a; echo b",
		"cd sub && echo a || echo b",
		"cd sub && echo a & echo b",
		"cd sub && false || echo b",
		"cd sub && echo a\necho b",
		"cd 'sub' && x ; y",
		"cd sub && echo a &! echo b",
	} {
		rest := ran[strings.Index(ran, "&& ")+3:]
		if sameCommandAt(rest, "/wd/sub", ran, "/wd", true) {
			t.Errorf("%q, succeeded, proves %q ran in sub", ran, rest)
		}
		if !sameCommandAt(ran, "/wd", ran, "/wd", true) {
			t.Errorf("%q: the whole line in the folder it started in is not the call", ran)
		}
		if !sameCommandAt("cd /wd && "+ran, "/elsewhere", ran, "/wd", true) {
			t.Errorf("%q: `cd <start> && <the whole line>` is not the call", ran)
		}
	}
	// what cannot end the line early leaves the cd proven
	for _, ran := range []string{
		"cd sub && a && b",
		"cd sub && a | b",
		"cd sub && a 2>&1",
		"cd sub && a &> log",
		"cd sub && a |& b",
		"cd sub && echo 'a; b || c & d'",
		`cd sub && echo "a; b || c & d"`,
	} {
		rest := ran[strings.Index(ran, "&& ")+3:]
		if !sameCommandAt(rest, "/wd/sub", ran, "/wd", true) {
			t.Errorf("%q, succeeded, does not prove %q ran in sub", ran, rest)
		}
	}
}

// cd reads its folder after the shell takes the quotes off: `cd '-'` goes back to the folder before, `cd '-L'` and
// `cd '--'` go home. A quoted folder starting with a character cd or a shell reads as more than a name is no folder.
func TestQuotedCdFolderStartingWithADash(t *testing.T) {
	for _, ran := range []string{"cd '-' && x", `cd "-" && x`, "cd '-L' && x", "cd '--' && x", "cd '-P' && x", "cd '+1' && x", `cd "~" && x`} {
		f := ran[4 : strings.Index(ran, " &&")-1]
		if sameCommandAt("x", "/wd/"+f, ran, "/wd", true) {
			t.Errorf("%q is read as a cd into the folder %q", ran, f)
		}
	}
	if !sameCommandAt("x", "/wd/a b", "cd 'a b' && x", "/wd", true) || !sameCommandAt("x", "/wd/.x", `cd ".x" && x`, "/wd", true) {
		t.Error("a quoted literal folder is no longer a cd folder")
	}
}

// A failed call proves its whole line, in the folder it started in: cited so, or as `cd <that folder> && <line>`
// from another folder, which is what the send-back hint asks for; never the rest after its cd.
func TestFailedCallCitedWholeOrFromItsStart(t *testing.T) {
	w, wsub, other := "/wd", "/wd/sub", "/wd/other"
	if runtime.GOOS == "windows" {
		w, wsub, other = `C:\w`, `C:\w\sub`, `C:\w\other`
	}
	ran := "cd sub && go-test-stub"
	if !sameCommandAt(ran, w, ran, w, false) {
		t.Error("the whole failed line, in its start folder, is not the call")
	}
	if !sameCommandAt("cd "+shellPath(w)+" && "+ran, wsub, ran, w, false) {
		t.Error("`cd <start> && <the failed line>` from the folder the session is in is not the call")
	}
	if sameCommandAt("go-test-stub", wsub, ran, w, false) {
		t.Error("the rest of a failed call is proven in its cd folder")
	}
	f, cite, ok := ranElsewhere(ran, wsub, ran, w, false)
	if !ok || f != w || cite != "cd "+shellPath(w)+" && "+ran {
		t.Fatalf("ranElsewhere for the failed line cited from sub: %q %q %v", f, cite, ok)
	}
	if !sameCommandAt(cite, wsub, ran, w, false) {
		t.Errorf("the hint's own citation %q does not match the call", cite)
	}
	// a failed call with no cd of its own, in another folder: the hint `cd <its folder> && <it>` matches it
	f, cite, ok = ranElsewhere("echo a", w, "echo a", other, false)
	if !ok || cite != "cd "+shellPath(other)+" && echo a" || !sameCommandAt(cite, w, "echo a", other, false) {
		t.Errorf("the hint for a failed call in another folder: %q %q %v", f, cite, ok)
	}
}

// Two result lines for one call that differ: which is what it printed is not known, so it proves no output. Claude
// Code writing the same result line twice is still one output.
func TestDifferingResultsForOneCallProveNoOutput(t *testing.T) {
	dir, tp := auditSession(t, []auditCall{{id: "toolu_1", cmd: "echo a", out: "first\n"}, {id: "toolu_2", cmd: "echo b", out: "b\n"}})
	raw, _ := os.ReadFile(tp)
	var res2 string
	for _, l := range strings.Split(string(raw), "\n") {
		if strings.Contains(l, `"tool_result"`) && strings.Contains(l, `"toolu_2"`) {
			res2 = l
		}
	}
	f, _ := os.OpenFile(tp, os.O_APPEND|os.O_WRONLY, 0o600)
	f.WriteString(`{"type":"user","message":{"role":"user","content":[{"type":"tool_result","tool_use_id":"toolu_1","content":"second\n"}]},"toolUseResult":{"stdout":"second\n","stderr":""}}` + "\n")
	f.WriteString(res2 + "\n")
	f.Close()
	outs := transcriptOutputs("aaaaaaaa-1111-2222-3333-444444444444")
	if o := outs["toolu_1"]; o.Why == "" {
		t.Errorf("a call with two differing results has the output %q, and the record backs it", o.Text)
	}
	if outs["toolu_2"].Text != "b\n" || outs["toolu_2"].Why != "" {
		t.Errorf("a result line written twice, alike, lost its output: %q", outs["toolu_2"])
	}
	for _, h := range []string{"first\n", "second\n"} {
		a := stopWith(t, dir, tp, block(`{"id":"C-001","text":"a","kind":"process","evidence":[{"command":"echo a","output_sha256":"`+sha(h)+`"}]}`))
		if strings.Contains(a["systemMessage"], "🟢 C-001") {
			t.Errorf("citing %q of a call with two differing results is 🟢: %v", h, a)
		}
	}
}

// One tool_use id on two lines with the same command but different folders proves nothing, also when the command
// names its folder with an absolute cd.
func TestCallLinesDifferingInFolderProveNothing(t *testing.T) {
	sub := t.TempDir()
	cmd := "cd " + sub + " && echo a"
	_, tp := auditSession(t, []auditCall{{id: "toolu_1", cmd: cmd, out: "a\n"}, {id: "toolu_1", cmd: cmd, out: "a\n", cwd: "x"}})
	chdirTest(t, sub)
	var o, e bytes.Buffer
	if code := run([]string{"claims", "hash", "echo a"}, nil, &o, &e); code == 0 {
		t.Errorf("claims hash for an id whose lines differ in folder: %q", o.String())
	}
	a := stopWith(t, sub, tp, block(`{"id":"C-001","text":"a","kind":"process","evidence":[{"command":"echo a","output_sha256":"`+sha("a\n")+`"}]}`))
	if strings.Contains(a["systemMessage"], "🟢 C-001") {
		t.Errorf("an id whose lines differ in folder is 🟢: %v", a)
	}
}

// On Windows a cd folder that starts with `/` is Git Bash's, never one inside the session's folder: joined to it, a run
// in <session>\\c\\src would prove a claim that says `cd /c/src`.
func TestBashAbs(t *testing.T) {
	for _, c := range []struct {
		in, want string
		abs      bool
	}{
		{"/c/src", "C:/src", true},
		{"/D/a b", "D:/a b", true},
		{"/c", "C:/", true},
		{"/c/", "C:/", true},
		{"/c/../x", "X:/", true}, // the drive X:, not C:/x
		{"/c/../tmp", "/tmp", true},
		{"/c/a/../b", "C:/b", true},
		{"/w", "W:/", true}, // one letter is a drive
		{"/wd", "/wd", true},
		{"/wd/sub", "/wd/sub", true},
		{"/tmp", "/tmp", true},
		{"//server/share", "//server/share", true},
		{"/", "/", true},
		{"sub", "sub", false},
		{"./c/src", "./c/src", false},
		{"C:/src", "C:/src", false}, // filepath.IsAbs knows this one
		{"", "", false},
	} {
		if got, abs := shellcmd.BashAbs(c.in); got != c.want || abs != c.abs {
			t.Errorf("shellcmd.BashAbs(%q) = %q, %v; want %q, %v", c.in, got, abs, c.want, c.abs)
		}
	}
	if runtime.GOOS == "windows" {
		if sameCommandAt("cd /c/src && ls", `C:\p`, "ls", `C:\p\c\src`, true) {
			t.Error("a run inside the session's folder proves `cd /c/src && ls`")
		}
		if !sameCommandAt("cd /c/src && ls", `C:\p`, "ls", `C:\src`, true) {
			t.Error("a run in C:\\src does not prove `cd /c/src && ls`")
		}
	}
}
