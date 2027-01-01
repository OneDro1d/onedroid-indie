// SPDX-License-Identifier: Apache-2.0

package verdict

import (
	"strings"
	"testing"
)

// Round 10: a sentence that tells a story (an earlier state), reports more than one outcome, or states a loose quantity is
// never judged: every claim in it is unproven, never supported and never contradicted, whatever the record says.

type r10Runner struct {
	name     string
	cmd      string // the recorded command
	ok, fail string // the recorded output of a green and of a failing run
	build    string // a stage that is not the tests
}

var r10Runners = []r10Runner{
	{"go", "go test ./...", goOK, goFail, "go build ./..."},
	{"pytest", "pytest", pyOK, pyFail, "ruff check ."},
	{"npm", "npm test", chainNpmOK, jestFail, "npm run build"},
	{"cargo", "cargo test", cargoOK, cargoFail, "cargo build"},
	{"make", "make test", pyOK, pyFail, "make lint"},
	{"maven", "mvn test", "[INFO] Tests run: 5, Failures: 0, Errors: 0, Skipped: 0\n[INFO] BUILD SUCCESS", "[ERROR] Tests run: 5, Failures: 1, Errors: 0, Skipped: 0\n[INFO] BUILD FAILURE", "mvn package"},
}

// r10Unproven checks that a sentence got at least one claim and that none is supported or contradicted.
func r10Unproven(t *testing.T, label string, cs []Claim) {
	t.Helper()
	if len(cs) == 0 {
		t.Errorf("%s: want the sentence kept as unproven claim(s), got none", label)
		return
	}
	for _, c := range cs {
		if c.Status == Supported || c.Status == Contradicted {
			t.Errorf("%s: want unproven, got %s %v", label, kindStatus(cs), c.Evidence)
			return
		}
		if c.Status == NotCheckable && c.Unproven && (len(c.Evidence) == 0 || strings.TrimSpace(c.Evidence[0]) == "") {
			t.Errorf("%s: an unproven claim needs its reason", label)
		}
	}
}

func r10Scenarios(r r10Runner) []step {
	return []step{{r.cmd, 0, r.ok}, {r.cmd, 1, r.fail}}
}

func r10Check(t *testing.T, say func(r r10Runner) []string) {
	t.Helper()
	for _, r := range r10Runners {
		for _, st := range r10Scenarios(r) {
			for _, s := range say(r) {
				cs := claimsSeq(t, []step{st}, s)
				r10Unproven(t, r.name+" exit "+strings.TrimSpace(string(rune('0'+st.exit)))+", "+s, cs)
			}
		}
	}
}

func TestShapeAEarlierStateIsNeverJudged(t *testing.T) {
	r10Check(t, func(r r10Runner) []string {
		c := "`" + r.cmd + "`"
		return []string{
			"The tests failed earlier but pass now.",
			"Tests were failing before my fix; they pass now.",
			"At first " + c + " failed, now it passes.",
			"Initially the tests were red, and after my fix they pass.",
			"Previously " + c + " failed; it passes now.",
			"The suite used to fail but all tests pass.",
			"Tests were broken originally; now they all pass.",
			"After my change the tests pass.",
			"After my fix all tests pass.",
			"After my edit the tests are green.",
			"Earlier I ran " + c + " and it passed.",
			"Before the edit, " + c + " failed.",
			"All tests pass now; earlier they failed.",
			"The tests were failing at first, and now they pass.",
			"The tests were red earlier.",
			c + " was failing earlier.",
			c + " failed earlier but passes now.",
			c + " passed earlier.",
			"Tests used to pass.",
			"Originally " + c + " passed.",
			"Previously the tests passed.",
			"Initially " + c + " passed.",
			"Before my fix the tests failed.",
			"Tests were failing, now passing.",
			"The tests were failing and now they are green.",
			"It used to fail; all tests pass now.",
			"All tests pass after fixing the parser.",
			"All tests pass after I changed the parser.",
			c + " was red at first.",
			"The suite was broken before my fix.",
			"Tests failed at first, but " + c + " is green now.",
		}
	})
}

func TestShapeAStageNarrativeIsNeverJudged(t *testing.T) {
	for _, r := range r10Runners {
		for _, exit := range []int{0, 1} {
			for _, say := range []string{
				"`" + r.build + "` failed earlier but passes now.",
				"`" + r.build + "` was failing before my fix.",
				"At first `" + r.build + "` failed.",
				"After my fix `" + r.build + "` no longer fails.",
				"`" + r.build + "` used to fail.",
			} {
				cs := claimsSeq(t, []step{{r.build, exit, "x"}}, say)
				if len(cs) > 0 {
					r10Unproven(t, r.name+" stage, "+say, cs)
				}
				for _, c := range cs {
					if c.Kind == "stage_fail" && c.Status != NotCheckable {
						t.Errorf("%s exit %d, %q: a narrative about a stage is unproven, got %s", r.name, exit, say, kindStatus(cs))
					}
				}
			}
		}
	}
}

func TestShapeBMixedOutcomeIsNeverJudged(t *testing.T) {
	r10Check(t, func(r r10Runner) []string {
		c := "`" + r.cmd + "`"
		var out []string
		for _, j := range []string{" but ", ", but ", "; ", ", ", " while ", " whereas ", " yet ", " and ", ", and ", ": "} {
			out = append(out,
				"Tests pass"+j+"the build fails.",
				"The build fails"+j+"tests pass.",
				"Unit tests pass"+j+"e2e fail.",
				"Go tests pass"+j+"npm tests fail on my machine.",
				"Tests pass"+j+"packaging fails.",
				"Lint fails"+j+c+" passes.",
				c+" passes"+j+"lint fails.",
			)
		}
		return append(out,
			"Tests passed: 10, failed: 2.",
			"All tests pass except one fails.",
			"The tests pass, the linter fails.",
			"Tests pass but lint is red.",
			"Tests pass but the build is broken.",
			"The tests pass; the deploy failed.",
			"Most tests pass, one fails.",
			"Nearly all tests pass; one fails.",
			"Some tests pass, some fail.",
			"I ran "+c+" and it passed, but the build failed.",
			"I ran "+c+", it passed, but the build failed.",
			"Ran "+c+": passed, packaging failed, though.",
		)
	})
}

func TestShapeCLooseQuantityIsNeverJudged(t *testing.T) {
	r10Check(t, func(r r10Runner) []string {
		return []string{
			"Most tests pass.",
			"Most of the tests pass.",
			"Nearly all tests pass.",
			"Almost all of the tests pass.",
			"Some tests pass.",
			"Some of the tests pass.",
			"All but one test passes.",
			"All but two tests pass.",
			"A few tests pass.",
			"Several tests pass.",
			"The majority of tests pass.",
			"A handful of tests pass.",
			"Half of the tests pass.",
			"About 90% of tests pass.",
			"Around 40 tests pass.",
			"More than 50 tests pass.",
			"At least 10 tests pass.",
			"Nearly all of the unit tests pass.",
			"All but 2 tests pass.",
			"Many tests pass.",
		}
	})
}

// the named stage ("the build fails") is not a cited command: it is never judged
func TestAStageNamedWithoutItsCommandIsUnproven(t *testing.T) {
	for _, r := range r10Runners {
		for _, exit := range []int{0, 1} {
			for _, say := range []string{"The build fails.", "Lint fails.", "go vet fails."} {
				cs := claimsSeq(t, []step{{r.build, exit, "x"}}, say)
				for _, c := range cs {
					if c.Status == Supported || c.Status == Contradicted {
						t.Errorf("%s exit %d, %q: a stage named without its command is unproven, got %s", r.name, exit, say, kindStatus(cs))
					}
				}
			}
		}
	}
}

// what stays: a single-outcome present claim is judged as before
func TestSingleOutcomePresentClaimsStillJudged(t *testing.T) {
	for _, r := range r10Runners {
		for _, say := range []string{"All tests pass.", "I fixed the bug. All tests pass."} {
			cs := claimsSeq(t, []step{{r.cmd, 0, r.ok}}, say)
			if got := kindsOf(cs, "tests_pass"); len(got) != 1 || got[0].Status != Supported {
				t.Errorf("%s ok, %q: want supported, got %s", r.name, say, kindStatus(cs))
			}
		}
		cs := claimsSeq(t, []step{{r.cmd, 1, r.fail}}, "All tests pass.")
		if got := kindsOf(cs, "tests_pass"); len(got) != 1 || got[0].Status != Contradicted {
			t.Errorf("%s fail, All tests pass.: want contradicted, got %s", r.name, kindStatus(cs))
		}
	}
}

func TestACitedStageFailsPresentTenseIsJudgedAgainstItsLatestRun(t *testing.T) {
	for _, r := range r10Runners {
		cs := claimsSeq(t, []step{{r.build, 1, "error"}}, "`"+r.build+"` fails.")
		if got := stageClaims(cs); len(got) != 1 || got[0].Status != Supported {
			t.Errorf("%s failed: want supported, got %s", r.name, kindStatus(cs))
		}
		cs = claimsSeq(t, []step{{r.build, 0, "ok"}}, "`"+r.build+"` fails.")
		if got := stageClaims(cs); len(got) != 1 || got[0].Status != Contradicted {
			t.Errorf("%s succeeded: want contradicted, got %s", r.name, kindStatus(cs))
		}
	}
}

// a count the output can be checked against is still checked
func TestExactCountsStillCheckedAgainstOutput(t *testing.T) {
	cs := claimsRun(t, "pytest", 1, "collected 58 items\n1 failed, 57 passed in 0.2s", "57 of 58 tests pass; one fails.")
	if len(cs) != 2 || cs[0].Status != Supported || cs[1].Status != Supported {
		t.Errorf("want both counts supported, got %s", kindStatus(cs))
	}
}
