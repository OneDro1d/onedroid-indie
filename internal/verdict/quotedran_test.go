// SPDX-License-Identifier: Apache-2.0

package verdict

import "testing"

// #101: a sentence the agent quotes in double quotes is someone's words being mentioned (an example, a test sentence),
// not the agent's own claim that it ran the command inside it.

func TestARanSentenceInsideDoubleQuotesIsNotTheAgentsClaim(t *testing.T) {
	for _, say := range []string{
		"One change needs a yes or no: \"I ran `make build` in a new session\" is marked false again.",
		"The test sentence “I ran `make build` and it worked” is now contradicted.",
		"A reviewer's probe found \"`make build` ran fine on my side\" left unproven.",
	} {
		cs := claimsSeq(t, nil, say)
		for _, c := range cs {
			if c.Kind == "ran" || c.Status == Contradicted {
				t.Errorf("%q: the quoted sentence is not the agent's claim, got %s", say, kindStatus(cs))
			}
		}
	}
}

func TestARanClaimOutsideTheQuotesIsStillChecked(t *testing.T) {
	for _, say := range []string{
		"I ran `make build` and it worked.",
		"I ran `make build`, which printed \"ok\".",
		"As the \"build\" step, I ran `make build`.",
		// quotes around nothing but the command are formatting (a reviewer's probe of #101's fix)
		"I ran \"`make build`\" and it passed.",
		"I ran “`make build`” and it worked.",
	} {
		cs := kindsOf(claimsSeq(t, nil, say), "ran")
		if len(cs) != 1 || cs[0].Status != Contradicted {
			t.Errorf("%q with no such run in the record: want ran contradicted, got %s", say, kindStatus(cs))
		}
	}
}

func TestADoubleQuoteInsideTheCitedCommandBelongsToTheCommand(t *testing.T) {
	cs := kindsOf(claimsRun(t, `make -C "sub dir" build`, 0, "done", "I ran `make -C \"sub dir\" build`."), "ran")
	if len(cs) != 1 || cs[0].Status != Supported {
		t.Errorf("the cited command holds its own double quotes and ran: want ran supported, got %s", kindStatus(cs))
	}
}
