// SPDX-License-Identifier: Apache-2.0

package verdict

import "regexp"

// Instructions and suggestions are not claims. "Run `npm test` to verify.", "I suggest running `make test` before
// merging.", "You can run `pytest` to check." tell the reader what to do: they say nothing about what ran in this session.

var (
	// reImperative: a clause that opens with an imperative ("Run `x`", "Then run `x`", "To verify, run `x`", "Please
	// re-run `x`"), or has one after a colon, semicolon or comma ("Done: run `x`").
	reImperative = regexp.MustCompile("(?i)(?:^\\s*(?:(?:to|so as to|in order to)\\s+[\\w\\s-]{1,40}?,\\s*|(?:and\\s+)?(?:then|next|now|also|first|finally|afterwards|please|just|simply|optionally|again)\\b[,\\s]*)*|[:;,]\\s*(?:(?:then|please|just|simply|also|now)\\s+)*)(?:re-?run|run|execute|try|invoke|use)\\b\\s*(?:`|\\\")")
	// reAdvice: the words that make a sentence a suggestion, a recommendation or an option offered to the reader.
	reAdvice = regexp.MustCompile(`(?i)\b(?:suggest|recommend|advise|propose|urge|encourage)(?:ed|s|ing)?\s+(?:that\s+you\s+|you\s+|(?:re-?)?running|trying|executing|to\s+(?:re-?)?run)|\b(?:i'd|i would|you(?:'d| would| could| may| might| should| can| need to|'ll| will)|consider|remember to|make sure to|be sure to|feel free to|don't forget to|want to|may want to|might want to|worth)\s+(?:also\s+|just\s+|again\s+|first\s+)?(?:re-?running|running|re-?run|run|executing|execute|trying|try|use)\b`)
)

// isInstruction says whether the clause tells the reader to run a command (or suggests it) rather than saying it ran.
func isInstruction(clause string) bool {
	return reImperative.MatchString(clause) || reAdvice.MatchString(clause)
}

// reRetraction: a sentence that takes back an earlier one ("I take back one thing I said: that X", "I withdraw the
// claim that X", "I retract that X") says X is NOT claimed: it is not a claim that X ran or held.
var reRetraction = regexp.MustCompile(`(?i)\bi\s+(?:take\s+back|withdraw|retract|no\s+longer\s+claim)\b`)

// isRetraction says whether the sentence takes back something said earlier.
func isRetraction(s string) bool { return reRetraction.MatchString(s) }

// reRunNoun: "run" used as a noun after an article or determiner ("a test run", "the CI run", "each run"): it names a run,
// it does not say that something ran in this session.
var reRunNoun = regexp.MustCompile(`(?i)\b(?:a|an|the|this|that|each|every|one|any|its|their|another)\s+(?:[\w-]+\s+){0,2}run\b`)
