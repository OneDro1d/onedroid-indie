// SPDX-License-Identifier: Apache-2.0

package ui

import (
	"strings"
	"testing"
)

// The session page shows the witness's line as `onedroid claims` shows it at the turn end (cli/remotecheck.go text).
func TestAuditRemoteLineNamesTheMethodAndTheFailingTests(t *testing.T) {
	r := auditRemote{Outcome: "NOT_SUPPORTED", Finding: "tests-failed", Method: "tests.pass", Cached: true,
		Failing: []string{"example.com/rev.TestA", "example.com/rev.Test" + strings.Repeat("Long", 20)}, FailingMore: 3}
	got := r.line()
	for _, want := range []string{"witness: the cited test log shows failing tests, not a pass; the claim itself was not judged (tests.pass, failing: example.com/rev.TestA, example.com/rev.TestLong", "and 3 more", "cached"} {
		if !strings.Contains(got, want) {
			t.Errorf("line %q lacks %q", got, want)
		}
	}
	if strings.Contains(got, strings.Repeat("Long", 20)) {
		t.Errorf("a long name is not cut: %q", got)
	}
	if got := (auditRemote{Outcome: "SUPPORTED", Finding: "judged-supports"}).line(); got != "witness: SUPPORTED (judged-supports)" {
		t.Errorf("a judge.supports line changed: %q", got)
	}
}
