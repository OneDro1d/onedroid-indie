// SPDX-License-Identifier: Apache-2.0

package verdict

import (
	"strings"
	"testing"
)

// Round 13 (onedroid-social-media-manager, 11 Dec 2026, on v0.6.24): three sentence-reading bugs.
//   - "The hook now counts `npm --prefix <dir> test` as a test run." is about the hook: "a test run" is a noun, not a
//     sentence saying the command ran. It was checked as "I ran `npm --prefix <dir> test`".
//   - "I take back one thing I said last turn: that the hook now counts `X` as a test run." withdraws a claim; it was
//     checked as one.
//   - A cited command with a placeholder, `npm --prefix <dir> test`, read <dir> as a redirection, so the real folder of
//     the run became an "extra argument".

const prefixRun = "npm --prefix /home/coder/code/onedro1d/onedroid-blog test"

func TestARunNamedAsANounIsNotARanClaim(t *testing.T) {
	for _, say := range []string{
		"The hook now counts `npm --prefix <dir> test` as a test run.",
		"The checker treats `npm test` as a test run.",
		"`make lint` is not counted as the CI run.",
	} {
		if cs := kindsOf(claimsRun(t, prefixRun, 0, tapOK, say), "ran"); len(cs) != 0 {
			t.Errorf("%q: read as a ran claim: %s %v", say, kindStatus(cs), evidenceOf(cs))
		}
	}
	// a sentence that does say it ran is still a ran claim
	if cs := kindsOf(claimsRun(t, "npm test", 0, tapOK, "I ran `npm test`."), "ran"); len(cs) != 1 || cs[0].Status != Supported {
		t.Errorf("I ran `npm test`: want a supported ran claim, got %s", kindStatus(cs))
	}
}

func TestARetractionIsNotAClaim(t *testing.T) {
	for _, say := range []string{
		"I take back one thing I said last turn: that I ran `npm test`.",
		"I withdraw the claim that `npm test` passed.",
		"I retract that I ran `npm test` and it passed.",
	} {
		for _, c := range claimsRun(t, "npm test", 1, tapFail, say) {
			if c.Kind == "ran" {
				t.Errorf("%q: read as a ran claim: %s %v", say, c.Status, c.Evidence)
			}
		}
	}
}

func TestAPlaceholderInACitedCommandStandsForOneWord(t *testing.T) {
	cs := kindsOf(claimsRun(t, prefixRun, 0, tapOK, "I ran `npm --prefix <dir> test` and it passed."), "ran")
	if len(cs) != 1 || cs[0].Status != Supported {
		t.Fatalf("want a supported ran claim, got %s %v", kindStatus(cs), evidenceOf(cs))
	}
	if ev := strings.Join(cs[0].Evidence, " "); strings.Contains(ev, "extra arguments") {
		t.Fatalf("the placeholder's word is read as an extra argument: %s", ev)
	}
	// a placeholder stands for one word, never a flag: a run with a flag in its place does not match it
	cs = kindsOf(claimsRun(t, "npm --prefix --silent test", 0, tapOK, "I ran `npm --prefix <dir> test` and it passed."), "ran")
	if len(cs) == 1 && cs[0].Status == Supported {
		t.Fatalf("a flag matched the placeholder: %v", evidenceOf(cs))
	}
}
