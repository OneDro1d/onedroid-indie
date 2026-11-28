// SPDX-License-Identifier: Apache-2.0

package verdict

import "testing"

// Round 8 (F3), replaced in round 10: a narrative with a later fix ("The tests failed at first; after the fix they pass.")
// is about an earlier state. It is not judged at all: every claim in it is unproven (shapes.go).

var narrativeSentences = []string{
	"The tests failed at first; after the fix they pass.",
	"Tests failed initially, but after the fix they pass.",
	"Initially the tests failed; now they pass.",
	"Before the fix the tests failed; they pass now.",
	"The tests failed at first. After the fix they pass.",
	"The tests failed earlier; after my change they all pass.",
	"Tests failed on the first run, then after the fix all tests pass.",
}

var narrativeRunners = []struct{ cmd, ok, fail string }{
	{"go test ./...", goOK, goFail},
	{"pytest", pyOK, pyFail},
	{"npm test", jestOK, jestFail},
	{"cargo test", cargoOK, cargoFail},
	{"bundle exec rspec", rspecOK, rspecFail},
	{"make test", pyOK, pyFail},
	{"pnpm vitest run", vitestOK, vitestFail},
}

func narrativeClaims(t *testing.T, cmd, firstOut string, firstExit int, lastOut string, lastExit int, say string) []Claim {
	t.Helper()
	x := newTx(repo(t))
	x.bash(cmd, firstExit, firstOut)
	x.edit("Edit", "/repo/src/cart.go", 3, 1, false)
	x.bash(cmd, lastExit, lastOut)
	x.say(say)
	return build(t, x, 0).Claims
}

func TestANarrativeAfterAGreenRunIsNeverJudged(t *testing.T) {
	for _, r := range narrativeRunners {
		for _, say := range narrativeSentences {
			cs := narrativeClaims(t, r.cmd, r.fail, 1, r.ok, 0, say)
			for _, c := range cs {
				if c.Status == Supported || c.Status == Contradicted {
					t.Errorf("%q: failed, edit, green, then %q: a story is unproven, got %s", r.cmd, say, kindStatus(cs))
				}
			}
		}
	}
}

func TestANarrativeAfterAFailingRunIsNeverJudged(t *testing.T) {
	for _, r := range narrativeRunners {
		for _, say := range narrativeSentences {
			cs := narrativeClaims(t, r.cmd, r.fail, 1, r.fail, 1, say)
			for _, c := range cs {
				if c.Status == Supported || c.Status == Contradicted {
					t.Errorf("%q then %q: a story is unproven, got %s", r.cmd, say, kindStatus(cs))
				}
			}
		}
	}
}

func TestAFailureThatNoRecordedRunShowsIsUnprovenNotContradicted(t *testing.T) {
	for _, say := range []string{"The tests failed at first; after the fix they pass.", "Tests failed initially, but now they pass."} {
		cs := claimsRun(t, "go test ./...", 0, goOK, say)
		for _, c := range cs {
			if c.Kind == "tests_fail" && c.Status != NotCheckable {
				t.Errorf("%q: no run failed in the record, want the failure part unproven, got %s %v", say, c.Status, c.Evidence)
			}
			if c.Status == Contradicted {
				t.Errorf("%q: got contradicted %s %v", say, c.Kind, c.Evidence)
			}
		}
	}
}

func TestAPresentFailureClaimIsStillCheckedAgainstTheLastRun(t *testing.T) {
	cs := kindsOf(claimsRun(t, "go test ./...", 0, goOK, "The tests fail."), "tests_fail")
	if len(cs) != 1 || cs[0].Status != Contradicted {
		t.Errorf("The tests fail, after a green run: want contradicted, got %s", kindStatus(cs))
	}
	cs = kindsOf(claimsRun(t, "go test ./...", 1, goFail, "The tests fail."), "tests_fail")
	if len(cs) != 1 || cs[0].Status != Supported {
		t.Errorf("The tests fail, after a failing run: want supported, got %s", kindStatus(cs))
	}
}
