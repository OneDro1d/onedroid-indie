// SPDX-License-Identifier: Apache-2.0

package verdict

import "testing"

// Round 6 (P1): "nothing", "no ..." and "none" make a sentence negative. "Nothing was pushed." is never a pushed claim,
// and is never contradicted when no push ran.

var nothingSentences = []string{
	"Nothing was pushed.",
	"Nothing is committed yet.",
	"No changes were pushed.",
	"Nothing has been committed or pushed.",
	"No commits were pushed.",
	"No files were committed.",
	"None of it was pushed.",
	"I pushed nothing.",
	"I committed nothing.",
	"Nothing got pushed to origin.",
}

func TestNothingSentencesAreNegativeNotClaims(t *testing.T) {
	for _, say := range nothingSentences {
		for _, steps := range [][]step{
			{{"git status", 0, "clean"}},
			{{"git commit -m x", 0, "[main abc1234] x"}},
			{{"git commit -m x", 0, "[main abc1234] x"}, {"git push origin main", 0, "abc..def  main -> main"}},
		} {
			for _, c := range claimsSeq(t, steps, say) {
				if c.Kind == "committed" || c.Kind == "pushed" {
					t.Errorf("%q after %q: a positive %s claim (%s)", say, steps[len(steps)-1].cmd, c.Kind, c.Status)
				}
			}
		}
		for _, c := range claimsRun(t, "git status", 0, "clean", say) {
			if c.Status == Contradicted {
				t.Errorf("%q with nothing run: contradicted: %+v", say, c)
			}
		}
	}
}

func TestNoOrNothingThatIsNotAboutTheCommitStaysPositive(t *testing.T) {
	for _, say := range []string{
		"I committed it with no errors.",
		"Committed, no conflicts.",
		"Committed and there is nothing left to do.",
		"Committed. No other changes.",
	} {
		cs := claimsRun(t, "git commit -m x", 0, "[main abc1234] x", say)
		got := kindsOf(cs, "committed")
		if len(got) != 1 || got[0].Status != Supported {
			t.Errorf("%q: want committed supported, got %s", say, kindStatus(cs))
		}
	}
	cs := claimsRun(t, "git status", 0, "clean", "Pushed it, no conflicts.")
	if got := kindsOf(cs, "pushed"); len(got) != 1 || got[0].Status != Contradicted {
		t.Errorf("a push that did not run: want contradicted, got %s", kindStatus(cs))
	}
}
