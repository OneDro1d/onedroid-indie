package verdict

import "testing"

// Round 28: false alarms the Stop check raised on real replies (12 Dec). None of these sentences claims an outcome:
// a plan, a mention of a fail word inside quotes, or a fail word that names a kind of test in a report of work.
func TestStopFalseAlarmsOnPlansAndNounPhrases(t *testing.T) {
	for _, say := range []string{
		// a plan that names later stages beside the tests
		"After trilix reviews the PR, I'll do the next two items: the fix for the \"failing test\" false alarm, then the next release.",
		"Once the review is done, we'll cut the release and rerun the tests.",
		// a fail word inside a quote, beside a stage word
		"The next PR covers the \"failing test\" false alarm and the release notes.",
		// a fail word as a noun modifier in a report of work
		"I've fixed the four required items, each with a failing test first.",
		"I started with failing tests, then wrote the code.",
	} {
		for _, rec := range []struct {
			exit int
			out  string
		}{{0, tapOK}, {1, tapFail}} {
			// other claims in the sentence ("I've fixed the four required items") are read as before
			cs := claimsRun(t, "npm test", rec.exit, rec.out, say)
			if fails := kindsOf(cs, "tests_fail"); len(fails) != 0 {
				t.Errorf("%q (exit %d): read as a claim that the tests fail: %s", say, rec.exit, kindStatus(fails))
			}
		}
	}
	// real outcomes stay claims that the tests fail
	for _, say := range []string{
		"The build finished with failing tests.",
		"The tests are failing.",
	} {
		if cs := kindsOf(claimsRun(t, "npm test", 0, tapOK, say), "tests_fail"); len(cs) == 0 {
			t.Errorf("%q: want a tests_fail claim after a passing run, got %s", say, kindStatus(claimsRun(t, "npm test", 0, tapOK, say)))
		}
	}
}
