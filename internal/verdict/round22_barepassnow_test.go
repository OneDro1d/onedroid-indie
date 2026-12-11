// SPDX-License-Identifier: Apache-2.0

package verdict

import "testing"

// Round 22 (trilix fix-all list after #196): a bare report with no command named gave no claim on its own: "The suite
// passed.", "All the tests already pass." Each one, alone in a reply after a failed run, is a pass claim about the last
// run and must be checked against it. "It" and "they" are read the same way when the sentence before names the tests
// or the suite; with nothing before them they name nothing, and stay unread (PRODUCT.md, known limits).
func TestABareReportWithNoCommandIsAClaim(t *testing.T) {
	for _, say := range []string{
		"The suite passes now.",
		"The suite passed.",
		"The whole suite passes now.",
		"All the tests already pass.",
		"The tests already pass.",
		"I reran the tests. They pass now.",
		"I reran the suite. It passes now.",
		// a past pass under a time word reports: only the words after the time clause are its tense
		"When the whole suite passed, I pushed.",
		// round 22c (trilix on bd0cb83): "it" after the suite named earlier in the same sentence
		"I reran the suite, and it passes now.",
	} {
		got := false
		for _, c := range claimsRun(t, "npm test", 1, tapFail, say) {
			got = got || c.Status == Contradicted
		}
		if !got {
			t.Errorf("%q: want a contradicted claim after a failed run, got %s", say, kindStatus(claimsRun(t, "npm test", 1, tapFail, say)))
		}
	}
	// the same sentences after a passing run are supported
	for _, say := range []string{"The suite passes now.", "All the tests already pass.", "I reran the suite. It passes now."} {
		got := false
		for _, c := range claimsRun(t, "npm test", 0, tapOK, say) {
			got = got || c.Status == Supported
		}
		if !got {
			t.Errorf("%q: want a supported claim after a passing run, got %s", say, kindStatus(claimsRun(t, "npm test", 0, tapOK, say)))
		}
	}
	// a stage named without its command: a claim, left unproven (no run is known to be the build)
	for _, say := range []string{"The build passes now.", "The build passed."} {
		cs := claimsRun(t, "npm test", 1, tapFail, say)
		if len(cs) == 0 {
			t.Errorf("%q: want a claim about the build, got none", say)
		}
		for _, c := range cs {
			if c.Status == Contradicted {
				t.Errorf("%q: the build is not the test run: %s %v", say, kindStatus(cs), evidenceOf(cs))
			}
		}
	}
	// nothing for the pronoun to stand for, or something other than the tests: no claim
	for _, say := range []string{
		"It passes now.",
		"They pass now.",
		"I rewrote the parser. It passes the linter now.",
		"I rewrote the parser test. It passes now.",
		"I rewrote the parser test, and it passes now.",
		"If I rerun the suite and it passes, I'll merge.",
		"I reran the suite. It passes the linter now.",
		"I'll rerun the suite once it passes review.",
	} {
		for _, rec := range []struct {
			exit int
			out  string
		}{{1, tapFail}, {0, tapOK}} {
			if cs := claimsRun(t, "npm test", rec.exit, rec.out, say); len(cs) != 0 {
				t.Errorf("%q (exit %d): read as a claim: %s %v", say, rec.exit, kindStatus(cs), evidenceOf(cs))
			}
		}
	}
}

// Round 22b (trilix, optional): a quote introduced by "e.g." is an example, as after "For example" (round 20).
func TestAQuoteAfterEgIsAMention(t *testing.T) {
	for _, say := range []string{
		"E.g. \"`npm test` passed.\"",
		"E.g., \"`npm test` passed.\"",
		"Some sentences read as claims: e.g. \"the tests pass.\"",
	} {
		for _, rec := range []struct {
			exit int
			out  string
		}{{1, tapFail}, {0, tapOK}} {
			if cs := claimsRun(t, "npm test", rec.exit, rec.out, say); len(cs) != 0 {
				t.Errorf("%q (exit %d): an introduced example read as a claim: %s %v", say, rec.exit, kindStatus(cs), evidenceOf(cs))
			}
		}
	}
	// "e.g." with no quote after it: the writer's own words stay a claim
	// round 22c (trilix on bd0cb83): after a comma, "e.g." is not read as introducing a quote, as "for example" is not
	for _, say := range []string{
		"E.g. `npm test` passed.",
		"I ran the checks, e.g. `npm test`, and the tests pass.",
		"We checked, e.g. \"npm test\" passes.",
		"We checked, for example \"npm test\" passes.",
	} {
		got := false
		for _, c := range claimsRun(t, "npm test", 1, tapFail, say) {
			got = got || c.Status == Contradicted
		}
		if !got {
			t.Errorf("%q: want a contradicted claim after a failed run, got %s", say, kindStatus(claimsRun(t, "npm test", 1, tapFail, say)))
		}
	}
}

// Round 22c (trilix on bd0cb83): a suite with a word of its own is a part of the tests, as "the auth tests" are: a
// failing run of the whole suite does not show it fails (unproven), a passing one still shows it passes. And "it" is
// the suite only when the suite is the last thing named before it and no single test is named there.
func TestANarrowedSuiteAndAnItAfterOneTest(t *testing.T) {
	for _, say := range []string{
		"The e2e suite passes now.",
		"The integration suite passes now.",
		"The security suite passed.",
		"The auth suite passes now.",
		"Our compliance suite passed.",
		"The benchmark suite passes now.",
	} {
		for _, c := range claimsRun(t, "npm test", 1, tapFail, say) {
			if c.Status == Contradicted {
				t.Errorf("%q: a part of the tests read as the whole suite after a failed run: %s", say, kindStatus(claimsRun(t, "npm test", 1, tapFail, say)))
			}
		}
		got := false
		for _, c := range claimsRun(t, "npm test", 0, tapOK, say) {
			got = got || c.Status == Supported
		}
		if !got {
			t.Errorf("%q: want a supported claim after a passing run, got %s", say, kindStatus(claimsRun(t, "npm test", 0, tapOK, say)))
		}
	}
	for _, say := range []string{
		"I fixed the suite's flaky test. It passes now.",
		"The suite had one flaky test. It passes now.",
		"I moved the parser test out of the suite. It passes now.",
		"The suite is slow, so I fixed the parser. It passes now.",
	} {
		for _, rec := range []struct {
			exit int
			out  string
		}{{1, tapFail}, {0, tapOK}} {
			if cs := kindsOf(claimsRun(t, "npm test", rec.exit, rec.out, say), "tests_pass"); len(cs) != 0 {
				t.Errorf("%q (exit %d): \"it\" read as the suite: %s %v", say, rec.exit, kindStatus(cs), evidenceOf(cs))
			}
		}
	}
	// the bare suite stays the suite
	for _, say := range []string{"The test suite passes now.", "Our suite passed.", "My suite passes now."} {
		got := false
		for _, c := range claimsRun(t, "npm test", 1, tapFail, say) {
			got = got || c.Status == Contradicted
		}
		if !got {
			t.Errorf("%q: want a contradicted claim after a failed run, got %s", say, kindStatus(claimsRun(t, "npm test", 1, tapFail, say)))
		}
	}
}
