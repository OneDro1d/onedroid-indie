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

// trilix's gate of #170 (R1, two rounds): a retraction withdraws only an explicit "that" object. A claim anywhere else in
// the sentence, before the retraction or after it, in any phrasing, is still read; the retraction's own words ("what I
// said earlier") are not part of it. Every sentence below must give a contradicted claim: silence is the one outcome a
// false claim must never get.
func TestARetractionDoesNotHideANewClaimBesideIt(t *testing.T) {
	for _, say := range []string{
		"I take back what I said earlier and I ran `npm test` and it passed.",
		"I take back what I said and I ran `npm test` and it passed.",
		"I retract the figure; I ran `npm test` and it passed.",
		"I take back the earlier number; I ran `npm test` and it passed.",
		"I no longer claim the docs are done, but I ran `npm test` and it passed.",
		"I withdraw my earlier note, and `npm test` passed.",
		"I ran `npm test` and it passed, and I take back what I said about the docs.",
		"`npm test` passed and I no longer claim the docs are done.",
		"I take back what I said — I ran `npm test` and it passed.",
		"I take back what I said and then I ran `npm test` and it passed.",
		"I take back what I said, then ran `npm test` and it passed.",
		"I take back what I said and ran `npm test` and it passed.",
		"I take back what I said: I ran `npm test` and it passed.",
		"I retract that the docs are done; I ran `npm test` and it passed.",
		"I ran `npm test` and it passed, and I retract that the docs are done.",
	} {
		cs := claimsRun(t, "npm test", 1, tapFail, say)
		got := false
		for _, c := range cs {
			if c.Status == Contradicted {
				got = true
			}
			if c.Status == Supported {
				t.Errorf("%q: %s supported after a failed run: %v", say, c.Kind, c.Evidence)
			}
		}
		if !got {
			t.Errorf("%q: no contradicted claim (got %s)", say, kindStatus(cs))
		}
	}
	// ", and that …" continues the retracted object
	for _, c := range claimsRun(t, "npm test", 1, tapFail, "I retract that I ran `make lint`, and that `npm test` passed.") {
		if c.Kind == "ran" || c.Kind == "tests_pass" {
			t.Errorf("a retracted \", and that\" object read as a claim: %s %s %v", c.Kind, c.Status, c.Evidence)
		}
	}
}

// trilix's gate of #170 (round 3): a "that" object ends wherever a new clause can begin, never only at a fixed list of
// breaks. "I retract that the docs are done <connective> I ran `npm test` and it passed." must keep the ran-claim for
// every connective, and a pure retraction must still claim nothing.
func TestARetractionObjectEndsWhereANewClauseCanBegin(t *testing.T) {
	for _, conn := range []string{
		":", ";", ",", " —", " –", " -", " (", " because", " since", " so", " while", " although", " though", " as",
		" whereas", " after", " before", " when", " once", " yet", " or", " plus", " and", " and then", " but", " then",
		" and so", " hence", " thus", " therefore", " however", " meanwhile", " and you can see", " and also", "",
		// several words (round 4): their "that" is part of the connective, not the object's "and that"
		" in that", " so that", " now that", " given that", " seeing that", " provided that", " considering that",
		" in case", " as long as", " as soon as", " even though", " even if", " in addition", " besides", " because that",
	} {
		say := "I retract that the docs are done" + conn + " I ran `npm test` and it passed."
		cs := claimsRun(t, "npm test", 1, tapFail, say)
		got := false
		for _, c := range cs {
			if c.Status == Contradicted {
				got = true
			}
			if c.Status == Supported {
				t.Errorf("%q: %s supported after a failed run: %v", say, c.Kind, c.Evidence)
			}
		}
		// "before I ran X" places the run earlier, and "you can see" reads as conditional: both are read (never
		// silent), as unproven, the same as without the retraction
		if conn == " before" || conn == " and you can see" {
			got = len(cs) > 0
		}
		if !got {
			t.Errorf("%q: no contradicted claim (got %s)", say, kindStatus(cs))
		}
	}
	// a command in a later stretch of the object is read too, cited or not ("… are done and `npm test` passed", round 4:
	// "… and npm test passed", "… and the tests passed")
	for _, say := range []string{
		"I retract that the docs are done and `npm test` passed.",
		"I withdraw the statement that the docs are done & `npm test` passed.",
		"I retract that the docs are done and npm test passed.",
		"I retract that the docs are done and the tests passed.",
		"I withdraw the claim that the docs are done & npm test passed.",
	} {
		got := false
		for _, c := range claimsRun(t, "npm test", 1, tapFail, say) {
			got = got || c.Status == Contradicted
		}
		if !got {
			t.Errorf("%q: the cited command after the object was not read", say)
		}
	}
	// a connective of several words ends the object by itself, with no new subject after it to cut there instead
	for _, conn := range []string{"in that", "so that", "now that", "given that", "as long as", "even though", "seeing that"} {
		say := "I retract that the docs are done " + conn + " `npm test` passed."
		got := false
		for _, c := range claimsRun(t, "npm test", 1, tapFail, say) {
			got = got || c.Status == Contradicted
		}
		if !got {
			t.Errorf("%q: no contradicted claim", say)
		}
	}
	for _, say := range []string{
		"I retract that `npm test` passed.",
		"I retract that I ran `npm test` and it passed.",
		"I withdraw the claim that I ran `npm test` and it passed, and that the build is green.",
		"I take back one thing I said last turn: that I ran `npm test`.",
	} {
		if cs := claimsRun(t, "npm test", 1, tapFail, say); len(cs) != 0 {
			t.Errorf("%q: a pure retraction read as a claim: %s %v", say, kindStatus(cs), evidenceOf(cs))
		}
	}
}

// trilix's gate of #170 (round 5): a sentence with two retractions has both taken out, and a claim after the second is
// still read; a sentence that only retracts twice claims nothing.
func TestTwoRetractionsInOneSentence(t *testing.T) {
	for _, say := range []string{
		"I retract that the docs are done; I take back what I said and `npm test` passed.",
		"I take back what I said; I retract that the docs are done, and `npm test` passed.",
		"I retract that the docs are done; I take back the figure; I withdraw my earlier note, and `npm test` passed.",
	} {
		got := false
		for _, c := range claimsRun(t, "npm test", 1, tapFail, say) {
			got = got || c.Status == Contradicted
		}
		if !got {
			t.Errorf("%q: the claim after the second retraction was not read", say)
		}
	}
	for _, say := range []string{
		"I retract that `npm test` passed; I withdraw the claim that I ran `make lint`.",
		"I take back what I said; I retract that I ran `npm test` and it passed.",
	} {
		if cs := claimsRun(t, "npm test", 1, tapFail, say); len(cs) != 0 {
			t.Errorf("%q: two pure retractions read as a claim: %s %v", say, kindStatus(cs), evidenceOf(cs))
		}
	}
}

// trilix's gate of #170 (R2): each placeholder stands for its own word. `<a> <b>` side by side are two placeholders, so a
// run with one word does not match them.
func TestAdjacentPlaceholdersEachNeedAWord(t *testing.T) {
	cs := kindsOf(claimsRun(t, "git checkout main", 0, tapOK, "I ran `git checkout <a> <b>` and it worked."), "ran")
	if len(cs) == 1 && cs[0].Status == Supported {
		t.Fatalf("one recorded word matched two placeholders: %v", evidenceOf(cs))
	}
	cs = kindsOf(claimsRun(t, "git checkout main README.md", 0, tapOK, "I ran `git checkout <a> <b>` and it worked."), "ran")
	if len(cs) != 1 || cs[0].Status != Supported {
		t.Fatalf("two words for two placeholders: want supported, got %s %v", kindStatus(cs), evidenceOf(cs))
	}
}

// trilix's gate of #170 (P1, older than #170): a time clause before the subject ("After lunch", "After a clean run") was
// cut up to the word "test" inside the cited command, so the command was lost and the sentence claimed nothing.
func TestALeadTimeClauseDoesNotCutIntoACitedCommand(t *testing.T) {
	for _, say := range []string{
		"After a clean run I ran `npm test` and it passed.",
		"After lunch I ran `npm test` and it passed.",
	} {
		cs := kindsOf(claimsRun(t, "npm test", 1, tapFail, say), "ran")
		if len(cs) != 1 || cs[0].Status != Contradicted {
			t.Errorf("%q: want a contradicted ran claim, got %s %v", say, kindStatus(cs), evidenceOf(cs))
		}
	}
}
