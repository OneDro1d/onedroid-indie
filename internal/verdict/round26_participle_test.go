package verdict

import "testing"

// Round 26 (trilix's follow-ups on #201, pre-existing on main): an edit participle used as an adjective is not an
// edit verb. "printed the corrected "…" line" says the run printed the line; "removed the corrected "…" line"
// still withdraws it.
func TestAnEditParticipleAsAnAdjective(t *testing.T) {
	// (a) a determiner then an edit participle right before the quote, after a verb of printing: a claim
	// a possessive, an edit participle, a noun and a verb, then "the" before the quote: a claim (without "the", a
	// reporting verb before the quote makes it someone else's words, reMentionVerb, unchanged)
	for _, say := range []string{
		"The run printed the corrected \"all tests pass\" line.",
		"The log shows the edited \"all tests pass\" line.",
		"npm test gave the rewritten \"tests pass\" row.",
		"My rewritten parser prints the \"all tests pass\" line.",
		"Their replaced runner logs the \"all tests pass\" line.",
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
	// the same participle after an edit verb is an adjective of the withdrawn words: still a withdrawal
	for _, say := range []string{
		"I removed the corrected \"all tests pass\" line.",
		"I deleted the edited \"all tests pass\" row.",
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
}
