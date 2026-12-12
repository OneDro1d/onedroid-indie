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
	// round 27b (trilix on #203): a run-report quote inside a time or condition clause is the plan's condition.
	// Not here: "Once the suite prints "…", we'll merge." is a claim on main too ("once" is in reGivenFact).
	for _, say := range []string{
		"When CI reports \"all tests pass\" I'll deploy.",
		"When CI reports \"all tests pass\", I'll deploy.",
		"As soon as the run shows \"all tests pass\" I'll tag it.",
		"After the build logs \"all tests pass\", please release it.",
		// round 27c (trilix on #203 at 3870bdf): a condition word in the middle of the clause
		"We merge only if the build shows \"tests pass\".",
		"I'll ship it if the run prints \"all tests pass\".",
		"We deploy when CI reports \"all tests pass\".",
	} {
		for _, rec := range []struct {
			exit int
			out  string
		}{{1, tapFail}, {0, tapOK}} {
			// a plan claims nothing of any kind (trilix's row came back as loose_quantity)
			if cs := claimsRun(t, "npm test", rec.exit, rec.out, say); len(cs) != 0 {
				t.Errorf("%q (exit %d): a plan read as a claim: %s", say, rec.exit, kindStatus(cs))
			}
		}
	}
	// a time clause before it does not make a report a plan
	say := "When I reran it, the suite printed \"all tests pass\"."
	if cs := kindsOf(claimsRun(t, "npm test", 0, tapOK, say), "tests_pass"); len(cs) == 0 {
		t.Errorf("%q: want a tests_pass claim, got %s", say, kindStatus(claimsRun(t, "npm test", 0, tapOK, say)))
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
