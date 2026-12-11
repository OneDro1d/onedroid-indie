// SPDX-License-Identifier: Apache-2.0

package verdict

import "testing"

// Round 14b (trilix on f205251): two marks of a mention had no test of their own.
// Q9: a quote marked only by a passive reporting phrase ("is taken as", "was counted as") or an arrow before it is
// someone's words, not the writer's claim.
func TestAQuoteAfterAPassiveOrAnArrowIsAMention(t *testing.T) {
	for _, say := range []string{
		"It is taken as \"`npm test` passed\".",
		"That line was counted as \"`npm test` passed\".",
		"It is treated as \"I ran `npm test` and it passed.\"",
		"The hook -> \"`npm test` passed\".",
		"The hook → \"`npm test` passed\".",
	} {
		if cs := claimsRun(t, "go build ./...", 0, tapOK, say); len(cs) != 0 {
			t.Errorf("%q: a quote marked as a mention read as a claim: %s %v", say, kindStatus(cs), evidenceOf(cs))
		}
	}
}

// Q11b: a mentioned stage sentence in double quotes ('The hook reads "`make build` fails" as a claim.') is no claim that
// the stage fails: the stage check reads the sentence without its double-quoted words, as the cited-command check does.
// The record has a passing `make build`, so a stage claim would come back contradicted.
func TestAQuotedStageSentenceIsNoStageClaim(t *testing.T) {
	for _, say := range []string{
		"The hook reads \"`make build` fails\" as a claim.",
		"The case \"`make build` failed.\" was not checkable on main.",
		"Talos wrote \"`make build` fails.\"",
		"The fixture row: \"`make build` is broken.\"",
		"It is taken as \"`make build` failed\".",
	} {
		if cs := claimsRun(t, "make build", 0, "ok", say); len(cs) != 0 {
			t.Errorf("%q after a passing build: a quoted stage sentence read as a claim: %s %v", say, kindStatus(cs), evidenceOf(cs))
		}
	}
}
