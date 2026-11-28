// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The send-back count must persist, or the cap never holds and the agent is trapped: when it cannot be saved, the
// turn is reported, not sent back.
func TestStopAuditUnsavableRoundsNeverTraps(t *testing.T) {
	dir, tp := auditSession(t, nil)
	if err := os.WriteFile(filepath.Join(os.Getenv("VALOR_HOME"), "audits"), []byte("not a folder"), 0o600); err != nil {
		t.Fatal(err)
	}
	msg := block(`{"id":"C-001","text":"x","kind":"rule","evidence":[{"file":"nope.go","line":1}]}`)
	for i := 1; i <= 4; i++ {
		a := stopWith(t, dir, tp, msg)
		if a["decision"] == "block" {
			t.Fatalf("stop %d: sent back although the count cannot be saved: %v", i, a)
		}
		if !strings.Contains(a["systemMessage"], "🔴 C-001") || !strings.Contains(a["systemMessage"], "could not save") {
			t.Fatalf("stop %d: want the audit and why it was not sent back, got %v", i, a)
		}
	}
}

// A red or orange claim that was sent back does not vanish when the agent's next turn end carries no claims: it is
// still open. A claim left out of a new block is shown withdrawn, not dropped without a word.
func TestStopAuditSentBackClaimsStayVisible(t *testing.T) {
	dir, tp := auditSession(t, nil)
	red := `{"id":"C-002","text":"it is on line 50","kind":"rule","evidence":[{"file":"reverse.go","line":50}]}`
	green := `{"id":"C-001","text":"Reverse is defined","kind":"rule","evidence":[{"file":"reverse.go","line":4}]}`
	if a := stopWith(t, dir, tp, block(green, red)); a["decision"] != "block" {
		t.Fatalf("round 1: want a send-back, got %v", a)
	}
	// round 2: no block at all — C-002 is still open, so it goes back once more
	a := stopWith(t, dir, tp, "I looked again.")
	if a["decision"] != "block" || !strings.Contains(a["reason"], "🔴 C-002") || !strings.Contains(a["reason"], "not answered") {
		t.Fatalf("round 2 without a block: want C-002 still open and sent back, got %v", a)
	}
	// round 3: a block without C-002 — shown withdrawn
	a = stopWith(t, dir, tp, block(green))
	m := a["systemMessage"]
	if a["decision"] != "" || !strings.Contains(m, "⚪ C-002") || !strings.Contains(m, "withdrawn") || !strings.Contains(m, "🟢 C-001") {
		t.Fatalf("round 3: want C-001 green and C-002 shown withdrawn, got %v", a)
	}
	// a new prompt starts clean: nothing is carried over from the last one
	cliHook(t, "UserPromptSubmit", map[string]any{"prompt": "next"})
	if a := stopWith(t, dir, tp, "Nothing to claim."); strings.Contains(a["systemMessage"], "C-002") || strings.Contains(a["reason"], "C-002") {
		t.Fatalf("a new prompt carried an old claim: %v", a)
	}
}
