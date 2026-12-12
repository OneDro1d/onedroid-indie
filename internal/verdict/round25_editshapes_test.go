package verdict

import "testing"

// Round 25 (trilix's follow-up list on #200): more shapes of an edit word that takes a named quote as its object.
// Each of these withdraws the words; read as a claim, a passing run made them a false green.
func TestMoreEditShapesAreMentions(t *testing.T) {
	for _, say := range []string{
		// (a) adjectives between the edit word and the quote
		"I deleted the old \"all tests pass\" line.",
		"I removed the stale, wrong \"all tests pass\" bullet.",
		"I withdrew my earlier \"all tests pass\" claim.",
		// (b) an edit verb with a particle
		"I struck out the \"all tests pass\" line.",
		"I crossed out the \"all tests pass\" sentence.",
		"I took out the \"all tests pass\" row.",
		// (c) a quantifier
		"I removed both \"all tests pass\" lines.",
		"I deleted all three \"tests pass\" rows.",
		"I dropped every \"all tests pass\" bullet.",
		// (d) a split verb
		"I took the \"all tests pass\" claim back.",
		"We take the \"all tests pass\" sentence back.",
	} {
		for _, rec := range []struct {
			exit int
			out  string
		}{{1, tapFail}, {0, tapOK}} {
			if cs := kindsOf(claimsRun(t, "npm test", rec.exit, rec.out, say), "tests_pass"); len(cs) != 0 {
				t.Errorf("%q (exit %d): an edited sentence read as a claim: %s", say, rec.exit, kindStatus(cs))
			}
		}
	}
	// the same words with no edit word taking the quote stay the writer's own
	for _, say := range []string{
		"The run printed the old \"all tests pass\" line.",
		"I removed the flaky test, and the log has the usual \"all tests pass\" line.",
		"I took the build and saw the \"all tests pass\" line.",
		"I cut a release; both \"all tests pass\" lines are in the log.",
		"I fixed the parser, so the \"all tests pass\" line is back in the log.",
		// round 25b (trilix on #201): an edit participle that describes the subject, then a verb, is not a withdrawal
		"The rewritten tests print \"all tests pass\" lines.",
		"Edited fixtures now show \"tests pass\" rows.",
		"The edited suites show \"all tests pass\" lines.",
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
}
