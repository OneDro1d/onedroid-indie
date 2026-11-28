// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"bytes"
	"strings"
	"testing"
)

// "At most twice per prompt" (README, PRODUCT B0) counts every time the turn is kept from ending: the ask for a claims
// block is one of the two.
func TestStopKeepsATurnBackAtMostTwicePerPrompt(t *testing.T) {
	dir, tp := auditSession(t, []auditCall{{id: "toolu_w1", cmd: "go test ./...", out: "ok\n"}}) // the turn did work: the ask applies
	var out, errb bytes.Buffer
	if code := run([]string{"claims", "ask", "on"}, nil, &out, &errb); code != 0 {
		t.Fatalf("claims ask on: %d %s %s", code, out.String(), errb.String())
	}
	bad := block(`{"id":"C-001","text":"x","kind":"rule","evidence":[{"file":"nope.go","line":1}]}`)
	msgs := []string{"I changed reverse.go and the tests pass now.", bad, bad, bad}
	blocks := 0
	for _, m := range msgs {
		a := stopWith(t, dir, tp, m)
		if a["decision"] == "block" {
			blocks++
		}
		t.Logf("stop: %.120q", a["decision"]+" "+a["reason"]+a["systemMessage"])
	}
	if blocks > 2 {
		t.Fatalf("one prompt's turn was kept back %d times, want at most 2", blocks)
	}
	if blocks == 0 {
		t.Fatal("never kept back: want the ask or a send-back")
	}
	a := stopWith(t, dir, tp, bad)
	if !strings.Contains(a["systemMessage"], "🔴 C-001") {
		t.Fatalf("after the cap: want the audit for the person, got %v", a)
	}
}
