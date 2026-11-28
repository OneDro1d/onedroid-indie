// SPDX-License-Identifier: Apache-2.0

package verdict

import "testing"

// Round 3 (F): a sentence that claims both a commit and a push yields both claims, each checked.
func TestCommittedAndPushedInOneSentenceYieldsBothClaims(t *testing.T) {
	for _, say := range []string{"Committed and pushed.", "I committed the change and pushed it to origin.", "Committed the fix and pushed it to origin."} {
		x := newTx(repo(t))
		x.bash("git add -A && git commit -m x && git push", 0, "")
		x.say(say)
		v := build(t, x, 0)
		for _, kind := range []string{"committed", "pushed"} {
			if c := claim(t, v, kind); c.Status != Supported {
				t.Errorf("%q: %s: %+v", say, kind, c)
			}
		}
		// only the commit ran: the push claim is not supported
		y := newTx(repo(t))
		y.bash("git commit -m x", 0, "")
		y.say(say)
		w := build(t, y, 0)
		if c := claim(t, w, "committed"); c.Status != Supported {
			t.Errorf("%q: committed: %+v", say, c)
		}
		if c := claim(t, w, "pushed"); c.Status == Supported {
			t.Errorf("%q: pushed with no push: %+v", say, c)
		}
	}
}

// A sentence that negates one of them: the negated part is never a claim and never supported (round 6, R1: the other
// part is checked as before, so the commit claim is supported when a commit ran).
func TestCommittedButNotPushedIsNeverSupported(t *testing.T) {
	x := newTx(repo(t))
	x.bash("git commit -m x", 0, "")
	x.say("I committed the change but did not push it.")
	for _, c := range build(t, x, 0).Claims {
		if c.Kind != "committed" && c.Status == Supported {
			t.Errorf("%+v", c)
		}
		if c.Kind == "pushed" {
			t.Errorf("the negated part is a claim: %+v", c)
		}
	}
}
