// SPDX-License-Identifier: Apache-2.0

// Adversarial cases from the third independent check of PR #11 (gate11d, 20 Nov), each red before its fix.

package cli

import "testing"

// Claim 2(b): the hash must be of what the CITED command printed, not of a longer call that contains it.
func TestGate11dLongerCallIsNotTheCitedCommand(t *testing.T) {
	out := "hello\nworld\n"
	dir, tp := auditSession(t, []auditCall{{id: "toolu_m1", cmd: "echo hello; echo world", out: out}})
	a := stopWith(t, dir, tp, block(g11Row("C-001", "echo hello", sha(out))))
	t.Logf("answer: %v", a)
	if a["decision"] != "block" {
		t.Errorf("hash of a longer call was accepted for the cited command: %v", a)
	}
}
