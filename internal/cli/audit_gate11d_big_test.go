// SPDX-License-Identifier: Apache-2.0

// Adversarial cases from the third independent check of PR #11 (gate11d, 20 Nov), each red before its fix.

package cli

import (
	"os"
	"strings"
	"testing"
	"time"

	"github.com/OneDro1d/onedroid-indie/internal/verdict"
)

// Claim 3: the verdict saved at an earlier turn end must not be reused when this Stop builds none.
func TestGate11dStaleVerdictNotReused(t *testing.T) {
	dir, tp := auditSession(t, []auditCall{{id: "toolu_t1", cmd: "go test ./...", out: "FAIL\n", fail: true}})
	a1 := stopWith(t, dir, tp, "Done: all tests pass.")
	if a1["decision"] != "block" {
		t.Fatalf("setup: %v", a1)
	}
	time.Sleep(1100 * time.Millisecond)
	t.Setenv("VALOR_VERDICT", "off") // this Stop builds no verdict
	a2 := stopWith(t, dir, tp, "Fixed a typo.")
	t.Logf("second stop: %v", a2)
	// the sent-back sentence stays in view, marked as sent back (carryOpen); it must not be re-judged 🔴 from the old verdict
	if strings.Contains(a2["systemMessage"], "🔴 Done") || strings.Contains(a2["systemMessage"], "🔴 \"Done") || a2["decision"] == "block" {
		t.Errorf("an earlier turn's verdict was reused: %v", a2)
	}
}

// Control for the test below: same long command, transcript under the cap, must be green.
func TestGate11dLongCommandControl(t *testing.T) {
	long := "echo " + strings.Repeat("abcdefghij ", 60)
	out := strings.Repeat("abcdefghij ", 60) + "\n"
	dir, tp := auditSession(t, []auditCall{{id: "toolu_L1", cmd: long, out: out}})
	a := stopWith(t, dir, tp, block(g11Row("C-001", long, sha(out))))
	t.Logf("answer: %v", a)
	if a["decision"] == "block" {
		t.Errorf("control failed: %v", a)
	}
}

// Claim 8: an oversize transcript is read from the tail; a LONG command (summary cut in the record) must still be green.
func TestGate11dBigTranscriptLongCommand(t *testing.T) {
	long := "echo " + strings.Repeat("abcdefghij ", 60) // about 660 chars: the record's summary cuts it
	out := strings.Repeat("abcdefghij ", 60) + "\n"
	h := sha(out)
	dir, tp := auditSession(t, []auditCall{{id: "toolu_L1", cmd: long, out: out}})
	old := verdict.MaxTranscriptBytes
	verdict.MaxTranscriptBytes = 8 << 10
	defer func() { verdict.MaxTranscriptBytes = old }()
	b, _ := os.ReadFile(tp)
	pad := strings.Repeat(`{"type":"user","message":{"role":"user","content":"`+strings.Repeat("x", 200)+`"}}`+"\n", 100)
	os.WriteFile(tp, append([]byte(pad), b...), 0o600)
	a := stopWith(t, dir, tp, block(g11Row("C-001", long, h)))
	t.Logf("answer: %v", a)
	if a["decision"] == "block" {
		t.Errorf("FALSE ORANGE: an honest hash of a long command is sent back when the transcript exceeds the cap: %v", a)
	}
}
