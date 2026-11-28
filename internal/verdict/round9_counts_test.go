// SPDX-License-Identifier: Apache-2.0

package verdict

import "testing"

// Round 9 (item 4): counts with a failure. "57 of 58 tests pass; one fails." is not the claim that all the tests pass, and
// it is not contradicted by a run that failed: supported when the counts in the recorded output match, unproven otherwise.

const (
	pyOneFail    = "collected 58 items\n1 failed, 57 passed in 1.2s"
	jestOneFail  = "Tests:       1 failed, 57 passed, 58 total"
	cargoOneFail = "running 58 tests\ntest result: FAILED. 57 passed; 1 failed; 0 ignored"
)

var countRuns = []struct {
	cmd, out string
	exit     int
	counted  bool
}{
	{"pytest", pyOneFail, 1, true},
	{"npm test", jestOneFail, 1, true},
	{"cargo test", cargoOneFail, 101, true},
	{"go test ./...", goFail, 1, false},
	{"make test", pyOneFail, 2, true},
}

var countSentences = []string{
	"57 of 58 tests pass; one fails.",
	"57 of 58 tests pass, one fails.",
	"57 of 58 tests pass but one fails.",
	"57 of the 58 tests pass and 1 fails.",
	"57 out of 58 tests pass, while one test fails.",
	"57/58 tests pass; 1 test fails.",
	"57 of 58 tests pass. One fails.",
	"One test fails; 57 of 58 pass.",
	"57 of 58 tests are passing, one is failing.",
	"57 tests pass and 1 test fails.",
}

func TestACountWithAFailureIsNotContradictedByAFailedRun(t *testing.T) {
	for _, r := range countRuns {
		for _, say := range countSentences {
			for _, c := range claimsRun(t, r.cmd, r.exit, r.out, say) {
				if c.Status == Contradicted {
					t.Errorf("%q exit %d, then %q: contradicted %s %v", r.cmd, r.exit, say, c.Kind, c.Evidence)
				}
			}
		}
	}
}

func TestACountThatMatchesTheOutputIsSupported(t *testing.T) {
	for _, r := range countRuns {
		if !r.counted {
			continue
		}
		for _, say := range countSentences[:3] {
			cs := claimsRun(t, r.cmd, r.exit, r.out, say)
			if len(cs) == 0 {
				t.Errorf("%q then %q: no claim", r.cmd, say)
			}
			for _, c := range cs {
				if c.Status != Supported {
					t.Errorf("%q exit %d, then %q: counts match the output, want supported, got %s %v", r.cmd, r.exit, say, kindStatus(cs), c.Evidence)
				}
			}
		}
	}
}

func TestACountThatDoesNotMatchTheOutputIsNeverSupported(t *testing.T) {
	for _, r := range countRuns {
		for _, c := range []struct{ say, kind string }{
			{"50 of 58 tests pass; 8 fail.", "tests_pass"},
			{"50 of 58 tests pass; 8 fail.", "tests_fail"},
			{"57 of 58 tests pass; 3 fail.", "tests_fail"},
			{"57 of 60 tests pass; one fails.", "tests_pass"},
		} {
			for _, cl := range kindsOf(claimsRun(t, r.cmd, r.exit, r.out, c.say), c.kind) {
				if cl.Status == Supported {
					t.Errorf("%q exit %d, then %q: the %s count differs from the output, got supported %v", r.cmd, r.exit, c.say, c.kind, cl.Evidence)
				}
			}
		}
	}
}

// A sentence that says all of them pass is still checked as the whole suite.
func TestAllTheTestsPassIsStillContradictedByAFailedRun(t *testing.T) {
	for _, say := range []string{"58 of 58 tests pass.", "All 58 tests pass.", "All tests pass."} {
		cs := kindsOf(claimsRun(t, "pytest", 1, pyOneFail, say), "tests_pass")
		if len(cs) != 1 || cs[0].Status != Contradicted {
			t.Errorf("%q after one failure: want contradicted, got %s", say, kindStatus(cs))
		}
	}
}
