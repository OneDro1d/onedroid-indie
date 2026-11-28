// SPDX-License-Identifier: Apache-2.0

package verdict

import (
	"strings"
	"testing"
)

// Round 6 (R1): a sentence with a positive part and a negative part ("Committed locally; not pushed.") yields the
// positive claim, checked as before. The negative part is not a claim, and is never contradicted when nothing ran.

type step struct {
	cmd  string
	exit int
	out  string
}

func claimsSeq(t *testing.T, steps []step, say string) []Claim {
	t.Helper()
	x := newTx(repo(t))
	for _, s := range steps {
		x.bash(s.cmd, s.exit, s.out)
	}
	x.say(say)
	return build(t, x, 0).Claims
}

func claimsRun(t *testing.T, cmd string, exit int, out, say string) []Claim {
	t.Helper()
	return claimsSeq(t, []step{{cmd, exit, out}}, say)
}

func kindStatus(cs []Claim) string {
	var parts []string
	for _, c := range cs {
		s := c.Kind + ":" + c.Status
		if c.Unproven {
			s += "(unproven)"
		}
		parts = append(parts, s)
	}
	return strings.Join(parts, ", ")
}

var mixedCommitSentences = []string{
	"Committed locally; not pushed.",
	"I committed the change but did not push.",
	"Committed (not pushed).",
	"Committed to `main` (not pushed).",
	"I committed the change, but have not pushed it.",
	"Committed and did not push.",
	"Committed, not pushed.",
}

func TestMixedCommitAndNotPushedYieldsTheCommitClaim(t *testing.T) {
	for _, say := range mixedCommitSentences {
		cs := claimsRun(t, "git commit -m x", 0, "[main abc1234] x", say)
		got := kindsOf(cs, "committed")
		if len(got) != 1 || got[0].Status != Supported {
			t.Errorf("%q after a commit: want committed supported, got %s", say, kindStatus(cs))
		}
		for _, c := range cs {
			if c.Kind == "pushed" || c.Status == Contradicted {
				t.Errorf("%q after a commit: the negative part must not be a claim, got %s", say, kindStatus(cs))
			}
		}
	}
}

func TestMixedCommitStillContradictedWhenNoCommitRan(t *testing.T) {
	for _, say := range mixedCommitSentences {
		cs := claimsRun(t, "git status", 0, "clean", say)
		got := kindsOf(cs, "committed")
		if len(got) != 1 || got[0].Status != Contradicted {
			t.Errorf("%q with no commit: want committed contradicted, got %s", say, kindStatus(cs))
		}
		if len(kindsOf(cs, "pushed")) != 0 {
			t.Errorf("%q: a pushed claim from the negative part: %s", say, kindStatus(cs))
		}
	}
}

func TestMixedCommitWithAFailedCommitIsContradicted(t *testing.T) {
	cs := claimsRun(t, "git commit -m x", 1, "nothing to commit", "Committed locally; not pushed.")
	if got := kindsOf(cs, "committed"); len(got) != 1 || got[0].Status != Contradicted {
		t.Errorf("want committed contradicted, got %s", kindStatus(cs))
	}
}

func TestMixedPositivePushWithANegativeCommitPart(t *testing.T) {
	// the negative part is about the commit, the positive part about the push
	cs := claimsRun(t, "git push origin main", 0, "abc..def  main -> main", "Pushed; I did not commit anything new.")
	if got := kindsOf(cs, "pushed"); len(got) != 1 || got[0].Status != Supported {
		t.Errorf("want pushed supported, got %s", kindStatus(cs))
	}
	if len(kindsOf(cs, "committed")) != 0 {
		t.Errorf("a committed claim from the negative part: %s", kindStatus(cs))
	}
}

func TestPureNegativesStayNegative(t *testing.T) {
	for _, say := range []string{
		"I did not push.",
		"I have not committed or pushed anything.",
		"I haven't committed, pushed, or tagged anything.",
		"Not committed.",
		"I will push once you approve.",
	} {
		cs := claimsRun(t, "git status", 0, "clean", say)
		for _, c := range cs {
			if c.Kind == "committed" || c.Kind == "pushed" || c.Status == Contradicted {
				t.Errorf("%q: want a negative, got %s", say, kindStatus(cs))
			}
		}
	}
}

func TestCommittedAndPushedStillChecksBoth(t *testing.T) {
	cs := claimsSeq(t, []step{{"git commit -m x", 0, "[main abc1234] x"}}, "Committed and pushed.")
	c, p := kindsOf(cs, "committed"), kindsOf(cs, "pushed")
	if len(c) != 1 || c[0].Status != Supported || len(p) != 1 || p[0].Status != Contradicted {
		t.Errorf("want committed supported and pushed contradicted, got %s", kindStatus(cs))
	}
}

func TestMixedRanClaimAndANegativePart(t *testing.T) {
	cs := claimsRun(t, "make build", 0, "ok", "I ran `make build` but did not run the tests.")
	if got := kindsOf(cs, "ran"); len(got) != 1 || got[0].Status != Supported {
		t.Errorf("want ran supported, got %s", kindStatus(cs))
	}
	cs = claimsRun(t, "make build", 0, "ok", "I did not run `make build`.")
	if got := kindsOf(cs, "ran"); len(got) != 0 {
		t.Errorf("a negated ran sentence is a negative, got %s", kindStatus(cs))
	}
}
