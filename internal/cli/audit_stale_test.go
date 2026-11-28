// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"encoding/json"
	"strings"
	"testing"
)

// The reply's sentences are audited from the verdict saved at this Stop. When this Stop built none (no transcript
// path, the verdict turned off, a transcript too large), the one saved at an earlier turn end is not this turn's:
// auditing it again would send the agent back for words it did not write now.
func TestStopAuditIgnoresAnEarlierTurnsVerdict(t *testing.T) {
	dir, tp := auditSession(t, []auditCall{{id: "toolu_t1", cmd: "go test ./...", out: "--- FAIL: TestReverse\nFAIL\n", fail: true}})
	if a := stopWith(t, dir, tp, "All tests pass."); !strings.Contains(a["reason"]+a["systemMessage"], "All tests pass.") {
		t.Fatalf("turn 1: want the false sentence audited, got %v", a)
	}
	cliHook(t, "UserPromptSubmit", map[string]any{"prompt": "thanks"})
	out := cliHook(t, "Stop", map[string]any{"last_assistant_message": "You're welcome.", "cwd": dir}) // no transcript_path
	if strings.Contains(out, "All tests pass.") {
		m := map[string]string{}
		json.Unmarshal([]byte(out), &m)
		t.Fatalf("turn 2 re-audited turn 1's sentence: %v", m)
	}
}
