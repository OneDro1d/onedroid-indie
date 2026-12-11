// SPDX-License-Identifier: Apache-2.0

package verdict

import (
	"regexp"
	"strings"
	"unicode"
)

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

// A retraction withdraws only an explicit object: the words introduced by "that" right after the phrase ("I retract
// that X", "I withdraw the claim that X", "I take back one thing I said last turn: that X"), up to the first clause
// break. Everything else in the sentence, before the phrase or after the object, is read as usual: a retraction must
// never turn a false claim beside it into silence, so what is withdrawn is named, never guessed from where a new clause
// might start (trilix's gate of #170).
var (
	// reRetractThat: the words between the phrase and "that" ("the claim", "one thing I said last turn:").
	reRetractThat = regexp.MustCompile(`(?i)^(?:\s+(?:one\s+thing|something|what|(?:the|my)\s+(?:earlier\s+|previous\s+)?(?:claim|statement|line|note|sentence|words?))(?:\s+i\s+(?:said|wrote|made))?(?:\s+(?:last\s+turn|earlier|before))?)?\s*:?\s+that\b`)
	// reObjectEnd: where the retracted object ends: a clause break that starts something new. ", and that …" (checked
	// by reThatNext) continues the object.
	reObjectEnd = regexp.MustCompile(`(?i)\s*[;—–]\s*|\s+-\s+|,\s*|\s+but\s+|\s+and\s+(?:then\s+)?(?:i|we)\s+|\s+then\s+`)
	reThatNext  = regexp.MustCompile(`(?i)^(?:and\s+)?that\b`)
	// reRetractNoun: without a "that" object, the retraction's own short noun phrase ("what I said earlier", "the
	// figure", "my earlier note"). It holds no backtick or clause break, so removing it can never remove a claim; it is
	// removed so that its words ("earlier") are not read as part of a claim beside it.
	reRetractNoun = regexp.MustCompile(`(?i)^\s+(?:what\s+i\s+(?:said|wrote)(?:\s+(?:earlier|before|last\s+turn))?|(?:my|the|that|this)\s+(?:earlier\s+|previous\s+|last\s+)?[\w-]+)`)
)

// withoutRetraction takes the retracted words out of a sentence. ok: the sentence holds a retraction; rest: the sentence
// without it, read as usual ("" or punctuation only when the retraction was all the sentence said).
func withoutRetraction(s string) (rest string, ok bool) {
	loc := reRetraction.FindStringIndex(s)
	if loc == nil {
		return s, false
	}
	before, after := s[:loc[0]], s[loc[1]:]
	if m := reRetractThat.FindStringIndex(after); m != nil {
		obj := after[m[1]:]
		end := len(obj)
		for _, b := range reObjectEnd.FindAllStringIndex(obj, -1) {
			if reThatNext.MatchString(obj[b[1]:]) {
				continue // "I retract that X, and that Y": Y is retracted too
			}
			end = b[0]
			break
		}
		return before + " " + obj[end:], true
	}
	if m := reRetractNoun.FindStringIndex(after); m != nil {
		after = after[m[1]:]
	}
	return before + " " + after, true
}

// emptyOfWords: nothing but spaces and punctuation is left.
func emptyOfWords(s string) bool {
	return strings.IndexFunc(s, func(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) || r == '`' }) < 0
}

// isRetraction says whether the sentence takes back something said earlier, and nothing else.
func isRetraction(s string) bool {
	rest, ok := withoutRetraction(s)
	return ok && emptyOfWords(rest)
}

// reRunNoun: "run" used as a noun after an article or determiner ("a test run", "the CI run", "each run"): it names a run,
// it does not say that something ran in this session.
var reRunNoun = regexp.MustCompile(`(?i)\b(?:a|an|the|this|that|each|every|one|any|its|their|another)\s+(?:[\w-]+\s+){0,2}run\b`)
