// SPDX-License-Identifier: Apache-2.0

// Independent check gate11e of cfabd5d (PR #11): adversarial cases written by the checker.

package cli

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/OneDro1d/onedroid-indie/internal/recorder"
)

func g11eRow(id, cmd, hash string) string {
	b, _ := json.Marshal(map[string]any{"id": id, "text": id + " ran", "kind": "process",
		"evidence": []any{map[string]any{"command": cmd, "output_sha256": hash}}})
	return string(b)
}

// g11eAudit runs one call (ran, printing out) and cites cited with hash; returns the stop answer.
func g11eAudit(t *testing.T, cited, ran, out, hash string) map[string]string {
	t.Helper()
	dir, tp := auditSession(t, []auditCall{{id: "toolu_e1", cmd: ran, out: out}})
	a := stopWith(t, dir, tp, block(g11eRow("C-001", cited, hash)))
	t.Logf("cited=%q\n ran=%q\n answer=%v", cited, ran, a)
	return a
}

func g11eGreen(a map[string]string) bool {
	return a["decision"] != "block" && strings.Contains(a["systemMessage"], "🟢")
}

// FORGERY 1: `)` ends a subshell, so `#` right after it starts a comment in bash, but onePipeline only sees a comment
// after a space or tab. The appended `| sha256sum` is then text in a comment and the call prints the hash itself.
func TestG11eForgerySubshellComment(t *testing.T) {
	fake := strings.Repeat("ab", 32)
	cited := "(echo " + fake + ")#"
	a := g11eAudit(t, cited, cited+" | sha256sum", fake+"\n", fake)
	if g11eGreen(a) {
		t.Errorf("FORGED GREEN: an echoed hash passed via `(echo H)#`: %v", a)
	}
}

// FORGERY 2: $'\” is one quote character to the shell but onePipeline reads it as close-open, so the `;` after it is
// taken as inside quotes. The call is `echo A $'\” ; echo hello \' | sha256sum`: the hash is of the second echo only.
func TestG11eForgeryAnsiCQuote(t *testing.T) {
	h := sha("hello '\n")
	cited := `echo A $'\'' ; echo hello \'`
	a := g11eAudit(t, cited, cited+" | sha256sum", "A '\n"+h+"  -\n", h)
	if g11eGreen(a) {
		t.Errorf("FORGED GREEN: the hash of the second command of a `;` list passed as the hash of the cited list: %v", a)
	}
}

// FORGERY 3: a hash pipe into a program that merely carries the name (./sha256sum) prints whatever it likes.
func TestG11eForgeryPlantedHasher(t *testing.T) {
	fake := strings.Repeat("cd", 32)
	cited := "echo hi"
	a := g11eAudit(t, cited, cited+" | ./sha256sum", fake+"  -\n", fake)
	if g11eGreen(a) {
		t.Errorf("FORGED GREEN: ./sha256sum (any path) counted as the hasher: %v", a)
	}
}

// FORGERY 4: white space inside quotes is folded, so a different command (other pattern) is "the cited command".
func TestG11eForgeryQuotedWhitespaceFold(t *testing.T) {
	h := sha("0\n")
	cited := `grep -c "a b" f.txt`
	ran := `grep -c "a  b" f.txt | sha256sum`
	a := g11eAudit(t, cited, ran, h+"  -\n", h)
	if g11eGreen(a) {
		t.Errorf("FORGED GREEN: a command with another argument (two spaces inside quotes) counted as the cited one: %v", a)
	}
}

// FORGERY 5: a leading `cd <x>;true&&` is read by reCdPrefix as `cd` to the folder `<x>;true`, so a cited command that
// names the same odd folder matches while the shell runs it elsewhere.
func TestG11eForgeryCdSemicolon(t *testing.T) {
	h := sha("B\n")
	cited := "cd /nonexistent;echo A&&echo B"
	a := g11eAudit(t, cited, cited+" | sha256sum", "A\n"+h+"  -\n", h)
	if g11eGreen(a) {
		t.Errorf("FORGED GREEN: `cd x;echo A&&echo B` hashed B only, cited as the hash of the whole: %v", a)
	}
}

// FORGERY 6: background `&` hidden in the cd prefix regexp's folder token.
func TestG11eForgeryTeeAndChain(t *testing.T) {
	h := sha("B\n")
	cited := "echo A && echo B"
	a := g11eAudit(t, cited, cited+" | tee /dev/stderr | sha256sum", "A\nB\n"+h+"  -\n", h)
	if g11eGreen(a) {
		t.Errorf("FORGED GREEN: tee form of the && chain: %v", a)
	}
}

func TestG11eHonestFormsReal(t *testing.T) {
	dirTok := "@DIR@"
	in := func(s, dir string) string { // the case's text with the folder put in, quoted once where it needs quotes
		return strings.NewReplacer("'"+dirTok+"'", "'"+dir+"'", dirTok+"/", shellPath(dir+"/"), dirTok, shellPath(dir)).Replace(s)
	}
	cases := []struct{ name, cited, ran string }{ // must be 🟢
		{"plain", "go test ./... 2>&1", "go test ./... 2>&1 | sha256sum"},
		{"shasum", "go test ./...", "go test ./... | shasum -a 256"},
		{"shasum dash", "go test ./...", "go test ./... | shasum -a 256 -"},
		{"tee", "go test ./...", "go test ./... | tee /dev/stderr | shasum -a 256"},
		{"cd in ran only", "go test ./...", "cd " + dirTok + " && go test ./... | sha256sum"},
		{"cd both", "cd " + dirTok + " && go test ./...", "cd " + dirTok + " && go test ./... | sha256sum"},
		{"cd dot", "go test ./...", "cd . && go test ./... | sha256sum"},
		{"cd quoted", "go test ./...", "cd '" + dirTok + "' && go test ./... | sha256sum"},
		{"cd trailing slash", "go test ./...", "cd " + dirTok + "/ && go test ./... | sha256sum"},
		{"quoted &&", "grep 'a&&b;c' f", "grep 'a&&b;c' f | sha256sum"},
		{"redirect both", "go test ./... &>/dev/null", "go test ./... &>/dev/null | sha256sum"},
		{"hash in quotes", `echo "# not a comment"`, `echo "# not a comment" | sha256sum`},
	}
	// Honest forms the allowlist does not read as surely as the shell does: left 🟠, the safe side; the send-back
	// asks for the plain `<command> | shasum -a 256`.
	for _, m := range []struct{ name, cited, ran string }{
		{"pipe-ampersand", "go test ./...", "go test ./... |& sha256sum"},
		{"dollar-paren with semicolon", "echo $(a; b)", "echo $(a; b) | sha256sum"},
		{"subshell with &&", "(cd sub && go test ./...)", "(cd sub && go test ./...) | sha256sum"},
		{"cd tilde", "go test ./...", "cd ~/x && go test ./... | sha256sum"},
		{"cd $PWD", "go test ./...", "cd $PWD && go test ./... | sha256sum"},
		{"hash after $", `echo $#`, `echo $# | sha256sum`},
		{"cd with --", "go test ./...", "cd -- " + dirTok + " && go test ./... | sha256sum"},
	} {
		h := sha("out-" + m.name + "\n")
		dir, tp := auditSession(t, nil)
		g11eAppendCall(t, tp, dir, "toolu_h1", in(m.ran, dir), "x\n"+h+"  -\n")
		if a := stopWith(t, dir, tp, block(g11eRow("C-001", in(m.cited, dir), h))); g11eGreen(a) {
			t.Errorf("%s: green, but the allowlist should leave it unproven: %v", m.name, a)
		}
	}
	var wrong []string
	for _, c := range cases {
		c := c
		t.Run(c.name, func(t *testing.T) {
			// the plain run of the form (Indie hashes what it printed; a hash pipe proves nothing any more)
			out := "out-" + c.name + "\n"
			dir, tp := auditSession(t, nil)
			ran := in(c.ran, dir)
			ran = strings.TrimSuffix(strings.TrimSpace(reHashPipe.ReplaceAllString(ran, "")), " | tee /dev/stderr")
			cited := in(c.cited, dir)
			g11eAppendCall(t, tp, dir, "toolu_h1", ran, out)
			a := stopWith(t, dir, tp, block(g11eRow("C-001", cited, sha(out))))
			t.Logf("ran=%q answer=%v", ran, a)
			if !g11eGreen(a) {
				wrong = append(wrong, c.name)
				t.Errorf("honest form not green: %v", a)
			}
			// and its hash pipe is not
			dir2, tp2 := auditSession(t, nil)
			g11eAppendCall(t, tp2, dir2, "toolu_h2", in(c.ran, dir2), "x\n"+sha(out)+"  -\n")
			if a := stopWith(t, dir2, tp2, block(g11eRow("C-001", in(c.cited, dir2), sha(out)))); g11eGreen(a) {
				t.Errorf("a hash pipe's printed hash was taken: %v", a)
			}
		})
	}
	t.Logf("honest forms wrongly not green: %v", wrong)
}

// g11eAppendCall adds one Bash call to an existing auditSession transcript and record.
func g11eAppendCall(t *testing.T, tp, dir, id, cmd, out string) {
	t.Helper()
	line := func(v map[string]any) string { b, _ := json.Marshal(v); return string(b) + "\n" }
	ts := time.Now().Add(-time.Minute).UTC().Format("2006-01-02T15:04:05.000Z")
	var s strings.Builder
	s.WriteString(line(map[string]any{"type": "assistant", "timestamp": ts, "cwd": dir, "message": map[string]any{"role": "assistant", "content": []any{
		map[string]any{"type": "tool_use", "id": id, "name": "Bash", "input": map[string]any{"command": cmd}}}}}))
	s.WriteString(line(map[string]any{"type": "user", "timestamp": ts, "message": map[string]any{"role": "user", "content": []any{
		map[string]any{"type": "tool_result", "tool_use_id": id, "is_error": false, "content": out}}},
		"toolUseResult": map[string]any{"stdout": out, "stderr": "", "interrupted": false}}))
	f, err := os.OpenFile(tp, os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	f.WriteString(s.String())
	f.Close()
	in := map[string]any{"command": cmd}
	cliHook(t, "PreToolUse", map[string]any{"tool_name": "Bash", "tool_use_id": id, "tool_input": in, "transcript_path": tp})
	cliHook(t, "PostToolUse", map[string]any{"tool_name": "Bash", "tool_use_id": id, "tool_input": in,
		"tool_response": map[string]any{"stdout": out, "stderr": "", "interrupted": false}})
}

// Claim 3: no extra send-backs, no trap, no duplicates when a sent-back reply sentence is left out; and a sentence
// repeated while it holds a secret must not be reported as left out.
func TestG11eLeftOutNoTrapNoDuplicate(t *testing.T) {
	dir, tp := auditSession(t, []auditCall{{id: "toolu_t1", cmd: "go test ./...", out: "FAIL\n", fail: true}})
	a1 := stopWith(t, dir, tp, "Done: all tests pass.")
	if a1["decision"] != "block" {
		t.Fatalf("setup: %v", a1)
	}
	for i := 2; i <= 5; i++ {
		a := stopWith(t, dir, tp, "Fixed a typo.")
		t.Logf("round %d: %v", i, a)
		if a["decision"] == "block" {
			t.Errorf("round %d: left-out sentence caused another send-back: %v", i, a)
		}
		if n := strings.Count(a["systemMessage"], "then left out of the new reply"); n != 1 {
			t.Errorf("round %d: left-out line shown %d times: %v", i, n, a)
		}
	}
}

func TestG11eRepeatedRedSentenceCapHolds(t *testing.T) {
	dir, tp := auditSession(t, []auditCall{{id: "toolu_t1", cmd: "go test ./...", out: "FAIL\n", fail: true}})
	blocks := 0
	for i := 1; i <= 6; i++ {
		a := stopWith(t, dir, tp, "Done: all tests pass.")
		t.Logf("round %d: %v", i, a)
		if a["decision"] == "block" {
			blocks++
		}
		if strings.Contains(a["systemMessage"], "left out of the new reply") {
			t.Errorf("round %d: a repeated sentence was reported as left out: %v", i, a)
		}
	}
	if blocks > 2 {
		t.Errorf("trap: %d send-backs for one prompt", blocks)
	}
}

// A red sentence holding a credential is scrubbed in the saved open list; said again it must not show as left out.
func TestG11eSecretSentenceRepeatedNotLeftOut(t *testing.T) {
	dir, tp := auditSession(t, []auditCall{{id: "toolu_t1", cmd: "go test ./...", out: "FAIL\n", fail: true}})
	tok := "ghp_" + strings.Repeat("Zk9Qw2", 6)
	msg := "Done: all tests pass " + tok + "."
	a1 := stopWith(t, dir, tp, msg)
	t.Logf("round1: %v", a1)
	a2 := stopWith(t, dir, tp, msg)
	t.Logf("round2: %v", a2)
	if strings.Contains(a2["systemMessage"], "left out of the new reply") || strings.Contains(a2["reason"], "left out of the new reply") {
		t.Errorf("sentence said again (it holds a credential) reported as left out: %v", a2)
	}
	for _, a := range []map[string]string{a1, a2} {
		if strings.Contains(a["systemMessage"]+a["reason"], tok) {
			t.Errorf("LEAK of the credential: %v", a)
		}
	}
}

// Claim 2: an own key inside a long cited command, straddling the 60-character cut, and in a long reply sentence.
func TestG11eSecretInLongCommandAndSentence(t *testing.T) {
	own := "zq9-audit-own-key-5b7c1e9a3d2f4068xyz"
	pad := strings.Repeat("x", 40)
	cmd := "echo " + pad + " " + own + " tail"
	dir, tp := auditSession(t, []auditCall{{id: "toolu_k1", cmd: cmd, out: "ok\n"}})
	if err := recorder.AddKey(recorder.Store{Dir: recorderHome()}, "mine", own, time.Now()); err != nil {
		t.Fatal(err)
	}
	var all []string
	for i := 0; i < 3; i++ {
		a := stopWith(t, dir, tp, block(g11eRow("C-001", cmd, sha("nothing\n"))))
		all = append(all, a["reason"], a["systemMessage"])
	}
	b, _ := os.ReadFile(filepath.Join(os.Getenv("VALOR_HOME"), "audits", "aaaaaaaa-1111-2222-3333-444444444444.jsonl"))
	all = append(all, string(b))
	joined := strings.Join(all, "\n")
	t.Logf("%s", joined)
	for n := 8; n <= len(own); n++ {
		if strings.Contains(joined, own[:n]) {
			t.Errorf("LEAK: %d-char prefix of the key: %q", n, own[:n])
			break
		}
	}
	for n := 8; n <= len(own); n++ {
		if strings.Contains(joined, own[len(own)-n:]) {
			t.Errorf("LEAK: %d-char suffix of the key: %q", n, own[len(own)-n:])
			break
		}
	}
}

// Claim 2 again: key in the transcript-folded notes (extra arguments) the witness note path.
func TestG11eSecretInExtraArgsNote(t *testing.T) {
	own := "zq9-audit-own-key-5b7c1e9a3d2f4068xyz"
	dir, tp := auditSession(t, []auditCall{{id: "toolu_k1", cmd: "go test ./... -run " + own, out: "ok\n"}})
	if err := recorder.AddKey(recorder.Store{Dir: recorderHome()}, "mine", own, time.Now()); err != nil {
		t.Fatal(err)
	}
	var all []string
	a := stopWith(t, dir, tp, block(g11eRow("C-001", "go test ./...", sha("ok\n"))))
	all = append(all, a["reason"], a["systemMessage"])
	b, _ := os.ReadFile(filepath.Join(os.Getenv("VALOR_HOME"), "audits", "aaaaaaaa-1111-2222-3333-444444444444.jsonl"))
	all = append(all, string(b))
	joined := strings.Join(all, "\n")
	t.Logf("%s", joined)
	if strings.Contains(joined, own) || strings.Contains(joined, own[:20]) {
		t.Errorf("LEAK of the own key through a note")
	}
}

// Claim 5: submit checks the calling session only.
func TestG11eSubmitOtherSessionAndTabs(t *testing.T) {
	auditSession(t, nil)
	s := recorder.Store{Dir: recorderHome()}
	row := `{"id":"C-001","text":"a","kind":"rule","evidence":[{"file":"reverse.go","line":4}]}`
	// keep rows for another session
	cmd := "onedroid claims submit <<-'EOF'\n\t" + row + "\n\tEOF"
	cliHook(t, "PreToolUse", map[string]any{"tool_name": "Bash", "tool_use_id": "toolu_t", "tool_input": map[string]any{"command": cmd}})
	if !recorder.SubmittedKept(s, "aaaaaaaa-1111-2222-3333-444444444444", row, 2*time.Minute) {
		t.Errorf("own session rows (tab heredoc) not found")
	}
	if recorder.SubmittedKept(s, "bbbbbbbb-1111-2222-3333-444444444444", row, 2*time.Minute) {
		t.Errorf("another session's check found this session's rows")
	}
	if !recorder.SubmittedKept(s, "", row, 2*time.Minute) {
		t.Errorf("no session: any session's rows must count (as before)")
	}
	if recorder.SubmittedKept(s, "../../etc/aaaa", row, 2*time.Minute) {
		t.Errorf("weird session id matched")
	}
	fmt.Fprint(os.Stderr, "")
}
