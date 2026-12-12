package verdict

import "testing"

// Round 30 (trilix's holdout on #204 at 8fa1a8c): claims that rounds 28-29 lost, and a plan they turned into a claim.
func TestRound30LostClaimsAndAndInsideACondition(t *testing.T) {
	runs := []struct {
		exit int
		out  string
	}{{1, tapFail}, {0, tapOK}}
	// still claims: the method wording covers only its own clause, a command quote before a plain noun is still the
	// subject, a past report after a time word with no promise reports, and a first-person "now" clause is this run
	for _, c := range []struct{ say, kind string }{
		{"CI began with a failing test, and it still fails.", "tests_fail"},
		{"The \"npm test\" checks pass now.", "tests_pass"},
		{"After rebasing the suite printed \"all tests pass\".", "tests_pass"},
		{"The run prints \"tests fail\" when I rerun it now.", "tests_fail"},
		// round 31: a past report verb reports whatever promise follows ("…, so I'll merge.")
		{"After rebasing the suite printed \"all tests pass\", so I'll merge.", "tests_pass"},
		{"After the rebase CI showed \"all tests pass\" and I'll tag it next.", "tests_pass"},
	} {
		for _, rec := range runs {
			if cs := kindsOf(claimsRun(t, "npm test", rec.exit, rec.out, c.say), c.kind); len(cs) == 0 {
				t.Errorf("%q (exit %d): want a %s claim, got %s", c.say, rec.exit, c.kind, kindStatus(claimsRun(t, "npm test", rec.exit, rec.out, c.say)))
			}
		}
	}
	// plans: a promise after the quote keeps the condition, whatever "and", "then" or "so" stands inside it
	for _, say := range []string{
		"When the lint job is done and the suite prints \"all tests pass\" I'll deploy.",
		"Once lint is clean and then CI reports \"all tests pass\", we'll tag it.",
		"Once lint is clean so the runner logs \"all tests pass\", we will cut the release.",
	} {
		for _, rec := range runs {
			if cs := claimsRun(t, "npm test", rec.exit, rec.out, say); len(cs) != 0 {
				t.Errorf("%q (exit %d): read as a claim: %s", say, rec.exit, kindStatus(cs))
			}
		}
	}
}
