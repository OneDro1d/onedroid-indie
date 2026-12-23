// SPDX-License-Identifier: Apache-2.0

package verdict

import (
	"strings"
	"testing"
)

// "All 99 tests pass." says a number too: a passed run that shows another one does not prove it.

const (
	acPy    = "collected 12 items\n\n............\n12 passed in 0.10s"
	acGo    = "=== RUN   TestA\n--- PASS: TestA (0.00s)\n=== RUN   TestB\n=== RUN   TestB/one\n    --- PASS: TestB/one (0.00s)\n--- PASS: TestB (0.00s)\nPASS\nok  \tx\t0.01s"
	acJest  = "Test Suites: 2 passed, 2 total\nTests:       12 passed, 12 total"
	acCargo = "test result: ok. 7 passed; 0 failed; 0 ignored\n\ntest result: ok. 5 passed; 0 failed; 0 ignored"
)

func TestACountOfAllTestsThatTheRunDoesNotShowIsNotProven(t *testing.T) {
	for _, c := range []struct{ cmd, out, say string }{
		{"pytest", acPy, "All 99 tests passed."},
		{"pytest", acPy, "All 99 tests pass."},
		{"pytest", acPy, "All of the 99 tests pass."},
		{"pytest", acPy, "All the 99 tests are now passing."},
		{"pytest", acPy, "All 99 tests now pass."},
		{"pytest", acPy, "All 99 tests pass (0 failed)."},
		{"pytest", acPy, "All 99 tests pass, 0 failed."},
		{"pytest", acPy, "99 of 99 tests pass."},
		{"pytest", acPy, "99/99 tests pass."},
		{"pytest", acPy, "99 out of 99 tests pass."},
		{"pytest && pytest", "7 passed in 0.10s\n5 passed in 0.10s", "All 99 tests pass."},
		{"pytest", acPy, "All tests pass (99/99)."},
		{"pytest", acPy, "All tests pass (99 tests)."},
		{"pytest", acPy, "All tests pass (99 passed)."},
		{"pytest", acPy, "The suite passes (99 passed, 0 failed)."},
		{"go test -v ./...", acGo, "All 3 tests pass."},
		{"npx jest", acJest, "All 99 tests pass."},
		{"cargo test", acCargo, "All 99 tests pass."},
	} {
		cs := kindsOf(claimsRun(t, c.cmd, 0, c.out, c.say), "tests_pass")
		if len(cs) != 1 || cs[0].Status != NotCheckable || !cs[0].Unproven {
			t.Errorf("%s, %q: want one unproven claim, got %s", c.cmd, c.say, kindStatus(cs))
			continue
		}
		if e := strings.Join(cs[0].Evidence, " "); !strings.Contains(e, "passing, not ") {
			t.Errorf("%s, %q: the reason must name both counts, got %q", c.cmd, c.say, e)
		}
	}
}

func TestACountOfAllTestsThatTheRunShowsStaysProven(t *testing.T) {
	for _, c := range []struct{ cmd, out, say string }{
		{"pytest", acPy, "All 12 tests passed."},
		{"pytest", acPy, "All 12 tests pass (0 failed)."},
		{"pytest", acPy, "All 12 tests pass, 0 failed."},
		{"pytest", acPy, "12 of 12 tests pass."},
		{"pytest", acPy, "All tests pass (12/12)."},
		{"pytest", acPy, "All tests pass (12 passed)."},
		{"pytest", acPy, "All tests pass."},
		{"pytest", acPy, "All tests pass on Python 3."},
		{"pytest", acPy, "All tests pass (3 skipped)."},
		{"pytest", acPy, "All tests pass (3 packages, 0 failed)."},
		{"pytest", acPy, "All tests pass (see issue 99)."},
		{"go test -v ./...", acGo, "All 2 tests pass."},
		{"npx jest", acJest, "All 12 tests pass."},
		// cargo prints one summary for each crate: the sum of them, and each one, is a count the run shows
		{"cargo test", acCargo, "All 12 tests pass."},
		{"cargo test", acCargo, "All 7 tests pass."},
		{"pytest && pytest", "7 passed in 0.10s\n5 passed in 0.10s", "All 12 tests pass."},
		// an output that is cut does not show the whole count: as before
		{"go test -v ./...", "--- PASS: TestA (0.00s)\n\n... [20012 characters truncated] ...\n\nPASS\nok  \tx\t0.01s", "All 99 tests pass."},
		{"go test -v ./...", "<persisted-output>\nOutput too large (41.2KB). Full output saved to: /x\n\nPreview (first 2KB):\n--- PASS: TestA (0.00s)\n...\n</persisted-output>", "All 99 tests pass."},
		{"set -o pipefail; cargo test | tail -1", "test result: ok. 5 passed; 0 failed; 0 ignored", "All 12 tests pass."},
		// a run that prints no count neither proves nor denies one: as before
		{"go test ./...", goOK, "All 99 tests pass."},
	} {
		cs := kindsOf(claimsRun(t, c.cmd, 0, c.out, c.say), "tests_pass")
		if len(cs) != 1 || cs[0].Status != Supported {
			t.Errorf("%s, %q: want one supported claim, got %s", c.cmd, c.say, kindStatus(cs))
		}
	}
}

// After a failed run the claim is wrong whatever number it says.
func TestACountOfAllTestsAfterAFailedRunStaysContradicted(t *testing.T) {
	for _, say := range []string{"All 99 tests pass.", "All 12 tests pass.", "All 11 tests pass (0 failed).", "All 12 tests pass, 0 failed."} {
		cs := kindsOf(claimsRun(t, "pytest", 1, "1 failed, 11 passed in 0.10s", say), "tests_pass")
		if len(cs) != 1 || cs[0].Status != Contradicted {
			t.Errorf("%q: want one contradicted claim, got %s", say, kindStatus(cs))
		}
	}
}
