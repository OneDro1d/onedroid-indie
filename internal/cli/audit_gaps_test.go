// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"bytes"
	"strings"
	"testing"
	"time"

	"github.com/OneDro1d/onedroid-indie/internal/recorder"
)

// A turn whose claims are all grey (decided by a person) is not sent back: there is nothing the agent can fix.
func TestStopAuditGreyOnlyIsNotSentBack(t *testing.T) {
	dir, tp := auditSession(t, nil)
	a := stopWith(t, dir, tp, block(`{"id":"C-001","text":"no key in the file","kind":"negative","evidence":[{"file":"reverse.go","line":1}]}`))
	if a["decision"] == "block" || !strings.Contains(a["systemMessage"], "⚪ C-001") {
		t.Fatalf("grey only: want the audit, no send-back, got %v", a)
	}
}

// A cited command the kit refused never ran: red, not green.
func TestStopAuditRefusedCommandIsRed(t *testing.T) {
	dir, tp := auditSession(t, nil)
	key := "zq9-refused-own-key-1c4e7a2b9d3f5068"
	if err := recorder.AddKey(recorder.Store{Dir: recorderHome()}, "mine", key, time.Now()); err != nil {
		t.Fatal(err)
	}
	// the call carried the key, so it was refused whole: its `go build` part never ran either
	cmd := "export K=" + key + " && go build ./..."
	if out := cliHook(t, "PreToolUse", map[string]any{"tool_name": "Bash", "tool_use_id": "toolu_r1", "tool_input": map[string]any{"command": cmd}}); !strings.Contains(out, "deny") {
		t.Fatalf("the call was not refused: %q", out)
	}
	a := stopWith(t, dir, tp, block(`{"id":"C-001","text":"it builds","kind":"process","evidence":[{"command":"go build ./...","output_sha256":"`+strings.Repeat("ab", 32)+`"}]}`))
	if !strings.Contains(a["reason"], "🔴 C-001") || !strings.Contains(a["reason"], "refused by the kit") {
		t.Fatalf("a refused command: want red, got %v", a)
	}
	if strings.Contains(a["reason"], key) {
		t.Fatal("the send-back carries the developer's own key")
	}
}

// With the ask on, the agent is told at session start how to hand over its claims (additionalContext).
func TestSessionStartTellsTheAgentWhenTheAskIsOn(t *testing.T) {
	auditSession(t, nil)
	var out, errb bytes.Buffer
	if code := run([]string{"claims", "ask", "on"}, nil, &out, &errb); code != 0 {
		t.Fatalf("claims ask on: %d %s", code, errb.String())
	}
	got := cliHook(t, "SessionStart", map[string]any{"source": "startup"})
	if !strings.Contains(got, `"additionalContext"`) || !strings.Contains(got, "onedroid claims submit") {
		t.Fatalf("SessionStart with the ask on: %q", got)
	}
	run([]string{"claims", "ask", "off"}, nil, &out, &errb)
	if got := cliHook(t, "SessionStart", map[string]any{"source": "startup"}); strings.Contains(got, "additionalContext") {
		t.Fatalf("SessionStart with the ask off: %q", got)
	}
}

// Rows submitted for one prompt's turn are not the next prompt's claims.
func TestSubmittedClaimsAreForgottenAtANewPrompt(t *testing.T) {
	sub := "onedroid claims submit <<'EOF'\n" + `{"id":"C-001","text":"old row","kind":"rule","evidence":[{"file":"reverse.go","line":4}]}` + "\nEOF"
	dir, tp := auditSession(t, []auditCall{{id: "toolu_s1", cmd: sub, out: "ok"}})
	cliHook(t, "UserPromptSubmit", map[string]any{"prompt": "something else"})
	if a := stopWith(t, dir, tp, "Done."); strings.Contains(a["systemMessage"]+a["reason"], "old row") {
		t.Fatalf("a row submitted for the last prompt was audited for this one: %v", a)
	}
}

// Two session ids that differ only in a character a file name cannot hold get two files.
func TestAuditFileNamesDoNotCollide(t *testing.T) {
	s := recorder.Store{Dir: t.TempDir()}
	if a, b := auditFile(s, "a/b", ".jsonl"), auditFile(s, "a_b", ".jsonl"); a == b {
		t.Fatalf("one file for two sessions: %s", a)
	}
	if got := auditFile(s, "aaaaaaaa-1111-2222-3333-444444444444", ".jsonl"); !strings.HasSuffix(got, "aaaaaaaa-1111-2222-3333-444444444444.jsonl") {
		t.Fatalf("a plain session id changed its file name: %s", got)
	}
}
