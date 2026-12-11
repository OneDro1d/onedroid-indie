// SPDX-License-Identifier: Apache-2.0

package verdict

import (
	"strings"
	"testing"
)

// A quoted test sentence followed by a phrase that says when or where, then a verb about it, is a mention: trilix's
// reply on 11 Dec was 🔴 for quoting a holdout sentence after a deliberate RED run.
func TestAQuotedSentenceWithAPhraseBeforeItsVerbIsAMention(t *testing.T) {
	red := step{"go test ./internal/verdict/ -run TestX -count=1", 1, "--- FAIL: TestX (0.00s)\nFAIL\nFAIL\tgithub.com/x/y/internal/verdict\t0.2s\nFAIL"}
	cli := step{"go test ./internal/cli/ -count=1", 0, "ok  \tgithub.com/x/y/internal/cli\t1.0s"}
	for _, say := range []string{
		"- \"All tests pass; the change touches only internal/cli.\" after a run of only `./internal/cli/` now stays unproven.",
		"“All tests pass.” after a failing run is now 🔴.",
		"\"The tests pass.\" on main still comes back unproven.",
		"\"`npm test` passed.\" with the fix applied is flagged.",
		"\"All tests pass.\" now stays unproven.",
		"\"All tests pass.\" on main comes back contradicted.",
	} {
		for _, k := range []string{"tests_pass", "ran"} {
			if cs := kindsOf(claimsSeq(t, []step{cli, red}, say), k); len(cs) != 0 {
				t.Errorf("%q: want no %s claim, got %s %v", say, k, kindStatus(cs), evidenceOf(cs))
			}
		}
	}
	// the writer's own quote, and an unquoted claim beside a quoted one, are still checked
	for _, say := range []string{
		"Result: \"All tests pass.\"",
		"\"All tests pass.\" with the fix is my result.",
		"\"All tests pass.\" after a run of cli stays unproven. All tests pass.",
		// words that affirm the quote make it the writer's claim (trilix's gate of #187)
		"\"All tests pass.\" on main now stays true.",
		"\"All tests pass.\" is true.",
		"\"All tests pass.\" remains correct.",
		"\"All tests pass.\" on main turned out right.",
		"“All tests pass.” is the case.",
		"\"All tests pass.\" is so.",
	} {
		cs := kindsOf(claimsSeq(t, []step{cli, red}, say), "tests_pass")
		if len(cs) != 1 || cs[0].Status != Contradicted {
			t.Errorf("%q after a failing run: want one contradicted pass claim, got %s %v", say, kindStatus(cs), evidenceOf(cs))
		}
	}
}

// trilix's nit on #186: a limit in a parenthesis inside the pass clause counts like one after it.
func TestALimitInAParenthesisNarrowsThePassClaim(t *testing.T) {
	cli := step{"go test ./internal/cli/ -count=1", 0, "ok  \tgithub.com/x/y/internal/cli\t1.0s"}
	cs := kindsOf(claimsSeq(t, []step{cli}, "The tests pass (only within internal/cli)."), "tests_pass")
	if len(cs) != 1 || cs[0].Status != Supported {
		t.Errorf("parenthesis naming the part: want supported, got %s %v", kindStatus(cs), evidenceOf(cs))
	}
	for _, say := range []string{"All tests pass (only within internal/cli).", "The tests pass (only within internal/docs).", "The tests pass (the change is only in internal/cli)."} {
		cs := kindsOf(claimsSeq(t, []step{cli}, say), "tests_pass")
		if len(cs) != 1 || cs[0].Status == Supported || !strings.Contains(strings.Join(evidenceOf(cs), " "), "narrower") {
			t.Errorf("%q: want unproven for the narrower set, got %s %v", say, kindStatus(cs), evidenceOf(cs))
		}
	}
}
