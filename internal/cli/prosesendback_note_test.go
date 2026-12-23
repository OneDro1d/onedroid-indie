// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"strings"
	"testing"
)

// Once the red claim that used up the send-backs is gone, a sentence that is only shown is not reported as one the
// agent was asked to fix.
func TestAShownSentenceIsNotReportedAsSentBack(t *testing.T) {
	dir, tp := auditSession(t, []auditCall{{id: "toolu_n", cmd: "go test ./internal/cli/", out: "ok  example.com/reverse/internal/cli\n"}})
	for i := 0; i < maxFixRounds; i++ {
		if a := stopWith(t, dir, tp, block(psGreen, psRed)); a["decision"] != "block" {
			t.Fatalf("setup: round %d is not sent back: %v", i+1, a)
		}
	}
	a := stopWith(t, dir, tp, "All tests pass.\n"+strings.TrimPrefix(block(psGreen), "Done.\n"))
	if a["decision"] == "block" || !strings.Contains(a["systemMessage"], "🟠 All tests pass.") {
		t.Fatalf("want the orange sentence shown: %v", a)
	}
	if strings.Contains(a["systemMessage"], "to fix these") {
		t.Errorf("the sentence was never sent back: %s", a["systemMessage"])
	}
}
