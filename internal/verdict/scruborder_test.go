// SPDX-License-Identifier: Apache-2.0

package verdict

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

// #31's round-4 check, N1: Scrub walked a map's keys in Go's random order, so with a redactor whose result depends on
// what it read before (the hook guard's own-key budget, nearly spent: the next text gets main's search, not the slow
// one), which tools_used name was redacted varied run to run (one of 8 lost a glued key, 8 distinct results in 40
// runs). The keys are walked in sorted order: the same input gives the same verdict. Every key here is made up.
func TestScrubWalksMapKeysInOneOrder(t *testing.T) {
	const key = "pww_Zr4Qm8Tx2Lk9Wb6N"
	// a redactor with a budget left for one more text: the first string holding the key that it reads is redacted,
	// the later ones are not
	budgeted := func() Redact {
		left := 1
		return func(s string) string {
			if strings.Contains(s, key) && left > 0 {
				left--
				return strings.ReplaceAll(s, key, "[REDACTED:own-key]")
			}
			return s
		}
	}
	tools := func() map[string]int {
		m := map[string]int{}
		for i := 0; i < 8; i++ {
			m[fmt.Sprintf("mcp__srv%d_%s__get", 7-i, key)] = i + 1
		}
		return m
	}
	var first string
	seen := map[string]bool{}
	for run := 0; run < 40; run++ {
		v := Verdict{Tools: tools()}
		Scrub(&v, budgeted())
		b, _ := json.Marshal(v.Tools)
		seen[string(b)] = true
		if run == 0 {
			first = string(b)
		}
	}
	if len(seen) != 1 {
		t.Fatalf("40 scrubs of one verdict gave %d different tools_used", len(seen))
	}
	// sorted: the first name in order is the one read first
	if want := `"mcp__srv0_[REDACTED:own-key]__get":8`; !strings.Contains(first, want) {
		t.Errorf("the name redacted is not the first in sorted order: %s", strings.ReplaceAll(first, key, "<key>"))
	}
}
