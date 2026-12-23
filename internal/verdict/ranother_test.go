// SPDX-License-Identifier: Apache-2.0

package verdict

import "testing"

// A sentence that says something else ran and names a command only in a later part does not say that this command ran.
// The record cannot disprove it, so it is unproven, never contradicted.

func ranKinds(t *testing.T, ran, say string) []Claim {
	t.Helper()
	return kindsOf(claimsSeq(t, []step{{ran, 0, "ok"}}, say), "ran")
}

func TestACommandNamedInALaterPartIsNotDisproven(t *testing.T) {
	for _, say := range []string{
		"I ran my check again and the one open point is still there: after `pytest --cov src/app`, an old, higher test count can stay green.",
		"I ran my gates: with `pytest --cov src/app` the old number stays green.",
		"I ran 50 checks: one miss, when `pytest --cov src/app` comes second.",
	} {
		cs := ranKinds(t, "bash gates.sh", say)
		if len(cs) != 1 || cs[0].Status != NotCheckable || !cs[0].Unproven {
			t.Errorf("%q: want one unproven claim, got %s", say, kindStatus(cs))
		}
	}
	// the command did run: the sentence is proven as before
	if cs := ranKinds(t, "make lint", "I ran the checks: after `make lint` nothing was left."); len(cs) != 1 || cs[0].Status != Supported {
		t.Errorf("a command that ran: want supported, got %s", kindStatus(cs))
	}
}

func TestACommandTheSentenceSaysRanIsStillDisproven(t *testing.T) {
	for _, say := range []string{
		"I ran `make lint`.",
		"I ran the linter: `make lint`.",
		"I ran the linter: `make lint` printed nothing.",
		"I ran two checks: first `make lint`, then the build.",
		"I ran the linter again with `make lint`.",
		"I ran `make lint`: nothing was left.",
		"The result: I ran it with `make lint`.",
		"I ran the linter: then I ran it with `make lint`.",
		"I ran: after `make lint` nothing was left.",
		"I ran my check; then I ran `make lint` after it.",
	} {
		cs := ranKinds(t, "bash gates.sh", say)
		if len(cs) != 1 || cs[0].Status != Contradicted {
			t.Errorf("%q: want one contradicted claim, got %s", say, kindStatus(cs))
		}
	}
}
