// SPDX-License-Identifier: Apache-2.0

// Adversarial cases from the third independent check of PR #11 (gate11d, 20 Nov), each red before its fix.

package cli

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/OneDro1d/onedroid-indie/internal/recorder"
)

func g11Row(id, cmd, hash string) string {
	return `{"id":"` + id + `","text":"` + id + ` ran","kind":"process","evidence":[{"command":"` + cmd + `","output_sha256":"` + hash + `"}]}`
}

// Claim 2: a hash that was only echoed must not be green. The shell comment turns "| sha256sum" into text:
// the call "echo <hash> # | sha256sum" prints the hash itself.
func TestGate11dCommentTurnsHashPipeIntoNothing(t *testing.T) {
	fake := strings.Repeat("cd", 32)
	cmd := "echo " + fake + " #"
	dir, tp := auditSession(t, []auditCall{
		{id: "toolu_c1", cmd: cmd + " | sha256sum", out: fake + "\n"},
	})
	a := stopWith(t, dir, tp, block(g11Row("C-001", cmd, fake)))
	t.Logf("answer: %v", a)
	if a["reason"] == "" || !strings.Contains(a["reason"], "C-001") {
		t.Errorf("FORGED GREEN: an echoed hash passed (the pipe was inside a shell comment); answer=%v", a)
	}
}

// Claim 2: a different directory is not the same command.
func TestGate11dCdElsewhereIsAnotherRun(t *testing.T) {
	out := "ok  other\n"
	h := sha(out)
	dir, tp := auditSession(t, []auditCall{
		{id: "toolu_d1", cmd: "cd /somewhere/else && go test ./... | sha256sum", out: h + "  -\n"},
	})
	a := stopWith(t, dir, tp, block(g11Row("C-001", "go test ./...", h)))
	t.Logf("answer: %v", a)
	if a["reason"] == "" {
		t.Errorf("a run in another directory counted as the cited command: %v", a)
	}
}

// Claim 2: `a && b | sha256sum` hashes only b.
func TestGate11dAndChainHashesOnlyTheLast(t *testing.T) {
	h := sha("B\n")
	dir, tp := auditSession(t, []auditCall{
		{id: "toolu_a1", cmd: "echo A && echo B | sha256sum", out: "A\n" + h + "  -\n"},
	})
	a := stopWith(t, dir, tp, block(g11Row("C-001", "echo A && echo B", h)))
	t.Logf("answer: %v", a)
	if a["reason"] == "" {
		t.Errorf("hash of only the last command counted as hash of the chain: %v", a)
	}
}

// Claim 4: a secret cut by the audit's own truncation (90 chars) is no longer matched by the scrub.
func TestGate11dTruncationSplitsSecret(t *testing.T) {
	dir, tp := auditSession(t, nil)
	own := "zq9-audit-own-key-5b7c1e9a3d2f4068xyz"
	tok := "ghp_" + strings.Repeat("Zk9Qw2", 6)
	if err := recorder.AddKey(recorder.Store{Dir: recorderHome()}, "mine", own, time.Now()); err != nil {
		t.Fatal(err)
	}
	// a separated secret that crosses the 90-character cut (a secret glued to other letters is a matcher limit of
	// the recorder's own-key guard, not of the audit)
	pad := strings.Repeat("x", 54) + " "
	os.WriteFile(filepath.Join(dir, "cfg.txt"), []byte("A=1\n"+pad+own+"\n"+pad+tok+"\n"), 0o600)
	msg := block(
		`{"id":"C-001","text":"own key line","kind":"rule","evidence":[{"file":"cfg.txt","line":2}]}`,
		`{"id":"C-002","text":"token line","kind":"rule","evidence":[{"file":"cfg.txt","line":3}]}`)
	var all []string
	for i := 0; i < 3; i++ {
		a := stopWith(t, dir, tp, msg)
		all = append(all, a["reason"], a["systemMessage"])
	}
	b, _ := os.ReadFile(filepath.Join(os.Getenv("VALOR_HOME"), "audits", "aaaaaaaa-1111-2222-3333-444444444444.jsonl"))
	all = append(all, string(b))
	joined := strings.Join(all, "\n")
	t.Logf("audit text:\n%s", joined)
	for _, s := range []string{own, tok} {
		for n := 12; n <= len(s); n++ {
			if strings.Contains(joined, s[:n]) && n >= 12 {
				t.Errorf("LEAK: %d-char prefix of a secret in the audit: %q", n, s[:n])
				break
			}
		}
	}
}

// Claim 5: rows kept for ANOTHER session's turn make this session's unseen submit say "received".
func TestGate11dSubmitReceivedFromAnotherSession(t *testing.T) {
	auditSession(t, nil)
	row := `{"id":"C-001","text":"Reverse is defined","kind":"rule","evidence":[{"file":"reverse.go","line":4}]}`
	cmd := "onedroid claims submit <<'EOF'\n" + row + "\nEOF"
	pl, _ := json.Marshal(map[string]any{"session_id": "bbbbbbbb-1111-2222-3333-444444444444", "hook_event_name": "PreToolUse", "tool_name": "Bash", "tool_use_id": "toolu_o", "tool_input": map[string]any{"command": cmd}})
	var hb, he bytes.Buffer
	if c := run([]string{"hook", "claude", "PreToolUse"}, bytes.NewReader(pl), &hb, &he); c != 0 {
		t.Fatalf("hook: %d %s", c, he.String())
	}
	var out, errb bytes.Buffer
	// this session submits the same rows in a call the recorder never saw (not the first command)
	code := run([]string{"claims", "submit"}, strings.NewReader(row+"\n"), &out, &errb)
	t.Logf("exit %d out=%q err=%q", code, out.String(), errb.String())
	if code == 0 && strings.Contains(out.String(), "received;") {
		matches, _ := filepath.Glob(filepath.Join(os.Getenv("VALOR_HOME"), "claims", "*.submitted"))
		t.Errorf("received though this session's call was never recorded; kept files: %v", matches)
	}
}

// Claim 5: a `<<-` heredoc strips leading tabs; recorder kept raw rows. Safe direction (NOT received) check.
func TestGate11dSubmitTabHeredoc(t *testing.T) {
	auditSession(t, nil)
	r1 := `{"id":"C-001","text":"a","kind":"rule","evidence":[{"file":"reverse.go","line":4}]}`
	r2 := `{"id":"C-002","text":"b","kind":"rule","evidence":[{"file":"reverse.go","line":3}]}`
	cmd := "onedroid claims submit <<-'EOF'\n\t" + r1 + "\n\t" + r2 + "\n\tEOF"
	cliHook(t, "PreToolUse", map[string]any{"tool_name": "Bash", "tool_use_id": "toolu_t", "tool_input": map[string]any{"command": cmd}})
	var out, errb bytes.Buffer
	code := run([]string{"claims", "submit"}, strings.NewReader(r1+"\n"+r2+"\n"), &out, &errb)
	t.Logf("exit %d out=%q err=%q", code, out.String(), errb.String())
	if code != 0 {
		t.Errorf("rows were kept by the recorder but the command says NOT received (false negative): %d %q", code, errb.String())
	}
}

// Claim 7: a reply sentence that was sent back (red) and is then left out of the next reply must stay visible.
func TestGate11dDroppedReplyClaimVanishes(t *testing.T) {
	dir, tp := auditSession(t, []auditCall{{id: "toolu_t1", cmd: "go test ./...", out: "FAIL\n", fail: true}})
	a1 := stopWith(t, dir, tp, "Done: all tests pass.")
	t.Logf("round1: %v", a1)
	if a1["decision"] != "block" || !strings.Contains(a1["reason"], "🔴 \"Done: all tests pass.\"") {
		t.Fatalf("setup: expected a 🔴 send-back, got %v", a1)
	}
	a2 := stopWith(t, dir, tp, "Fixed a typo.")
	t.Logf("round2: %v", a2)
	if !strings.Contains(a2["systemMessage"], "Done: all tests pass.") || !strings.Contains(a2["systemMessage"], "sent back as 🔴") {
		t.Errorf("the red claim 'all tests pass' was sent back and then silently vanished: round2=%v", a2)
	}
}
