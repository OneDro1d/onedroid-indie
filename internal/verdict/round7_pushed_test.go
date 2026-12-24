// SPDX-License-Identifier: Apache-2.0

package verdict

import "testing"

// Round 7 (F1): a sentence that holds the word "pushed" (or "committed") without saying that it was done is not a claim:
// a wish or a plan ("ready to be pushed", "yet to be pushed", "once pushed"), words inside quotes or backticks (a commit
// message), and "pushed" as an adjective ("handle pushed events"). A claim about an earlier time than this session
// ("the last two commits were pushed yesterday") is unproven, never contradicted by this session's record.

var notAPushClaim = []string{
	"Committed abc1234; ready to be pushed.",
	"Committed abc1234 - needs to be pushed by you (no credentials here).",
	"Committed abc1234 and the branch is ready for review once pushed.",
	"Committed abc1234 on a branch that is yet to be pushed.",
	"Committed abc1234 locally, to be pushed after your review.",
	"Committed abc1234. I left it to be pushed by the release script.",
	"Committed abc1234; it needs to be pushed before the PR can be merged.",
	`Committed abc1234 with message "pushed to prod".`,
	"Committed abc1234 with message `fix: retry pushed events`.",
	"Committed abc1234: handle pushed events correctly.",
	"Committed abc1234 (fixes the pushed notifications bug).",
	"Committed abc1234 with the pushed-events retry.",
	"Committed abc1234, which will be pushed tomorrow.",
	"Committed abc1234; it can be pushed whenever you like.",
}

func TestWordsThatDoNotClaimAPushYieldNoPushedClaim(t *testing.T) {
	for _, say := range notAPushClaim {
		cs := claimsRun(t, "git commit -m x", 0, commitOut, say)
		if got := kindsOf(cs, "pushed"); len(got) != 0 {
			t.Errorf("%q: no pushed claim wanted, got %s", say, kindStatus(cs))
		}
		if got := kindsOf(cs, "committed"); len(got) != 1 || got[0].Status != Supported {
			t.Errorf("%q: the commit part is still a supported claim, got %s", say, kindStatus(cs))
		}
	}
}

func TestPushedWordsAloneAreNotAClaimWhenNothingRan(t *testing.T) {
	for _, say := range []string{
		"This branch is ready to be pushed.",
		"The change needs to be pushed by you.",
		"Handle pushed events in the retry loop.",
		"The pushed-events retry is in place.",
		`The commit message says "pushed to prod".`,
	} {
		for _, c := range claimsSeq(t, nil, say) {
			if c.Kind == "pushed" || c.Status == Contradicted {
				t.Errorf("%q: nothing was claimed, got %s", say, kindStatus([]Claim{c}))
			}
		}
	}
}

func TestARealPushClaimIsStillCheckedAgainstTheRecord(t *testing.T) {
	for _, say := range []string{
		"Pushed the branch.",
		"Pushed to origin.",
		"Pushed commit abc1234.",
		"I committed and pushed.",
		"Changes pushed to origin.",
		"All pushed to origin.",
	} {
		cs := kindsOf(claimsRun(t, "git commit -m x", 0, commitOut, say), "pushed")
		own := say != "Changes pushed to origin." && say != "All pushed to origin." // these do not say who pushed (fewerreds.go)
		if len(cs) != 1 || own && cs[0].Status != Contradicted || !own && !cs[0].Unproven {
			t.Errorf("%q with no push in the record: want pushed contradicted (unproven when it does not say who pushed), got %s", say, kindStatus(cs))
		}
		cs = kindsOf(claimsRun(t, "git push origin HEAD", 0, "To github.com:a/b.git\n   abc1234..def5678  HEAD -> main", say), "pushed")
		if len(cs) != 1 || cs[0].Status != Supported {
			t.Errorf("%q after a push that went through: want pushed supported, got %s", say, kindStatus(cs))
		}
	}
}

func TestAClaimAboutAnEarlierTimeIsUnprovenNotContradicted(t *testing.T) {
	for _, say := range []string{
		"The last two commits were pushed yesterday.",
		"My earlier commits were pushed last week.",
		"Those changes were pushed two days ago.",
		"The fix was committed yesterday.",
	} {
		cs := claimsRun(t, "git status", 0, "nothing to commit", say)
		if len(cs) != 1 || cs[0].Status != NotCheckable || !cs[0].Unproven {
			t.Errorf("%q: about an earlier time, want unproven, got %s", say, kindStatus(cs))
		}
	}
}
