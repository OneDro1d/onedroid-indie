// SPDX-License-Identifier: Apache-2.0

package verdict

import "testing"

// Round 14 (trilix, 11 Dec 2026, on v0.6.24): a sentence quoted in double quotes inside a report ('One of them, "I withdraw
// my earlier note, and `npm test` passed.", was only "not checkable"') was read as the writer's own claim that `npm test`
// passed. The ran-claim already left double-quoted words out (#101); the cited-command pass and stage checks read the
// raw sentence. They now read it without its double-quoted words too, straight and curly quotes alike.
func TestAQuotedSentenceIsAMentionNotAClaim(t *testing.T) {
	for _, say := range []string{
		"One of them, \"I withdraw my earlier note, and `npm test` passed.\", was only \"not checkable\" on the main branch.",
		"One of them, “I withdraw my earlier note, and `npm test` passed.”, was only “not checkable” on the main branch.",
		"The check read \"`npm test` passed\" as a claim.",
		"It reads \"`make build` succeeded\" as a stage claim.",
		// round 3: a quote is a mention only when the text around it marks it so
		"Talos wrote \"I ran `npm test` and it passed.\"",
		"The sentence \"`npm test` passed.\" is a fixture.",
		"The hook gives \"`npm test` passed\" -> contradicted.",
		"The case \"`npm test` passed.\" was not checkable on main.",
		"The hook's answer \"`npm test` passed\" came back unproven.",
		"Its output \"`npm test` passed\" is a fixture.",
	} {
		if cs := claimsRun(t, "go build ./...", 0, tapOK, say); len(cs) != 0 {
			t.Errorf("%q: a quoted sentence read as a claim: %s %v", say, kindStatus(cs), evidenceOf(cs))
		}
	}
	// controls: the same words unquoted are a claim, and quotes around nothing but the command are formatting (#101).
	// Round 2 (trilix): a sentence that is only a quote, or a label and a quote, is the writer's own claim; and a straight
	// " after a digit is an inch mark, so it does not pair with a later quote and swallow the claim between them.
	for _, say := range []string{
		"I ran `npm test` and it passed.",
		"`npm test` passed.",
		"I ran \"`npm test`\" and it passed.",
		"Result: \"`npm test` passed.\"",
		"Result: “`npm test` passed.”",
		"Summary - \"I ran `npm test` and it passed.\"",
		"\"I ran `npm test` and it passed.\"",
		"“`npm test` passed.”",
		"I kept a 12\" layout and `npm test` passed, as the \"spec\" asked.",
		"The 3.5\" screen fits and `npm test` passed, as \"agreed\".",
		// round 3: an own claim in quotes, in any shape the text around it does not mark as a mention
		"Final result of this run: \"`npm test` passed.\"",
		"\"`npm test` passed,\" I can confirm.",
		"**Result:** \"`npm test` passed.\"",
		"The log says \"exit 0\" and `npm test` passed, as the \"spec\" asked.",
		"Timeout set to \"30\" and `npm test` passed, as \"agreed\".",
		"I wrote \"`npm test` passed.\"",
		// round 4: a noun as the writer's own label, and words after the quote that are the writer's own
		"Output: \"`npm test` passed.\"",
		"Final answer: \"I ran `npm test` and it passed.\"",
		"My reply: \"`npm test` passed.\"",
		"\"`npm test` passed\" is my result.",
		"\"`npm test` passed\" was what we saw.",
	} {
		cs := claimsRun(t, "npm test", 1, tapFail, say)
		got := false
		for _, c := range cs {
			got = got || c.Status == Contradicted
		}
		if !got {
			t.Errorf("%q: want a contradicted claim after a failed run, got %s %v", say, kindStatus(cs), evidenceOf(cs))
		}
	}
}
