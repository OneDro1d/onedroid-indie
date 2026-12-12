package verdict

import "testing"

// Round 27 (trilix on #201 follow-up (b)): a print/show/log verb whose subject is the run or its output ("The suite
// printed "…"") reports what the run printed: the writer's claim, checked. A person, agent or tool as the subject
// ("Talos wrote "…"", "the hook gives "…"") still quotes someone else's words.
func TestARunThatPrintedAQuoteIsAClaim(t *testing.T) {
	for _, say := range []string{
		"The suite printed \"all tests pass\" lines.",
		"The run showed \"all tests pass\".",
		"CI logged \"all tests pass\" for every job.",
		"The output gave \"all tests pass\".",
		"Our edited suite printed \"all tests pass\" lines.",
		"The build printed \"All tests pass.\" at the end.",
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
	// a person, agent or tool as the subject: someone else's words
	for _, say := range []string{
		"Talos wrote \"all tests pass\".",
		"The hook gives \"all tests pass\".",
		"The reviewer said \"all tests pass\".",
		"Claude printed \"all tests pass\" in its summary.",
	} {
		for _, rec := range []struct {
			exit int
			out  string
		}{{1, tapFail}, {0, tapOK}} {
			if cs := kindsOf(claimsRun(t, "npm test", rec.exit, rec.out, say), "tests_pass"); len(cs) != 0 {
				t.Errorf("%q (exit %d): someone else's words read as a claim: %s", say, rec.exit, kindStatus(cs))
			}
		}
	}
}
