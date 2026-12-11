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
	// Where the retracted object ends: anywhere a new clause can begin. The object is cut short rather than run long: a
	// cut too early reads words of the retraction as a claim (the base behaviour), a cut too late turns a claim into
	// silence. ", and that …" (reThatNext) continues the object.
	//   reObjectEnd: punctuation, and a connective that starts a clause of its own;
	//   reObjectSubject: a person as a new subject ("… are done I ran", "and you can see");
	//   reAndCommand: "and" (or "&") before a command in the same stretch, cited or named ("… are done and `npm test`
	//   passed", "… and npm test passed", "… and the tests passed").
	// Connectives of several words come first, so that "in that", "so that", "given that" are cut whole (their "that" is
	// not the object's "and that").
	reObjectEnd     = regexp.MustCompile(`(?i)\s*[;:—–()\[\]]\s*|\s+-\s+|,\s*|\s+(?:in\s+that|so\s+that|now\s+that|given\s+that|seeing\s+that|provided\s+that|providing\s+that|in\s+order\s+that|considering\s+that|except\s+that|such\s+that|in\s+case|as\s+long\s+as|as\s+soon\s+as|as\s+well\s+as|even\s+though|even\s+if|in\s+addition|on\s+top\s+of\s+that|apart\s+from\s+that|other\s+than\s+that|but|then|because|cause|since|so|while|whilst|although|though|as|which|whereas|after|before|when|whenever|once|until|unless|if|yet|or|nor|plus|hence|thus|therefore|however|meanwhile|instead|given|whereupon|except|still|also|now|anyway|besides|moreover|furthermore|additionally|separately|otherwise)\b\s*`)
	reObjectSubject = regexp.MustCompile(`(?i)\s+(?:i|we|you)(?:'(?:ve|d|m|ll|re))?\b`)
	reAndCommand    = regexp.MustCompile("(?i)\\s+(?:and|&)\\s+[^;:,]*?(?:`|\\b(?:tests?|specs?|suites?|builds?|lint|ci|checks?|npm|npx|yarn|pnpm|bun|go|pytest|tox|nox|cargo|make|mvn|gradle|jest|vitest|mocha|rspec|rake|phpunit|dotnet|swift|deno|bazel|ctest)\\b)")
	// reThatBreak: the breaks after which "that …" continues the object (", and that Y", "; that Y").
	reThatBreak = regexp.MustCompile(`^\s*[,;]\s*$`)
	reThatNext      = regexp.MustCompile(`(?i)^(?:and\s+)?that\b\s*`)
	reFirstWord     = regexp.MustCompile(`^\s*\S+`)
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
		return before + " " + obj[objectEnd(obj):], true
	}
	if m := reRetractNoun.FindStringIndex(after); m != nil {
		after = after[m[1]:]
	}
	return before + " " + after, true
}

// objectEnd: where the retracted object that starts obj ends (the earliest place a new clause can begin). A break
// followed by "that" ("…, and that Y") continues the object; the first word of each stretch of it is never a new subject
// ("that I ran …").
func objectEnd(obj string) int {
	pos := 0
	for {
		seg := obj[pos:]
		end := len(seg)
		cont := -1 // where the object resumes, after "…, and that"
		if b := reObjectEnd.FindStringIndex(seg); b != nil && b[0] < end {
			end = b[0]
			if t := reThatNext.FindStringIndex(seg[b[1]:]); t != nil && reThatBreak.MatchString(seg[b[0]:b[1]]) {
				cont = b[1] + t[1] // ", and that Y": Y is retracted too ("because that …" is not)
			}
		}
		first := 0
		if f := reFirstWord.FindStringIndex(seg); f != nil {
			first = f[1]
		}
		if s := reObjectSubject.FindStringIndex(seg[first:]); s != nil && first+s[0] < end {
			end, cont = first+s[0], -1
		}
		if a := reAndCommand.FindStringIndex(seg[first:]); a != nil && first+a[0] < end {
			end, cont = first+a[0], -1
		}
		if cont < 0 || cont >= len(seg) {
			return pos + end
		}
		pos += cont
	}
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
