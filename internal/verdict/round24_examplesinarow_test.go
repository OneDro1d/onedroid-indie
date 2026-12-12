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
