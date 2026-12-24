// SPDX-License-Identifier: Apache-2.0

package verdict

import (
	"regexp"
	"strings"
)

// ---------- sentences that are conservative by construction ----------
//
// Three shapes of sentence are never judged, whatever the record holds: every claim in them is unproven.
//
//	narrative: the sentence puts something in an earlier state ("failed earlier", "was red", "after my fix").
//	mixed:     the sentence states both a pass and a failure ("tests pass but the build fails").
//	loose:     the sentence says a quantity the record cannot check ("most tests pass", "all but one").
//
// Reading such a sentence part by part, or judging its time, kept fixing one wording and breaking its neighbours; so the
// whole sentence is set aside instead. A plain present claim in a separate sentence is judged as ever.

const (
	whyNarrative = "the sentence describes an earlier state; only the current state of a run is checked"
	whyMixed     = "the sentence reports more than one outcome; the record is not read part by part"
	whyLoose     = "the sentence gives a quantity the record cannot check (most, some, nearly all, all but one ...); only an exact count or all of them is checked"
)

var (
	reEarlierState = regexp.MustCompile(`(?i)\b(?:earlier|at first|initially|previously|formerly|originally|beforehand|used to|` +
		`(?:first|1st) (?:run|try|attempt|time)|(?:was|were|had been|has been|have been)\s+(?:still\s+|all\s+)?(?:failing|failed|red|broken)|` +
		`after\s+(?:my|our|the|this|that|these|those)\s+(?:[\w-]+\s+){0,2}?(?:fix(?:es)?|edits?|changes?|patch(?:es)?|rewrite|refactor(?:ing)?)|` +
		`after\s+(?:i|we)\s+(?:\w+\s+){0,3}?(?:fixed|edited|changed|patched|updated|rewrote|refactored)|` +
		`after\s+(?:fixing|editing|changing|patching|updating))\b`)
	// every way of saying something went well
	rePassWord   = regexp.MustCompile(`(?i)\b(?:pass(?:es|ed|ing)?|green|succe(?:eds?|eded|ss|ssful|ssfully)|works?|worked|working|fine|clean|ok|okay|good|compil(?:es|ed))\b`)
	reBefore     = regexp.MustCompile(`(?i)\bbefore\b`)
	reBeforeNext = regexp.MustCompile(`(?i)^\s+(?:\w+ing\b|you\b|anyone\b|someone\b|the (?:pr|pull request|release|merge|deploy\w*|ci)\b|it (?:can|is|gets)\b|this (?:can|is)\b)`)
	// failure words that say there is none ("0 failed", "failed: 0", "no failures").
	reZeroFail = regexp.MustCompile(`(?i)\b(?:0|zero|no)\s+(?:tests?\s+|specs?\s+)?(?:failed|failing|failures?|fails)\b|\b(?:failed|failures?|failing)\s*[:=]\s*0\b|\b(?:nothing|none|nobody)\s+(?:\w+\s+){0,2}?(?:fail\w*|breaks?|broke\w*)\b`)
)

// looseMarkers is THE list of the ways to say a quantity of the tests, or a degree of their passing, that the record cannot
// check. (Regular expression fragments; the numeric ones need no word boundary after a '%'.)
var looseMarkers = []string{
	`most`, `mostly`, `majority`, `minority`, `half`, `many`, `some`, `several`, `a few`, `a handful`, `a couple`, `all but \w+`,
	`share`, `portion`, `fraction`, `proportion`, `bulk`, `remaining`, `rest`,
	`percent`, `per cent`, `percentage`,
	`nearly`, `almost`, `virtually`, `practically`, `essentially`, `largely`, `basically`, `substantially`, `predominantly`, `mainly`, `primarily`,
	`for the most part`, `by and large`, `on the whole`, `more or less`, `pretty much`,
	`(?:about|around|roughly|approximately|over|under|more than|fewer than|less than|at least|at most)\s+\d+`,
}

var (
	reLooseMarker = regexp.MustCompile(`(?i)\b(?:` + strings.Join(looseMarkers, `|`) + `)\b|\d+(?:\.\d+)?\s*%`)
	// what a quantity is about: the tests, or their passing
	reLooseTarget = regexp.MustCompile(`(?i)\b(?:tests?|specs?|cases?|checks?|suites?|them|ones?|pass(?:es|ed|ing)?|green|succe(?:ed|eds|eded)|works?)\b`)
	// words that end the reach of a quantity: it counts something else, or a new part of the sentence starts
	reLooseStop = regexp.MustCompile(`(?i)\b(?:and|or|but|then|so|with|plus|while|as|to|for|in|on|by|after|before|because|since|that|which|when|if|i|we|you|it|they)\b|[;:()—–,]`)
	// a verb whose object the quantity counts ("added some tests", "changed several files")
	reLooseObjectOf = regexp.MustCompile(`(?i)\b(?:add|adds|added|wrote|written|write|changed|change|edited|modified|updated|touched|fixed|created|removed|deleted|renamed|moved|introduced|rewrote|refactored|extended|split|merged|dropped|reverted|reformatted)\s+(?:(?:also|just|only)\s+)*$`)
)

// looseQty says whether the sentence (quoted spans removed) states a quantity of the tests, or a degree of their passing, that
// the record cannot check: a marker from looseMarkers and, within four words of it and with nothing that ends its reach
// between them, the tests or their outcome. A marker that counts what the sentence did ("added some tests", "changed several
// files") is not one.
func looseQty(plain string) bool {
	targets := reLooseTarget.FindAllStringIndex(plain, -1)
	for _, m := range reLooseMarker.FindAllStringIndex(plain, -1) {
		before := plain[:m[0]]
		if i := strings.LastIndexAny(before, ";:(),"); i >= 0 {
			before = before[i+1:]
		}
		if reLooseObjectOf.MatchString(before) {
			continue
		}
		for _, t := range targets {
			var between string
			switch {
			case t[0] >= m[1]:
				between = plain[m[1]:t[0]]
			case t[1] <= m[0]:
				between = plain[t[1]:m[0]]
			default:
				continue
			}
			if reLooseStop.MatchString(between) || len(strings.Fields(between)) > 4 {
				continue
			}
			return true
		}
	}
	return false
}

// outcomeWords says whether the sentence (quoted spans masked) says something passed, and whether it says something failed.
func outcomeWords(s string) (pass, fail bool) {
	t := reZeroFail.ReplaceAllString(plainOf(s), " ")
	t, _ = stripNoFailure(t)
	none := rePosNone.MatchString(t) // "no errors", "0 problems": it went well
	t = rePosNone.ReplaceAllString(t, " ")
	t = reOldFail.ReplaceAllString(t, " ")
	t = reFailAdj.ReplaceAllString(t, "$1")
	return none || rePassWord.MatchString(t), reOutcomeFail.MatchString(t)
}

// countSide: the clause counts tests exactly ("57 of 58 tests pass", "57 tests pass", "one fails").
func countSide(c string) bool {
	plain := plainOf(c)
	_, _, partial := partialPassCount(plain)
	_, bare := countPassOf(plain)
	_, failN := failCountOf(plain)
	if !partial && !bare && !failN {
		return false
	}
	// nothing else in the clause says an outcome ("All tests pass except one fails." is not a count)
	rest := rePartialPass.ReplaceAllString(plain, " ")
	rest = reCountPass.ReplaceAllString(rest, " ")
	rest = reCountFail.ReplaceAllString(rest, " ")
	p, f := outcomeWords(rest)
	return !p && !f
}

// onlyCounts: every clause of the sentence that says an outcome is an exact count ("57 of 58 tests pass; one fails.").
func onlyCounts(s string) bool {
	n := 0
	for _, c := range clausesOf(s) {
		p, f := outcomeWords(c)
		if !p && !f {
			continue
		}
		if !countSide(c) {
			return false
		}
		n++
	}
	return n > 0
}

// conservativeWhy says why the sentence is set aside, "" when it is judged.
func conservativeWhy(s string) string {
	plain := plainOf(s)
	if earlierState(plain) {
		return whyNarrative
	}
	if pass, fail := outcomeWords(s); pass && fail && !onlyCounts(s) {
		return whyMixed
	}
	if looseQty(plain) {
		return whyLoose
	}
	return ""
}

// conservativeClaims reads the sentence as one clause, to see what it is about, and makes every claim in it unproven. A
// sentence about tests or a cited command that says an outcome and yields no claim is kept as one unproven claim.
func conservativeClaims(s, shown string, v Verdict, why string) []Claim {
	got := plainFailuresOnly(clauseClaims(s, shown, v, false, reportCtx{}), s, shown)
	for i, c := range got {
		if c.Status == Supported || c.Status == Contradicted {
			got[i] = unprovenClaim(c, why)
		} else if c.Status == NotCheckable && !c.Unproven && c.Kind != "negative" && c.Kind != "fixed" {
			got[i] = unprovenClaim(c, why)
		}
	}
	if len(got) > 0 {
		return got
	}
	plain := plainOf(s)
	pass, fail := outcomeWords(s)
	if !pass && !fail || negatedText(plain) || isInstruction(s) {
		return nil
	}
	if mentionsTests(s) || hasCommandSpan(s) {
		return []Claim{unprovenClaim(Claim{Text: shown, Kind: shapeKind(why)}, why)}
	}
	return nil
}

// shapeKind names the kind of a claim that only says the sentence was set aside.
func shapeKind(why string) string {
	switch why {
	case whyNarrative:
		return "narrative"
	case whyMixed:
		return "mixed_outcome"
	}
	return "loose_quantity"
}

// earlierState says whether the sentence puts something in an earlier state. "before" counts unless it only says what has to
// happen first ("before pushing", "before the PR can be merged").
func earlierState(plain string) bool {
	if reEarlierState.MatchString(plain) {
		return true
	}
	for _, m := range reBefore.FindAllStringSubmatchIndex(plain, -1) {
		if !reBeforeNext.MatchString(plain[m[1]:]) {
			return true
		}
	}
	return false
}
