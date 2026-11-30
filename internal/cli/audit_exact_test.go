// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"bytes"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// A command claim is 🟢 only for exactly the cited text, run in the folder it says: the folder the call itself ran in
// (Claude Code keeps a cd between calls), not the folder the session ends in. No space is folded: the cited text is
// the text that ran, as `onedroid claims hash` takes it. (Independent check of 3e1ee49, 20 Nov: a call run in another
// folder, a nested quote, a heredoc body and a trailing \r were each 🟢 for a text that did not run as cited.)
func TestCommandClaimIsTheExactTextInTheCallsOwnFolder(t *testing.T) {
	h := sha("abc")
	for _, c := range []struct {
		cited, ran string
		want       bool
	}{
		{"go test ./...", "go test ./...", true},
		{"go test ./...  ", "go test ./...", true},              // ASCII spaces at the ends only
		{"go test  ./...", "go test ./...", false},              // a space more is another text
		{"go test\t./...", "go test ./...", false},              // a tab is another text
		{`echo "${x:-"a b"}"`, `echo "${x:-"a  b"}"`, false},    // a nested quote keeps its spaces
		{"cat <<EOF\nx y\nEOF", "cat <<EOF\nx   y\nEOF", false}, // a heredoc body is data
		{"echo hi", "echo hi\r", false},                         // \r is not a space
		{"echo hi", "echo hi\v", false},
		{"echo hi", "echo hi\f", false},
		{"go test ./...", "cd /wd && go test ./...", true}, // cd into the folder it runs in anyway
	} {
		if got := hashOfRun(h, c.cited, c.ran, "abc", "/wd"); got != c.want {
			t.Errorf("hashOfRun(cited %q, ran %q): %v, want %v", c.cited, c.ran, got, c.want)
		}
	}
	// the hash is of what the call printed, exactly: not with a newline added or taken off
	if hashIn(sha("abc\n"), "abc") || hashIn(sha("a"), "a\n\n") || !hashIn(sha("a\n\n"), "a\n\n") {
		t.Error("hashIn: only the sha256 of the recorded output itself")
	}

	// `cd sub`, `ls` (runs in sub), `cd ..`: citing `ls` from the project folder is not that run
	listing := "f.txt\n"
	dir, tp := auditSession(t, []auditCall{
		{id: "toolu_cd", cmd: "cd sub", out: "", cwd: ""},
		{id: "toolu_ls", cmd: "ls", out: listing, cwd: "sub"},
		{id: "toolu_up", cmd: "cd ..", out: "", cwd: "sub"},
	})
	chdirTest(t, dir)
	var o, e bytes.Buffer
	sub := filepath.Join(dir, "sub")
	if code := run([]string{"claims", "hash", "ls"}, nil, &o, &e); code == 0 {
		t.Errorf("claims hash 'ls' from the project folder gave a hash for the ls run in sub: %q", o.String())
	} else if !strings.Contains(e.String(), "cd "+shellPath(sub)+" && ls") { // so the agent can fix it by itself (live run, 20 Nov)
		t.Errorf("claims hash 'ls' does not say where ls ran and how to ask for it: %q", e.String())
	}
	o.Reset()
	e.Reset()
	if code := run([]string{"claims", "hash", "cd sub && ls"}, nil, &o, &e); code != 0 || !strings.HasPrefix(o.String(), sha(listing)) {
		t.Errorf("claims hash 'cd sub && ls': %d %q %q, want the hash of the ls run in sub", code, o.String(), e.String())
	}
	a := stopWith(t, dir, tp, block(`{"id":"C-001","text":"the project folder holds f.txt","kind":"process","evidence":[{"command":"ls","output_sha256":"`+sha(listing)+`"}]}`))
	if strings.Contains(a["systemMessage"], "🟢 C-001") {
		t.Errorf("ls run in sub is 🟢 for `ls` in the project folder: %v", a)
	}
	if !strings.Contains(a["reason"], "ran in "+sub) || !strings.Contains(a["reason"], "cd "+shellPath(sub)+" && ls") {
		t.Errorf("the send-back does not say ls ran in sub, and how to cite it: %q", a["reason"])
	}
	a = stopWith(t, dir, tp, block(`{"id":"C-002","text":"sub holds f.txt","kind":"process","evidence":[{"command":"cd sub && ls","output_sha256":"`+sha(listing)+`"}]}`))
	if !strings.Contains(a["systemMessage"], "🟢 C-002") {
		t.Errorf("`cd sub && ls`, the ls that ran in sub, is not 🟢: %v", a)
	}
}

// What a call printed is its stdout (else its stderr), as Claude Code's toolUseResult keeps it: never the text Claude
// Code shows the model for a call that printed nothing (live run, 20 Nov: `cd sub` got a hash of "(Bash completed with
// no output)"). The record number is the newest matching run's, the same in claims hash and the audit; a newer run of
// the same text in another folder is named, with how to cite it.
func TestClaimsHashOutputIsWhatTheCallPrinted(t *testing.T) {
	dir, tp := auditSession(t, []auditCall{
		{id: "toolu_cd1", cmd: "cd sub", out: "", content: "(Bash completed with no output)", cwd: ""},
		{id: "toolu_e", cmd: "go vet ./...", out: "", stderr: "boom\n", content: "boom\n"},
		{id: "toolu_p1", cmd: "pwd", out: "/a\n"},
		{id: "toolu_p2", cmd: "pwd", out: "/a\n"},
		{id: "toolu_p3", cmd: "pwd", out: "/a/sub\n", cwd: "sub"},
	})
	chdirTest(t, dir)
	var o, e bytes.Buffer
	if code := run([]string{"claims", "hash", "cd sub"}, nil, &o, &e); code == 0 || !strings.Contains(e.String(), "printed nothing") {
		t.Errorf("claims hash for a call that printed nothing: %d %q %q", code, o.String(), e.String())
	}
	o.Reset()
	e.Reset()
	if code := run([]string{"claims", "hash", "go vet ./..."}, nil, &o, &e); code != 0 || !strings.HasPrefix(o.String(), sha("boom\n")) {
		t.Errorf("claims hash for a call that printed only on stderr: %d %q %q, want the hash of its stderr", code, o.String(), e.String())
	}
	o.Reset()
	e.Reset()
	if code := run([]string{"claims", "hash", "pwd"}, nil, &o, &e); code != 0 || !strings.Contains(o.String(), "cd "+shellPath(filepath.Join(dir, "sub"))+" && pwd") {
		t.Errorf("claims hash 'pwd' does not name the newer pwd run in sub: %d %q %q", code, o.String(), e.String())
	}
	recNo := regexp.MustCompile(`record #(\d+)`)
	hashNo := recNo.FindStringSubmatch(o.String())
	a := stopWith(t, dir, tp, block(`{"id":"C-001","text":"pwd printed /a","kind":"process","evidence":[{"command":"pwd","output_sha256":"`+sha("/a\n")+`"}]}`))
	auditNo := recNo.FindStringSubmatch(a["systemMessage"])
	if hashNo == nil || auditNo == nil || hashNo[1] != auditNo[1] {
		t.Errorf("claims hash names %v, the audit names %v, for the same newest run: %q / %q", hashNo, auditNo, o.String(), a["systemMessage"])
	}
}

// A leading cd is taken off only as exactly `cd <literal folder> && `: one space each side, a folder with nothing the
// shell expands or splits. Anything else is compared as the whole text, so it proves only that text. A call whose
// transcript line has no cwd proves no folder. (7th independent check, 20 Nov: each of these was 🟢.)
func TestCdPrefixIsLiteralOnly(t *testing.T) {
	h := sha("abc")
	for _, c := range []struct {
		cited, ran, ranDir string
		want               bool
	}{
		{"cd /xd && ls", "ls", "/xd", true},
		{"cd 'a b' && ls", "ls", "/wd/a b", true},
		{`cd "a b" && ls`, "ls", "/wd/a b", true},
		{"cd /wd/- && ls", "cd - && ls", "/wd", false},     // - is the previous folder, not one named -
		{"cd /X && ls", "cd\f/X && ls", "/wd", false},      // \f is no separator here
		{"cd /X && ls", "cd /X\r&& ls", "/wd", false},      // /X\r is another folder
		{"cd /X && ls", "cd /X\n&& ls", "/wd", false},      // a line break before && is a syntax error
		{"cd /X && ls", "cd   /X  &&   ls", "/wd", false},  // spaces are not folded
		{"cd /X/./* && ls", "cd /X/* && ls", "/wd", false}, // a glob is not a folder
		{"cd ~ && ls", "ls", "/wd", false},                 // ~ is not resolved
		{"ls", "ls", "", false},                            // no cwd: no folder proven
		{"cd /xd && ls", "cd /xd && ls", "", true},         // unless an absolute cd says it
		{"cd sub && ls", "cd sub && ls", "", false},
	} {
		if got := hashOfRunIn(h, c.cited, c.ran, "abc", "/wd", c.ranDir); got != c.want {
			t.Errorf("hashOfRunIn(cited %q, ran %q in %q): %v, want %v", c.cited, c.ran, c.ranDir, got, c.want)
		}
	}
	// the same folder through a symlink is the same folder
	real := t.TempDir()
	link := filepath.Join(t.TempDir(), "lnk")
	if err := os.Symlink(real, link); err != nil {
		t.Skip("no symlinks here:", err)
	}
	if !sameDir(real, link) || sameDir(real, "") || sameDir("", "") {
		t.Error("sameDir: a symlink to the folder is that folder; an unknown folder is none")
	}
}

// A call whose transcript line has no cwd ran in a folder nobody knows: it proves no plain command (7th check: it was
// taken as the session's folder, and 🟢).
func TestCallWithNoCwdProvesNoFolder(t *testing.T) {
	dir, tp := auditSession(t, []auditCall{{id: "toolu_n", cmd: "ls", out: "f.txt\n", noCwd: true}})
	chdirTest(t, dir)
	var o, e bytes.Buffer
	if code := run([]string{"claims", "hash", "ls"}, nil, &o, &e); code == 0 {
		t.Errorf("claims hash for a call with no cwd: %q", o.String())
	}
	a := stopWith(t, dir, tp, block(`{"id":"C-001","text":"ls","kind":"process","evidence":[{"command":"ls","output_sha256":"`+sha("f.txt\n")+`"}]}`))
	if strings.Contains(a["systemMessage"], "🟢 C-001") {
		t.Errorf("a call with no cwd is 🟢: %v", a)
	}
}

// claims hash takes the cited text as the audit does: only ASCII spaces, tabs and line breaks at the ends go, so the
// hash it gives is the one the audit takes, with the same record, and it refuses what the audit refuses.
func TestClaimsHashAndAuditTakeTheSameText(t *testing.T) {
	dir, tp := auditSession(t, []auditCall{
		{id: "toolu_a", cmd: "echo hi", out: "hi\n"},
		{id: "toolu_b", cmd: "echo yo\r", out: "yo\r\n"},
	})
	chdirTest(t, dir)
	var o, e bytes.Buffer
	for _, c := range []string{"echo hi\r", "echo hi ", "echo hi\f", "\vecho hi", "echo yo"} {
		o.Reset()
		e.Reset()
		if code := run([]string{"claims", "hash", c}, nil, &o, &e); code == 0 {
			t.Errorf("claims hash %q gave a hash for another text: %q", c, o.String())
		}
	}
	o.Reset()
	if code := run([]string{"claims", "hash", "echo yo\r"}, nil, &o, &e); code != 0 || !strings.HasPrefix(o.String(), sha("yo\r\n")) {
		t.Fatalf("claims hash for the text as it ran: %d %q %q", code, o.String(), e.String())
	}
	a := stopWith(t, dir, tp, block(`{"id":"C-001","text":"yo","kind":"process","evidence":[{"command":"echo yo\r","output_sha256":"`+sha("yo\r\n")+`"}]}`))
	if !strings.Contains(a["systemMessage"], "🟢 C-001") || !strings.Contains(a["systemMessage"], "record #4") || !strings.Contains(o.String(), "record #4") {
		t.Errorf("claims hash and the audit disagree on `echo yo\\r`: %q / %v", o.String(), a)
	}
}

// The send-back's heredoc ends with a word that is no line of the command: the whole command arrives, nothing after it
// runs (7th check: a command holding an EOF line was cut, and its tail ran as shell).
func TestHashAskHeredocEndIsNotALineOfTheCommand(t *testing.T) {
	cmd := "cat <<EOF\nx y\nEOF\ncat <<EOF1\nz\nEOF1"
	got := hashAsk(cmd)
	if !strings.Contains(got, "<<'EOF2'\n"+cmd+"\nEOF2\n") {
		t.Errorf("hashAsk(%q) = %q, want the heredoc ended by EOF2", cmd, got)
	}
	if got := hashAsk("grep 'a' f"); !strings.Contains(got, "<<'EOF'\ngrep 'a' f\nEOF\n") {
		t.Errorf("hashAsk for a plain quoted command: %q", got)
	}
}

// What a call printed: toolUseResult's stdout, else its stderr, whenever toolUseResult is an object (with no stdout key,
// or a null one, too); the tool_result text only without one, and never Claude Code's no-output line.
func TestOutputIsStdoutElseStderr(t *testing.T) {
	dir, _ := auditSession(t, []auditCall{
		{id: "toolu_1", cmd: "echo one", content: "CONTENT\n", result: map[string]any{"stderr": "E1\n"}},
		{id: "toolu_2", cmd: "echo two", content: "CONTENT\n", result: map[string]any{"stdout": nil, "stderr": "E2\n"}},
		{id: "toolu_3", cmd: "echo three", content: noOutputText, noResult: true},
		{id: "toolu_4", cmd: "echo four", out: "O\n", stderr: "E\n", content: "O\nE\n"},
	})
	chdirTest(t, dir)
	for _, c := range []struct{ cmd, want string }{{"echo one", sha("E1\n")}, {"echo two", sha("E2\n")}, {"echo four", sha("O\n")}} {
		var o, e bytes.Buffer
		if code := run([]string{"claims", "hash", c.cmd}, nil, &o, &e); code != 0 || !strings.HasPrefix(o.String(), c.want) {
			t.Errorf("claims hash %q: %d %q %q, want %s", c.cmd, code, o.String(), e.String(), c.want)
		}
	}
	var o, e bytes.Buffer
	if code := run([]string{"claims", "hash", "echo three"}, nil, &o, &e); code == 0 || !strings.Contains(e.String(), "printed nothing") {
		t.Errorf("claims hash for a no-output call with no toolUseResult: %d %q %q", code, o.String(), e.String())
	}
}

// A call the kit refused never ran: claims hash gives no hash for it, as the audit marks it 🔴.
func TestClaimsHashRefusesARefusedCall(t *testing.T) {
	dir, _ := auditSession(t, []auditCall{{id: "toolu_r", cmd: "echo secretrun", out: "session paused: refused", refuse: true}})
	chdirTest(t, dir)
	var o, e bytes.Buffer
	if code := run([]string{"claims", "hash", "echo secretrun"}, nil, &o, &e); code == 0 || !strings.Contains(e.String(), "refused") {
		t.Errorf("claims hash for a refused call: %d %q %q, want an error saying it was refused", code, o.String(), e.String())
	}
}

// The send-back names the whole command to hash, so pasting it works: not cut at 60 characters, and a command with a
// quote or a line break comes as a quoted heredoc with the command in it.
func TestSendBackHashHintPastes(t *testing.T) {
	long := "grep -rn 'hello world' ./internal ./cmd ./demo --include=*.go --include=*.md"
	dir, tp := auditSession(t, []auditCall{{id: "toolu_g", cmd: long, out: "x.go:1: hello world\n"}})
	a := stopWith(t, dir, tp, block(`{"id":"C-001","text":"found","kind":"process","evidence":[{"command":"`+long+`","output_sha256":"`+sha("nope")+`"}]}`))
	msg := a["reason"] + a["systemMessage"]
	if !strings.Contains(msg, "onedroid claims hash <<'EOF'\n"+long+"\nEOF") {
		t.Errorf("the send-back does not give the pasteable heredoc for a command with a quote: %q", msg)
	}
	plain := "go test ./internal/cli ./internal/recorder ./internal/verdict -run TestSomething -count=1"
	dir, tp = auditSession(t, []auditCall{{id: "toolu_t", cmd: plain, out: "ok\n"}})
	a = stopWith(t, dir, tp, block(`{"id":"C-001","text":"ok","kind":"process","evidence":[{"command":"`+plain+`","output_sha256":"`+sha("nope")+`"}]}`))
	msg = a["reason"] + a["systemMessage"]
	if !strings.Contains(msg, "`onedroid claims hash '"+plain+"'`") {
		t.Errorf("the send-back cuts the command to hash: %q", msg)
	}
}
