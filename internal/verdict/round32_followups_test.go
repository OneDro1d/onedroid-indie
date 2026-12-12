package verdict

import "testing"

// Round 32: the follow-ups after v0.6.30 (trilix's (a) and (b) on #204, and two shapes pre-existing on main).
func TestRound32PresentPromisesMethodWordsRelaysAndNamedTests(t *testing.T) {
	runs := []struct {
		exit int
		out  string
	}{{1, tapFail}, {0, tapOK}}
	// no tests claim of any kind
	for _, say := range []string{
		// (a) a plain present-tense promise after the quote keeps the condition
		"Once lint is clean so the runner logs \"all tests pass\", we tag it.",
		"When the lint job is done and CI reports \"all tests pass\", I merge.",
		// another agent's report of its own run is its claim, not mine
		"trilix reports 3 failing tests in its holdout.",
		"The reviewer says two tests fail on its machine.",
	} {
		for _, rec := range runs {
			cs := claimsRun(t, "npm test", rec.exit, rec.out, say)
			if got := append(kindsOf(cs, "tests_pass"), kindsOf(cs, "tests_fail")...); len(got) != 0 {
				t.Errorf("%q (exit %d): read as a tests claim: %s", say, rec.exit, kindStatus(got))
			}
		}
	}
	// (b) a later fail word with no subject of its own stays part of the method
	say := "I started with a failing test, saw it fail, then made it pass."
	for _, rec := range runs {
		if cs := kindsOf(claimsRun(t, "npm test", rec.exit, rec.out, say), "tests_fail"); len(cs) != 0 {
			t.Errorf("%q (exit %d): read as a claim that the tests fail: %s", say, rec.exit, kindStatus(cs))
		}
	}
	// still claims
	for _, c := range []struct{ say, kind string }{
		{"CI began with a failing test, and it still fails.", "tests_fail"},
		{"After rebasing the suite printed \"all tests pass\", so I'll merge.", "tests_pass"},
		// a quoted test name before "is still failing" is the subject, not a mention
		{"\"TestParse\" is still failing.", "tests_fail"},
		{"The test \"TestParse\" is still failing.", "tests_fail"},
		{"TestParse is still failing.", "tests_fail"},
	} {
		for _, rec := range runs {
			if cs := kindsOf(claimsRun(t, "npm test", rec.exit, rec.out, c.say), c.kind); len(cs) == 0 {
				t.Errorf("%q (exit %d): want a %s claim, got %s", c.say, rec.exit, c.kind, kindStatus(claimsRun(t, "npm test", rec.exit, rec.out, c.say)))
			}
		}
	}
}
