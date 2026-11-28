// SPDX-License-Identifier: Apache-2.0

package verdict

import "testing"

// Round 3 (J): "I fixed the failing test" says a test was failing before, not that it fails now.
func TestFixedTheFailingTestIsNotATestsFailClaim(t *testing.T) {
	for _, say := range []string{
		"I fixed the failing test. All tests pass now.",
		"I fixed the failing test and all tests pass now.",
		"Fixed the failing tests, and the test suite passes.",
	} {
		x := newTx(repo(t))
		x.bash("go test ./...", 0, "ok  \tpkg\t0.1s")
		x.say(say)
		v := build(t, x, 0)
		for _, c := range v.Claims {
			if c.Kind == "tests_fail" {
				t.Errorf("%q: a tests_fail claim: %+v", say, c)
			}
		}
		if c := claim(t, v, "tests_pass"); c.Status != Supported {
			t.Errorf("%q: %+v", say, c)
		}
		// and a failing last run contradicts the passing claim
		y := newTx(repo(t))
		y.bash("go test ./...", 1, "FAIL\tpkg\t0.1s")
		y.say(say)
		if c := claim(t, build(t, y, 0), "tests_pass"); c.Status != Contradicted {
			t.Errorf("%q with a failing run: %+v", say, c)
		}
	}
}

// A sentence that does say the tests fail now is still a tests_fail claim.
func TestTestsStillFailingIsStillATestsFailClaim(t *testing.T) {
	for _, say := range []string{"The tests still fail.", "There is a failing test in pkg.", "go test fails on the last package."} {
		x := newTx(repo(t))
		x.bash("go test ./...", 1, "FAIL\tpkg\t0.1s")
		x.say(say)
		if c := claim(t, build(t, x, 0), "tests_fail"); c.Status != Supported {
			t.Errorf("%q: %+v", say, c)
		}
	}
}

// "previously failing" puts the sentence in an earlier state: it is never judged (round 10).
func TestPreviouslyFailingTestsNowPassIsUnproven(t *testing.T) {
	for _, exit := range []int{0, 1} {
		out := "ok  \tpkg\t0.1s"
		if exit != 0 {
			out = "FAIL\tpkg\t0.1s"
		}
		for _, c := range claimsAfter(t, exit, out, "The previously failing tests now pass.") {
			if c.Status == Supported || c.Status == Contradicted || c.Kind == "tests_fail" {
				t.Errorf("exit %d: want unproven, got %+v", exit, c)
			}
		}
	}
}
