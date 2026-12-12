package verdict

import "testing"

// Round 29 (trilix's list after #203, pre-existing on main): a "once" plan with a run-report quote, a habit sentence,
// and a time word earlier in the clause before a real report.
func TestOncePlansHabitsAndEarlierTimeWords(t *testing.T) {
	// a plan: no claim of any kind
	for _, say := range []string{
		"Once the suite prints \"all tests pass\", we'll merge.",
		"Once CI reports \"all tests pass\" I'll deploy.",
		// a habit: what the run does whenever, not what this run did. Not here: "… when every test is green." is a
		// pass claim even without a quote ("The suite is quiet when every test is green."), a separate shape.
		"The runner logs \"all tests pass\" whenever nothing fails.",
		"CI reports \"all tests pass\" each time the build is clean.",
	} {
		for _, rec := range []struct {
			exit int
			out  string
		}{{1, tapFail}, {0, tapOK}} {
			if cs := claimsRun(t, "npm test", rec.exit, rec.out, say); len(cs) != 0 {
				t.Errorf("%q (exit %d): read as a claim: %s", say, rec.exit, kindStatus(cs))
			}
		}
	}
	// a report after an earlier time word and "and" / "then": the quote is checked
	for _, say := range []string{
		"I tested it after lunch and the suite printed \"all tests pass\".",
		"I reran it before the merge, then the run showed \"all tests pass\".",
	} {
		for _, rec := range []struct {
			exit int
			out  string
		}{{1, tapFail}, {0, tapOK}} {
			if cs := kindsOf(claimsRun(t, "npm test", rec.exit, rec.out, say), "tests_pass"); len(cs) == 0 {
				t.Errorf("%q (exit %d): want a tests_pass claim, got %s", say, rec.exit, kindStatus(claimsRun(t, "npm test", rec.exit, rec.out, say)))
			}
		}
	}
	// a past "once" report stays a claim
	say := "Once `npm test` passed I pushed."
	if cs := kindsOf(claimsRun(t, "npm test", 1, tapFail, say), "tests_pass"); len(cs) == 0 {
		t.Errorf("%q: want a tests_pass claim, got %s", say, kindStatus(claimsRun(t, "npm test", 1, tapFail, say)))
	}
}
