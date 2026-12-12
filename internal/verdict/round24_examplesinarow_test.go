// SPDX-License-Identifier: Apache-2.0

package verdict

import "testing"

// Round 24 (trilix, found by its own Stop check, 12 Dec 2026): two introduced examples in a row, after "; " or in the
// next sentence, were read as a mention only for the first: the second ("another example is "…"") was the writer's
// claim. Each introduced quote is a mention, wherever it stands.
func TestExamplesInARowAreMentions(t *testing.T) {
	for _, say := range []string{
		"One example is \"All tests pass.\"; another example is \"The tests pass.\".",
		"One example is \"Because tests pass, I'll merge.\"; another example is \"Actually tests pass.\".",
		"One example is \"All tests pass.\" Another example is \"The tests pass.\"",
		"Another example is \"The tests pass.\"",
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
	// the writer's own sentence after an example stays a claim
	for _, say := range []string{
		"One example is \"All tests pass.\" The tests pass.",
		"One example is \"All tests pass.\"; the tests pass now.",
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

// Round 24b (trilix on #199's merge): three more sentence adverbs before "tests" name no part, and a plan's lead may
// end in any short place phrase after its pass, or two joined by "and".
func TestMoreAdverbsAndPlacePhrasesInAPlan(t *testing.T) {
	for _, say := range []string{"Somehow tests pass.", "Altogether tests pass.", "Everywhere tests pass."} {
		got := false
		for _, c := range claimsRun(t, "npm test", 1, tapFail, say) {
			got = got || c.Status == Contradicted
		}
		if !got {
			t.Errorf("%q: want a contradicted claim after a failed run, got %s", say, kindStatus(claimsRun(t, "npm test", 1, tapFail, say)))
		}
	}
	for _, say := range []string{
		"When the tests pass on my machine I'll merge.",
		"Once the tests pass in CI and locally I'll merge.",
		"When the tests pass on the staging box, I'll merge.",
	} {
		for _, rec := range []struct {
			exit int
			out  string
		}{{1, tapFail}, {0, tapOK}} {
			if cs := claimsRun(t, "npm test", rec.exit, rec.out, say); len(cs) != 0 {
				t.Errorf("%q (exit %d): a plan read as a claim: %s %v", say, rec.exit, kindStatus(cs), evidenceOf(cs))
			}
		}
	}
}

// Round 24c (trilix's own Stop check on #199's merge): a quote that a noun for words follows ("the "all tests pass"
// sentence", "the "…" claim") names the words, it does not say them: "I withdrew the "all tests pass" sentence."
func TestAQuoteBeforeSentenceIsAMention(t *testing.T) {
	for _, say := range []string{
		"I withdrew the \"all tests pass\" sentence.",
		"What changed: I withdrew the \"full test suite passed\" sentence, restated it as a count of lines in the output file.",
		"The \"tests pass\" claim is gone.",
		"I withdraw \"the tests pass\".",
	} {
		for _, rec := range []struct {
			exit int
			out  string
		}{{1, tapFail}, {0, tapOK}} {
			if cs := kindsOf(claimsRun(t, "npm test", rec.exit, rec.out, say), "tests_pass"); len(cs) != 0 {
				t.Errorf("%q (exit %d): a named sentence read as a claim: %s %v", say, rec.exit, kindStatus(cs), evidenceOf(cs))
			}
		}
	}
	// the writer's own words with a quote that names a command stay a claim
	for _, say := range []string{"\"npm test\" passes now.", "The tests pass: \"ok 1\" sentence aside, all green."} {
		got := false
		for _, c := range claimsRun(t, "npm test", 1, tapFail, say) {
			got = got || c.Status == Contradicted
		}
		if !got {
			t.Errorf("%q: want a contradicted claim after a failed run, got %s", say, kindStatus(claimsRun(t, "npm test", 1, tapFail, say)))
		}
	}
}

// Round 24d (trilix on #200 item 3): a quote named as a line or claim is the writer's own claim when the run printed
// it ("it printed the "all tests pass" line") or the writer says it holds ("The "all tests pass" claim is true.").
func TestAPrintedLineOrATrueClaimStaysAClaim(t *testing.T) {
	for _, say := range []string{
		"I ran npm test and it printed the \"all tests pass\" line.",
		"`npm test` printed the \"all tests pass\" line.",
		"The \"all tests pass\" claim is true.",
		"The output showed the \"all tests pass\" line.",
		"The \"tests pass\" claim still holds.",
		// round 24e (trilix on #200 at 9757b26): any other way of saying the output had the line
		"I saw the \"all tests pass\" line in the output.",
		"The \"all tests pass\" line is in the log.",
		"Its output had the \"all tests pass\" line.",
	} {
		if cs := kindsOf(claimsRun(t, "npm test", 1, tapFail, say), "tests_pass"); len(cs) == 0 || cs[0].Status != Contradicted {
			t.Errorf("%q: want tests_pass contradicted after a failed run, got %s", say, kindStatus(claimsRun(t, "npm test", 1, tapFail, say)))
		}
		if cs := kindsOf(claimsRun(t, "npm test", 0, tapOK, say), "tests_pass"); len(cs) == 0 || cs[0].Status != Supported {
			t.Errorf("%q: want tests_pass supported after a passing run, got %s", say, kindStatus(claimsRun(t, "npm test", 0, tapOK, say)))
		}
	}
	// a withdrawal stays a mention even with a print verb later in the sentence
	say := "I withdrew the \"all tests pass\" line that the summary printed."
	if cs := kindsOf(claimsRun(t, "npm test", 1, tapFail, say), "tests_pass"); len(cs) != 0 {
		t.Errorf("%q: a withdrawn line read as a claim: %s", say, kindStatus(cs))
	}
}

// Round 24d minor (trilix on #200): two more no-ly adverbs, and a place phrase of four words in a plan.
func TestOvernightAndALongerPlacePhrase(t *testing.T) {
	for _, say := range []string{"Overnight tests pass.", "Hereafter tests pass."} {
		got := false
		for _, c := range claimsRun(t, "npm test", 1, tapFail, say) {
			got = got || c.Status == Contradicted
		}
		if !got {
			t.Errorf("%q: want a contradicted claim after a failed run, got %s", say, kindStatus(claimsRun(t, "npm test", 1, tapFail, say)))
		}
	}
	// known limit (PRODUCT.md): a comma list of places ("on Linux, macOS and Windows") splits the plan into clauses
	for _, say := range []string{
		"When the tests pass on both Linux and macOS I'll tag it.",
	} {
		if cs := claimsRun(t, "npm test", 1, tapFail, say); len(cs) != 0 {
			t.Errorf("%q: a plan read as a claim: %s", say, kindStatus(cs))
		}
	}
	// a report with a place list stays a claim
	say := "Now the tests pass on Linux, macOS and Windows."
	if cs := kindsOf(claimsRun(t, "npm test", 1, tapFail, say), "tests_pass"); len(cs) == 0 || cs[0].Status != Contradicted {
		t.Errorf("%q: want tests_pass contradicted after a failed run, got %s", say, kindStatus(claimsRun(t, "npm test", 1, tapFail, say)))
	}
}

// Round 24e (trilix on #200 at 9757b26): a quote that a noun for words follows is a mention only when an editing or
// withdrawal word governs it; these say what happened to the words.
func TestANamedQuoteIsAMentionOnlyWhenEdited(t *testing.T) {
	for _, say := range []string{
		"I took back the \"all tests pass\" claim.",
		"I retracted the \"all tests pass\" line.",
		"Strike the \"all tests pass\" line.",
		"I dropped the \"all tests pass\" bullet.",
		"I reworded the \"all tests pass\" sentence.",
		"I deleted the \"all tests pass\" row.",
		"The \"all tests pass\" sentence was removed.",
		"I retracted my \"all tests pass\" claim.",
	} {
		if cs := kindsOf(claimsRun(t, "npm test", 1, tapFail, say), "tests_pass"); len(cs) != 0 {
			t.Errorf("%q: an edited sentence read as a claim: %s", say, kindStatus(cs))
		}
	}
	// round 24f (trilix on #200 at f6f58c6): the edit word must take the quote as its object; one that acts on
	// something else earlier in the sentence leaves the quote the writer's own
	for _, say := range []string{
		"I removed the flaky test, and the run printed the \"all tests pass\" line.",
		"I dropped the old fixture; the output has the \"all tests pass\" line.",
		"I rewrote the parser and saw the \"all tests pass\" line in the output.",
	} {
		if cs := kindsOf(claimsRun(t, "npm test", 1, tapFail, say), "tests_pass"); len(cs) == 0 {
			t.Errorf("%q: want a tests_pass claim after a failed run, got %s", say, kindStatus(claimsRun(t, "npm test", 1, tapFail, say)))
		}
		if cs := kindsOf(claimsRun(t, "npm test", 0, tapOK, say), "tests_pass"); len(cs) == 0 || cs[0].Status != Supported {
			t.Errorf("%q: want tests_pass supported after a passing run, got %s", say, kindStatus(claimsRun(t, "npm test", 0, tapOK, say)))
		}
	}
}
