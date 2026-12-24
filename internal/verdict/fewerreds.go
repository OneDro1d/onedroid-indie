// SPDX-License-Identifier: Apache-2.0

package verdict

import (
	"fmt"
	"regexp"
	"strings"
)

// fewerreds.go — a red on a sentence of the reply says that the sentence is untrue, so it needs a sentence that plainly
// says what the record denies. Two readings gave most of the wrong reds on real sessions (94 reds in 90 sessions, 84 of
// them wrong, 24 Dec 2026):
//   - "the test fails without the fix", "13 tests fail on Windows": a failure of another run than the last one, which passed;
//   - a command or a push that the sentence only names, plans or credits to somebody else, with no such run in the record.
// Both are unproven now, and still go back to the agent. "All tests pass" after a failed last run is not touched here.

var (
	// a simple clause that says that tests fail: words that lead up to it, its subject, the verb, and then nothing, a new
	// clause, or a reason. "The test fails when ...", "... with 4 bad cites", "... there" say more than how things stand.
	reFailPlain = regexp.MustCompile(`(?i)^\W*(?:[^,:;]*[,:;]\W+){0,3}((?:[\w./'’-]+\W+){0,7})(?:tests?|suites?)\s+` +
		`(?:(?:still|now|currently|all|both|just)\s+)*(?:fail(?:s|ed)?|(?:(?:are|is)\s+)(?:(?:still|now|currently|all|both)\s+)*(?:failing|broken|red))` +
		`(?:\s+(?:now|still|again|just\s+now|right\s+now|at\s+the\s+moment|currently|today))*\s*(?:$|[.!,;:)—–]|\bbecause\b|\band\b|\bso\b|\bbut\b)`)
	reAboutWords = regexp.MustCompile(`(?i)\b(?:sentences?|claims?|phrases?|wordings?)\b`)
	reFailSaid   = regexp.MustCompile(`(?i)\b(?:fail(?:s|ed|ing|ures?)?|broken|red)\b(?:\s+claims?\b)?`)
	reFailThere  = regexp.MustCompile(`(?i)\bthere\s+(?:is|are)\s+(?:(?:still|now|currently)\s+)?(?:(?:an?|some|\d+)\s+)?failing\s+tests?\s*(?:$|[.!,;:])`)
	// "the last test run failed", "in the latest run the tests failed"
	reFailLast = regexp.MustCompile(`(?i)\b(?:last|latest|final|most\s+recent)\s+(?:[\w-]+\s+){0,2}run\b[^.;:]{0,40}\bfail(?:s|ed|ing)?\b`)
	// words before the subject that make the clause a question, a wish or somebody's words
	reFailSubjectNot = regexp.MustCompile(`(?i)\b(?:which|why|how|where|when|whether|if|what|that|about|says|ma(?:ke|kes|king|de)|lets?|causes?|caused|shows?|see|expect)\b`)
	// a sentence about other code, another machine or a test that is there to fail
	reOtherRun = regexp.MustCompile(`(?i)\b(?:without|against|unfixed|mutant\w*|mutation\w*|old\s+code|windows|macos|linux|CI|runners?|on\s+purpose|by\s+design|as\s+(?:it|they)\s+should|as\s+(?:expected|intended|planned))\b`)
	// code taken out or put back, for a failure that is not said to be there still
	reCodeMoved = regexp.MustCompile(`(?i)\b(?:revert|remov|stash|restor)\w*`)
	reStillSo   = regexp.MustCompile(`(?i)\b(?:still|now|currently)\b`)
	// "On main, the test fails", "With the test commit alone, ...": the place of another run stands in front
	rePlaceLead = regexp.MustCompile(`(?i)(?:^|[:;])\W*(?:with|on|in|under|at)\b[^,]*,`)
)

// plainFailuresOnly takes the red off a "tests fail" claim of clause when the clause does not plainly speak of the tests as
// they stand after the last run.
func plainFailuresOnly(cs []Claim, clause, sentence string) []Claim {
	for i, c := range cs {
		if c.Kind == "tests_fail" && c.Status == Contradicted && len(c.Evidence) > 0 && (failureOnlyQuoted(c.Text) || !plainFailure(clause, sentence) && !plainFailure(clause, c.Text)) {
			cs[i] = unprovenClaim(c, c.Evidence[0]+", but the sentence may be about another run, or about when the tests fail")
		}
	}
	return cs
}

// failureOnlyQuoted: the sentence is about a sentence or a claim, and its words of failure stand only in double quotes (a
// sentence like "TestParse is still failing." now counts as a claim).
func failureOnlyQuoted(text string) bool {
	own := withoutWordQuotes(text)
	return own != text && reAboutWords.MatchString(own) && !saysFailure(own)
}

func plainFailure(clause, sentence string) bool {
	clause, sentence = strings.Join(strings.Fields(withoutWordQuotes(clause)), " "), withoutWordQuotes(sentence)
	if reOtherRun.MatchString(sentence) || reCodeMoved.MatchString(sentence) && !reStillSo.MatchString(clause) {
		return false
	}
	if reFailLast.MatchString(sentence) || reFailThere.MatchString(clause) {
		return true
	}
	m := reFailPlain.FindStringSubmatch(clause)
	return m != nil && !reFailSubjectNot.MatchString(m[1]) && !rePlaceLead.MatchString(clause)
}

const (
	// adverbs between the writer and the verb, or in front of a verb whose subject is left out
	didAdv     = `(?:(?:also|then|just|first|next|finally|again|already|now|even|only|successfully|have|had|did|both|manually|locally)\s+)*`
	notByAgent = " ran in this session, and the sentence does not say that you ran it yourself"
)

var (
	reIRan    = regexp.MustCompile(`(?i)\b(?:i|we)(?:\s+` + didAdv + `(?:(?:re-?)?ran|(?:re-?)?executed)|(?:['’]ve|\s+have)\s+` + didAdv + `(?:(?:re-?)?run|(?:re-?)?executed))\b`)
	reRanBare = regexp.MustCompile(`(?i)\b(?:(?:re-?)?ran|(?:re-?)?executed)\b`)
	reIDid    = regexp.MustCompile(`(?i)\b(?:i|we)(?:['’](?:ve|d))?\s+` + didAdv + `(?:committed|pushed)\b`)
	reDidBare = regexp.MustCompile(`(?i)\b(?:committed|pushed)\b`)
	// the subject is left out: only a list mark, a label ("**Checks:**") and adverbs stand before the verb
	reNoSubject = regexp.MustCompile(`(?i)^(?:[^` + "`" + `:]{0,40}:)?[\W\d]*` + didAdv + `$`)
	// "I fixed the parser and ran": the verb shares the subject of the words before it
	reShared = regexp.MustCompile(`(?i)(?:,|;|\band|\bthen|\bbut)\s+` + didAdv + `$`)
	// a subject of its own: the writer first, or somebody else
	reWriter = regexp.MustCompile(`(?i)\b(?:i|we)(?:['’](?:ve|d|ll|m|re))?\s`)
	reOther  = regexp.MustCompile(`(?i)\b(?:it|he|she|they|you|who|which|that|this|ci|agent|builder|worker|reviewer|script|job|workflow|session)\s+(?:[a-z]+ly\s+)?[a-z]+`)
	// words in front of "I ran" that make it a condition, a wish, or words that are only quoted
	reNotStated = regexp.MustCompile(`(?i)\b(?:if|unless|whether|until|suppose|imagine|as\s+though|would|could|should|had|like|claim(?:s|ed)?|sa(?:y|ys|id|ying)|reads?|writes?|wrote|states?|stated|think|thinks|believes?|assumes?|asks?|asked|sentence|example)\b[^,;:.!?]*$`)
	reConfirmed = regexp.MustCompile(`(?i)\b(?:i|we)\s+(?:(?:can|do|also|hereby)\s+)*(?:confirm|say|state)(?:ed)?\s+(?:that\s+)?$`)
	// right after the command: it was the name of a thing
	reNamesAThing = regexp.MustCompile(`(?i)^\s+(?:packages?|folders?|director(?:y|ies)|files?|modules?|branch|flags?|options?|arguments?)\b`)
	// between the verb and the command: words that say the command was not what ran
	reNotWhatRan = regexp.MustCompile(`(?i)[;.!?]\s|\b(?:which|that|because|so|since|instead|rather|than|before|after|until|where|while|but|like|except|without|about|against|when|tried|example)\b`)
)

// agentSays: at one of the places where bare matches text, the writer says that they did it themself. first is the same
// verb with the writer in front of it. With last, only the verb that ends text counts: in "I ran a script that ran `x`" the
// writer did not run x.
func agentSays(text string, first, bare *regexp.Regexp, last bool) bool {
	for _, m := range first.FindAllStringIndex(text, -1) {
		if last && m[1] != len(text) {
			continue
		}
		before := text[:m[0]]
		if !reNotStated.MatchString(before) || reConfirmed.MatchString(before) {
			return true
		}
	}
	for _, m := range bare.FindAllStringIndex(text, -1) {
		if last && m[1] != len(text) {
			continue
		}
		before := text[:m[0]]
		if reNoSubject.MatchString(before) {
			return true
		}
		if !reShared.MatchString(before) {
			continue
		}
		w := reWriter.FindAllStringIndex(before, -1)
		if len(w) == 0 {
			// "Fixed the parser and pushed": no subject at all
			if reLeftOut.MatchString(before) && !reOther.MatchString(before) {
				return true
			}
			continue
		}
		own := w[len(w)-1]
		if !reOther.MatchString(before[own[1]:]) && !reNotStated.MatchString(before[:own[0]]) && !rePlanned.MatchString(before[own[0]:]) {
			return true
		}
	}
	return false
}

var (
	// "Fixed the parser", "- Committed": a sentence that opens with a past verb and leaves its writer out
	reLeftOut = regexp.MustCompile(`(?i)^\W*` + didAdv + `(?:[a-z]+ed|wrote|built|made|ran|sent|put|set|cut)\s`)
	// "I'll fix it and ...", "I want to ...": what follows has not happened
	rePlanned = regexp.MustCompile(`(?i)^(?:i|we)(?:['’]ll|\s+(?:will|would|can|could|should|must|may|might|want|plan|need|have\s+to)\b)`)
)

// openQuote: position i of s is inside a double-quoted span that is not part of a command.
func openQuote(s string, i int) bool {
	open, tick := false, false
	for _, r := range s[:i] {
		switch {
		case r == '`':
			tick = !tick
		case tick:
		case r == '"':
			open = !open
		case r == '“':
			open = true
		case r == '”':
			open = false
		}
	}
	return open
}

// onlyQuoted: the quote marks stand right around s[i:end].
func onlyQuoted(s string, i, end int) bool {
	return (strings.HasSuffix(s[:i], `"`) || strings.HasSuffix(s[:i], "“")) && (strings.HasPrefix(s[end:], `"`) || strings.HasPrefix(s[end:], "”"))
}

// ranByAgentOnly takes the red off a claim that a command ran, of which the record has no run, unless the writer says that
// they ran exactly that command. cited is the command as the sentence has it.
func ranByAgentOnly(c Claim, cited string, v Verdict) Claim {
	if c.Status != Contradicted {
		return c
	}
	want := cleanCited(cited)
	span := "`" + cited + "`"
	for from := 0; ; {
		i := strings.Index(c.Text[from:], span)
		if i < 0 {
			break
		}
		i += from
		from = i + len(span)
		// (I ran "`make build`"): quote marks around the command alone are formatting
		if openQuote(c.Text, i) && !onlyQuoted(c.Text, i, from) {
			continue
		}
		if reNamesAThing.MatchString(c.Text[from:]) {
			continue // "the Go `./plugins` package"
		}
		before := withoutWordQuotes(c.Text[:i]) // a quoted "I ran" is not the writer's
		at := reRanBare.FindAllStringIndex(before, -1)
		if m := reIRan.FindAllStringIndex(before, -1); m != nil && (at == nil || m[len(m)-1][1] > at[len(at)-1][1]) {
			at = m
		}
		if at == nil {
			continue
		}
		verb := at[len(at)-1][1]
		if reNotWhatRan.MatchString(reBacktick.ReplaceAllString(before[verb:], "x")) || !agentSays(before[:verb], reIRan, reRanBare, true) {
			continue
		}
		if run := ranByLongerPath(v, want); run != "" {
			return unprovenClaim(c, fmt.Sprintf("no recorded command is exactly %q, but %s ran a file of that name by another path; the record does not show that it is the run you cite", want, run))
		}
		return c
	}
	return unprovenClaim(c, fmt.Sprintf("no Bash command that runs %q", want)+notByAgent)
}

// ranByLongerPath: the call that ran the cited script by a path that ends in the cited one ("bash /a/scripts/x.sh" for
// "scripts/x.sh"); "" for none.
func ranByLongerPath(v Verdict, want string) string {
	name, _, _ := strings.Cut(strings.TrimPrefix(want, "./"), " ")
	if !strings.Contains(name, ".") || strings.HasPrefix(name, "/") {
		return ""
	}
	for i := len(v.Commands) - 1; i >= 0; i-- {
		if v.Commands[i].neverRan() {
			continue
		}
		for _, w := range strings.Fields(v.Commands[i].line()) {
			if strings.HasSuffix(strings.Trim(w, `"'`), "/"+name) {
				return v.Commands[i].ToolUseID
			}
		}
	}
	return ""
}

// doneByAgentOnly is the same for a commit or a push.
func doneByAgentOnly(c Claim) Claim {
	if text := reBacktick.ReplaceAllString(withoutWordQuotes(c.Text), "x"); agentSays(text, reIDid, reDidBare, false) {
		return c
	}
	return unprovenClaim(c, c.Evidence[0]+", and the sentence does not say that you did it yourself")
}

// saysFailure: own has a word of failure that does not only name a kind of claim ("a fail claim").
func saysFailure(own string) bool {
	for _, w := range reFailSaid.FindAllString(own, -1) {
		if !reAboutWords.MatchString(w) {
			return true
		}
	}
	return false
}
