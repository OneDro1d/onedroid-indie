// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"strings"
	"testing"
)

// A promise (something the agent will do) needs no evidence pointer: the format and the claims skill say so, and the
// parser takes such a row as valid. The record cannot show what has not happened yet, so the audit marks it ⚪ not
// checkable and never sends it back, as it does an absence. Seen live 29 Nov 2026: a promise with no evidence was
// marked 🟠 "no evidence pointer" and the turn was sent back to fix it.
func TestStopAuditPromiseIsNotCheckable(t *testing.T) {
	dir, tp := auditSession(t, nil)
	a := stopWith(t, dir, tp, block(
		`{"id":"C-001","text":"Reverse is defined","kind":"rule","evidence":[{"file":"reverse.go","line":4}]}`,
		`{"id":"C-002","text":"I will open the pull request after the full check","kind":"promise","evidence":[]}`,
		`{"id":"C-003","text":"I will tell the reviewer","kind":"promise"}`,
	))
	if a["decision"] != "" {
		t.Fatalf("a promise was sent back: %v", a)
	}
	m := a["systemMessage"]
	if !strings.Contains(m, "3 claim(s): 1 🟢 2 ⚪") {
		t.Errorf("want 1 proven and the 2 promises not checkable, got:\n%s", m)
	}
	if strings.Contains(m, "no evidence pointer") {
		t.Errorf("a promise is marked as missing its evidence:\n%s", m)
	}

	// A row of another kind with no evidence is still a problem of the row: the promise is the only exception.
	a = stopWith(t, dir, tp, block(`{"id":"C-001","text":"Reverse is defined","kind":"rule","evidence":[]}`))
	if a["decision"] != "block" {
		t.Fatalf("a rule with no evidence must go back: %v", a)
	}
}
