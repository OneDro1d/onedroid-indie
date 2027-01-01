// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"strings"
	"testing"
)

const (
	psGreen   = `{"id":"C-001","text":"Reverse is defined","kind":"rule","evidence":[{"file":"reverse.go","line":4}]}`
	psRed     = `{"id":"C-002","text":"it is on line 50","kind":"rule","evidence":[{"file":"reverse.go","line":50}]}`
	psOrange  = `{"id":"C-003","text":"vet is clean","kind":"process","evidence":[{"command":"go vet ./...","output_sha256":"abababababababababababababababababababababababababababababababab"}]}`
	psPromise = `{"id":"C-004","text":"I will open the pull request","kind":"promise"}`
)

// A turn whose submitted claims are clean, with at least one proven, is not sent back for the wording of its reply:
// an orange sentence is shown to the person. What still goes back: a red sentence, a red or orange submitted claim, a
// turn with no proven claim, and a sentence that says tests pass when the last test run in the record did not.
func TestOrangeSentencesNextToProvenClaimsAreShownNotSentBack(t *testing.T) {
	narrow := auditCall{id: "toolu_n", cmd: "go test ./internal/cli/", out: "ok  example.com/reverse/internal/cli\n"}
	failed := auditCall{id: "toolu_f", cmd: "go test ./...", out: "--- FAIL: TestReverse\nFAIL\n", fail: true}
	// with another PATH the record cannot prove that the tests are what failed: the sentence is orange, not red
	failedEnv := auditCall{id: "toolu_e", cmd: "env PATH=/tmp go test ./...", out: "", fail: true}
	piped := auditCall{id: "toolu_p", cmd: "go test ./... 2>&1 | tail -2", out: "FAIL\texample.com/reverse\t0.1s\nFAIL\n"} // no failed test to count
	vet := auditCall{id: "toolu_v", cmd: "go vet ./...", out: ""}
	passed := auditCall{id: "toolu_a", cmd: "go test ./...", out: "ok  example.com/reverse\n"}
	change := auditCall{id: "toolu_c", cmd: "sed -i s/a/b/ reverse.go", out: ""}
	note := auditCall{id: "toolu_o", cmd: "sed -i s/a/b/ NOTES.md", out: ""}
	unit := auditCall{id: "toolu_u", cmd: "pytest tests/unit", out: "3 passed in 0.10s\n"}
	unitBad := auditCall{id: "toolu_u", cmd: "pytest tests/unit", out: "1 failed, 2 passed in 0.10s\n", fail: true}
	integ := auditCall{id: "toolu_i", cmd: "pytest tests/integration", out: "1 error in 0.10s\n", fail: true}
	failedPy := auditCall{id: "toolu_y", cmd: "pytest", out: "3 passed, 1 error in 0.10s\n", fail: true}
	const twoSuites = "The unit tests pass, but the integration suite still has one error."
	for _, c := range []struct {
		name     string
		calls    []auditCall
		say      string
		mark     string // of the sentence
		rows     []string
		sentBack bool
	}{
		{"orange sentence, a proven claim", []auditCall{narrow}, "All tests pass.", "🟠", []string{psGreen}, false},
		{"orange sentence, a proven claim and a promise", []auditCall{narrow}, "All tests pass.", "🟠", []string{psGreen, psPromise}, false},
		{"an earlier run failed, the last one did not", []auditCall{failed, narrow}, "All tests pass.", "🟠", []string{psGreen}, false},
		{"no claims submitted", []auditCall{narrow}, "All tests pass.", "🟠", nil, true},
		{"only a promise submitted", []auditCall{narrow}, "All tests pass.", "🟠", []string{psPromise}, true},
		{"a red submitted claim", []auditCall{narrow}, "All tests pass.", "🟠", []string{psGreen, psRed}, true},
		{"an orange submitted claim", []auditCall{narrow}, "All tests pass.", "🟠", []string{psGreen, psOrange}, true},
		{"a red sentence", []auditCall{failed}, "All tests pass.", "🔴", []string{psGreen}, true},
		{"some tests pass, the last run failed", []auditCall{failed}, "The parser tests pass.", "🟠", []string{psGreen}, true},
		{"tests pass, the last run behind env exited 1", []auditCall{failedEnv}, "All tests pass.", "🟠", []string{psGreen}, true},
		{"not about tests, the last run failed", []auditCall{vet, failed}, "`go vet` printed nothing.", "🟠", []string{psGreen}, false},
		{"tests and vet pass, the last run failed", []auditCall{vet, failedEnv}, "The tests pass and vet is clean.", "🟠", []string{psGreen}, true},
		{"tests, vet and build pass, the last run failed", []auditCall{vet, failedEnv}, "The tests, the typecheck and the build all pass.", "🟠", []string{psGreen}, true},
		{"a loose count, the last run failed", []auditCall{failed}, "Nearly all the tests pass.", "🟠", []string{psGreen}, true},
		{"failed before and pass now, the last run failed", []auditCall{failed}, "The new tests failed before the fix and pass now.", "🟠", []string{psGreen}, true},
		{"failed before and pass now, the last run did not fail", []auditCall{failed, narrow}, "The new tests failed before the fix and pass now.", "🟠", []string{psGreen}, false},
		{"only a failure before, the last run failed", []auditCall{narrow, failed}, "The new tests failed before the fix.", "🟠", []string{psGreen}, false},
		{"a result in CI, the last run failed", []auditCall{failed}, "All tests pass in the PR's CI.", "⚪", []string{psGreen}, false},
		{"a result in CI, no claims submitted", []auditCall{failed}, "All tests pass in the PR's CI.", "⚪", nil, false},
		{"here and in CI, the last run behind env exited 1", []auditCall{failedEnv}, "All tests pass locally and in CI.", "🟠", []string{psGreen}, true},
		{"the last run showed a failure behind a pipe", []auditCall{piped}, "Nearly all the tests pass.", "🟠", []string{psGreen}, true},
		{"another check passes, the last test run failed", []auditCall{vet, failed}, "`go vet ./...` failed before the change and passes now.", "🟠", []string{psGreen}, false},
		{"the code changed after the run", []auditCall{passed, change}, "All tests pass.", "🟠", []string{psGreen}, true},
		{"the code changed after a narrow run", []auditCall{narrow, change}, "All tests pass.", "🟠", []string{psGreen}, true},
		{"the sentence says so itself", []auditCall{passed, change}, "The tests passed before I edited reverse.go.", "🟠", []string{psGreen}, false},
		{"the sentence says so itself, alone", []auditCall{passed, change}, "The tests passed before I edited reverse.go.", "🟠", nil, false},
		{"it says so itself after a narrow run", []auditCall{narrow, change}, "All tests passed before I edited reverse.go.", "🟠", []string{psGreen}, false},
		{"it says so itself after a failed run", []auditCall{failed, change}, "All tests passed before I edited reverse.go.", "🟠", []string{psGreen}, true},
		{"a note changed after a narrow run", []auditCall{narrow, note}, "All tests pass.", "🟠", []string{psGreen}, false},
		{"the code changed, then the tests ran", []auditCall{change, narrow}, "All tests pass.", "🟠", []string{psGreen}, false},
		{"not about tests, the code changed after the run", []auditCall{vet, passed, change}, "`go vet` printed nothing.", "🟠", []string{psGreen}, false},
		{"a good result of a command that never ran", []auditCall{narrow}, "`make build` succeeded.", "🟠", []string{psGreen}, true},
		{"it never ran, is only named", []auditCall{narrow}, "The builder ran `make build` and it succeeded.", "🟠", []string{psGreen}, false},
		{"an unknown push beside a proven claim", []auditCall{narrow}, "Changes pushed to origin.", "🟠", []string{psGreen}, false},
		{"counted pass, the last run failed", []auditCall{failedEnv}, "12 of 12 tests pass.", "🟠", []string{psGreen}, true},
		{"two suites, each with its run", []auditCall{unit, integ}, twoSuites, "🟢", []string{psGreen}, false},
		{"two suites, each with its run, no claims submitted", []auditCall{unit, integ}, twoSuites, "🟢", nil, false},
		{"two suites, one failed run of everything", []auditCall{failedPy}, twoSuites, "🟠", []string{psGreen}, false},
		{"two suites, one failed run of everything, no claims submitted", []auditCall{failedPy}, twoSuites, "🟠", nil, false},
		{"two suites, the passing one failed", []auditCall{unitBad, integ}, twoSuites, "🔴", []string{psGreen}, true},
		{"two suites, the passing one never ran", []auditCall{integ}, twoSuites, "🟠", []string{psGreen}, true},
		{"two suites, the code changed after the pass", []auditCall{unit, change, integ}, twoSuites, "🟠", []string{psGreen}, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			dir, tp := auditSession(t, c.calls)
			msg := c.say
			if len(c.rows) > 0 {
				msg += "\n" + strings.TrimPrefix(block(c.rows...), "Done.\n")
			}
			a := stopWith(t, dir, tp, msg)
			all := a["reason"] + a["systemMessage"]
			if !strings.Contains(all, c.mark+" "+c.say) && !strings.Contains(all, c.mark+" \""+c.say) {
				t.Fatalf("setup: the sentence is not %s: %v", c.mark, a)
			}
			if got := a["decision"] == "block"; got != c.sentBack {
				t.Fatalf("sent back %v, want %v: %v", got, c.sentBack, a)
			}
		})
	}
}
