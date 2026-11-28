// SPDX-License-Identifier: Apache-2.0

package redact

import (
	"math/rand"
	"strings"
	"testing"
)

// The fourth check of #26, M12: no test needed a third pass, so a Redact that stops after one extra pass survived,
// though about 1 in 60 of that check's generated inputs needs one. This finds three such inputs from made-up fragments
// (a fixed seed) and
// requires Redact to reach the fixpoint for each: what redacting once more would not change.
func TestRedactRunsEveryPassItNeeds(t *testing.T) {
	frags := []string{"AKIA" + "AAAAAAAAAAAAAAAA", ".AKIA" + "AAAAAAAAAAAAAAAA", "aaaaaaaa", "aaaa.", "s://", "s://u:", "://",
		";:=-_./", ",;:=-_./,", "-_", "./", "=", "[REDACTED", "[REDACTED:", "[REDACTED:own-key", "own-key]",
		"[REDACTED:jwt];:=-_./", "token=aaaa.", "password=aaaa", "@h", "@db.local:5432/x", "postgres://app:",
		"api-key=", "Bearer ", "sk-ant-", "zq9Xk2LmPw7Rt4Vb", "password=", "secret="}
	r := rand.New(rand.NewSource(7))
	found := 0
	for i := 0; i < 400000 && found < 3; i++ {
		var b strings.Builder
		for j, n := 0, 1+r.Intn(8); j < n; j++ {
			b.WriteString(frags[r.Intn(len(frags))])
		}
		x := b.String()
		p1 := redactOnce(x)
		p2 := redactOnce(p1)
		if p1 == x || p2 == p1 || redactOnce(p2) == p2 {
			continue // needs fewer than three passes
		}
		found++
		fix := p2
		for k := 0; k < 64; k++ {
			next := redactOnce(fix)
			if next == fix {
				break
			}
			fix = next
		}
		if got := Redact(x); got != fix {
			t.Errorf("input %d (needs 3+ passes): Redact stopped before the fixpoint, %d bytes vs %d", i, len(got), len(fix))
		}
	}
	if found == 0 {
		t.Fatalf("setup: no input needing a third pass found")
	}
}
