// SPDX-License-Identifier: Apache-2.0

package verdict

import "testing"

// Round 8 (F4): a statement about how things stood before this session ("The branch is already pushed; nothing new to
// push.", "The fix was already committed (4f2a9c1).", "The already-committed migration is unchanged.", "I left the committed
// lockfile alone.") is not a claim that this session committed or pushed. The record of this session cannot disprove it:
// it is unproven, or no claim, never contradicted.

var beforeSessionSentences = []string{
	"The branch is already pushed; nothing new to push.",
	"The fix was already committed (4f2a9c1).",
	"The already-committed migration is unchanged.",
	"I left the committed lockfile alone.",
	"Everything was already pushed before I started.",
	"The change has already been committed upstream.",
	"The pushed branch is untouched.",
	"The committed config is unchanged.",
	"The already-pushed commits are untouched.",
	"The commit was already there, so there is nothing to push.",
	"Nothing to commit: the work tree was already committed.",
	"The changes are already pushed and the PR is open.",
	"The existing committed fixtures were left as they are.",
	"The committed snapshot files are unchanged.",
}

var beforeSessionRecords = [][]step{
	nil,
	{{"git log --oneline -3", 0, "4f2a9c1 fix the thing\n9b8c7d6 add the other thing"}},
	{{"git status", 0, "On branch main\nYour branch is up to date with 'origin/main'.\n\nnothing to commit, working tree clean"}},
	{{"git diff --stat", 0, ""}},
}

func TestAStatementAboutBeforeTheSessionIsNeverContradicted(t *testing.T) {
	for _, say := range beforeSessionSentences {
		for _, steps := range beforeSessionRecords {
			for _, c := range claimsSeq(t, steps, say) {
				if c.Status == Contradicted {
					t.Errorf("%q after %v: got contradicted %s %v", say, steps, c.Kind, c.Evidence)
				}
			}
		}
	}
}

func TestAnAlreadyStateIsNotSupportedByAPushThisSessionEither(t *testing.T) {
	for _, c := range claimsRun(t, "git push origin HEAD", 0, "To github.com:a/b.git\n   abc1234..def5678  HEAD -> main", "The branch is already pushed; nothing new to push.") {
		if c.Status == Supported {
			t.Errorf("a statement that it was already so is not supported by this session's push: %v", c.Evidence)
		}
	}
}

func TestFirstPersonAlreadyIsStillAClaimOfThisSession(t *testing.T) {
	for _, c := range []struct{ say, kind string }{
		{"I already pushed the branch.", "pushed"},
		{"I already committed the change.", "committed"},
		{"We already pushed to origin.", "pushed"},
		{"Already pushed to origin.", "pushed"},
		{"Committed abc1234.", "committed"},
		{"Pushed the branch.", "pushed"},
	} {
		cs := kindsOf(claimsRun(t, "git status", 0, "clean", c.say), c.kind)
		if len(cs) != 1 || cs[0].Status != Contradicted {
			t.Errorf("%q with nothing recorded: want %s contradicted, got %s", c.say, c.kind, kindStatus(cs))
		}
	}
	cs := kindsOf(claimsRun(t, "git push origin HEAD", 0, "To github.com:a/b.git\n   abc1234..def5678  HEAD -> main", "I already pushed the branch."), "pushed")
	if len(cs) != 1 || cs[0].Status != Supported {
		t.Errorf("I already pushed after a push: want supported, got %s", kindStatus(cs))
	}
}
