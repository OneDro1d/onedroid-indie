package verdict

import (
	"strings"
	"testing"
)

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
	// round 33: the relayed clause's failure is not mine, and one named test passing is not disproved by a failed run
	if cs := kindsOf(claimsRun(t, "npm test", 0, tapOK, "trilix reports 3 failing tests in its holdout, but all tests pass here."), "tests_fail"); len(cs) != 0 {
		t.Errorf("relayed clause read as my fail claim: %s", kindStatus(cs))
	}
	if cs := kindsOf(claimsRun(t, "npm test", 1, tapFail, "TestParse passes now."), "tests_pass"); strings.Contains(kindStatus(cs), "contradicted") {
		t.Errorf("one named test's pass contradicted by a failed run: %s", kindStatus(cs))
	}
	// round 34: a named test that failed before a fix is not failing now
	for _, rec := range runs {
		say := "TestParse failed before my fix and passes now."
		if cs := kindsOf(claimsRun(t, "npm test", rec.exit, rec.out, say), "tests_fail"); len(cs) != 0 {
			t.Errorf("%q (exit %d): read as a claim that the tests fail: %s", say, rec.exit, kindStatus(cs))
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
		// round 33 (trilix on 582f697): a run tool or a named party with no other-party marker is the writer's own run
		{"Vitest reports 3 failing tests.", "tests_fail"},
		{"Gradle says all tests pass.", "tests_pass"},
		{"Talos says the docs build is fine, and all tests pass now.", "tests_pass"},
		// only the relayed clause is dropped
		{"trilix reports 3 failing tests in its holdout, but all tests pass here.", "tests_pass"},
		// round 34: "its" after the run as the subject is the run's own side
		{"CI reports all tests pass on its side.", "tests_pass"},
		// an adverb after the auxiliary
		{"We started with a failing test, and it is still failing.", "tests_fail"},
	} {
		for _, rec := range runs {
			if cs := kindsOf(claimsRun(t, "npm test", rec.exit, rec.out, c.say), c.kind); len(cs) == 0 {
				t.Errorf("%q (exit %d): want a %s claim, got %s", c.say, rec.exit, c.kind, kindStatus(claimsRun(t, "npm test", rec.exit, rec.out, c.say)))
			}
		}
	}
}
