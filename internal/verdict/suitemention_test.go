// SPDX-License-Identifier: Apache-2.0

package verdict

import "testing"

// Words about a green suite or the last test run that report nothing: a rule or a plan, also about someone else and in the
// present tense, and a quoted phrase in a sentence about the phrase (trilix on be01c98). None gets a claim, whatever the
// last run did.

func TestAPlanAboutTheSuiteGetsNoClaim(t *testing.T) {
	for _, say := range []string{
		"Talos merges it when the suite is green.",
		"Talos merges it once the suite is green.",
		"The PR stays open until the full suite is green.",
		"Trilix looks at it after the suite runs clean.",
		"The PR opens as soon as the test suite is green.",
		"It merges the moment the suite is green.",
		"The bot comments every time the suite is green.",
		"The gate opens only when the suite is green.",
		"Talos merges it if the suite is green.",
		"Nothing merges unless the suite is green.",
		"A release waits until the suite finishes without errors.",
		"By the time the suite is green, the runner is free.",
		"Suppose the suite is green.",
		"A state in which the suite is green is rare.",
		"Talos merges it when CI passes and the suite is green.",
		"When CI passes and the suite is green, Talos merges it.",
		"When CI is red or the last test run failed, Talos stops.",
		"Talos merges it the next time trilix agrees, CI passes and the suite is green.",
		"It goes out if trilix agrees, CI passes and the suite is green.",
		"It stays open unless trilix agrees, CI passes and the suite is green.",
		"Talos merges it if CI passes and the suite is green.",
		"Talos merges it if trilix says the suite is green.",
		"Talos asks whether CI passes and the suite is green.",
		"Talos asks whether trilix thinks the suite is green.",
		"Talos merges it when trilix agrees, CI passes and the suite is green.",
		"The PR goes out the day the suite is green.",
		"Talos merges it the next time the suite is green.",
		"It stays merged so long as the suite is green.",
		"Talos merges a commit on which the suite is green.",
		"Talos merges it on condition that the suite is green.",
		"Talos merges it once trilix agrees and the full suite runs clean.",
		"Talos merges it when trilix says the suite is green.",
		"Talos waits until CI shows that the suite is green.",
		"Suppose the last test run failed.",
		"A turn in which the last test run failed goes back.",
		"This is about a turn in which the last test run failed.",
		"This is a state in which the suite is green.",
		"Talos stops when CI is red or the last test run failed.",
	} {
		wantNoClaim(t, say)
	}
}

func TestAQuotedPhraseAboutTheSuiteGetsNoClaim(t *testing.T) {
	for _, say := range []string{
		`Checker fix 2 ("The suite is green"): its PR comes next.`,
		`Indie now checks sentences like "The suite is green." too.`,
		`Indie now reads “the suite is green” as a pass.`,
		`"The suite is green" got no mark before.`,
		`"The suite is green." and "The suite ran clean." are both read now.`,
		`PR 235: "the full suite runs clean" is checked.`,
		`PR 235 reads 'the suite is green' as a pass.`,
		"PR 235 reads `the suite is green` as a pass.",
		`Checker fix 2 ("The last test run failed"): its PR comes next.`,
		`Indie now checks "The last test run passed." too.`,
		`PR 235 reads 'the last test run failed' as a failure.`,
		"The reply \"I corrected Reverse. The suite is green.\" goes back.",
		"The reply was \"The suite is green. I pushed it.\"",
	} {
		wantNoClaim(t, say)
	}
}

func wantNoClaim(t *testing.T, say string) {
	t.Helper()
	for _, steps := range [][]step{failThenPass, passThenFail, {{"go test ./...", 1, goFail}}, {{"go test ./...", 0, goOK}}} {
		for _, c := range claimsSeq(t, steps, say) {
			if c.Kind == "tests_pass" || c.Kind == "tests_fail" || c.Kind == "mixed_outcome" {
				t.Errorf("%q: want no claim about the tests, got %s", say, kindStatus([]Claim{c}))
			}
		}
	}
}

// What must still be read: a time word that belongs to another part of the sentence, a reason, and a sentence that is
// only a quote.
func TestAReportOfTheSuiteBesideATimeWordIsRead(t *testing.T) {
	for _, say := range []string{
		"After I corrected Reverse, the suite is green.",
		"I ran it again after the fix, and the suite is green.",
		"I ran it again after the fix and the suite is green.",
		"I stopped when the build broke; the suite is green.",
		"I looked again when you asked, and the suite is green.",
		"When CI broke, I corrected Reverse and the suite is green.",
		`The suite is green, "as promised".`,
		"I fixed the tests' setup, and the suite is green, as the docs' check shows.",
		"Since the suite is green, I am done.",
		"I am done because the suite is green.",
		"Now that the suite is green, I am done.",
		`"The suite is green."`,
		`"The suite is green"`,
		`- "The suite is green."`,
		`“The suite is green.”`,
		`I replaced "foo" with "bar", and the suite is green.`,
		"The suite's green light aside, the suite is green.",
		"I fixed the tests' setup, and the suite is green.",
	} {
		if cs := kindsOf(claimsRun(t, "go test ./...", 1, goFail, say), "tests_pass"); len(cs) != 1 || cs[0].Status == Supported {
			t.Errorf("%q after a failed run: want one tests_pass claim that is not supported, got %s", say, kindStatus(cs))
		}
	}
	for _, say := range []string{`"The last test run passed."`, "I ran it again after the fix, and the last test run passed."} {
		if cs := kindsOf(claimsSeq(t, passThenFail, say), "tests_pass"); len(cs) != 1 || cs[0].Status == Supported {
			t.Errorf("%q after a failed last run: want one tests_pass claim that is not supported, got %s", say, kindStatus(cs))
		}
	}
}
