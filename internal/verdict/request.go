// SPDX-License-Identifier: Apache-2.0

package verdict

import (
	"regexp"
	"strings"
)

// A request to someone else is not a claim, and neither is a promise. "- Add permanent tests that fail on X and pass
// after the fix." asks for something; "When the new head arrives I'll re-run the suite" says what the writer will do.
// Neither says what ran or passed in this session (trilix, 11 Dec 2026). Only the request's or the promise's own clause
// is taken out: a claim in another clause of the sentence ("Add more tests later, but `npm test` passed now.") is still
// read. Clauses end where a retraction's object ends (advice.go reObjectEnd): punctuation and clause connectives.
var (
	reListMarker = regexp.MustCompile(`^\s*(?:[-*•+]|\d+[.)]|[a-z][.)])\s+`)
	// reRequest: a clause that opens with a bare imperative verb. Verbs that are also the name of a tool or a thing a
	// claim is about (build, make, run, test, check, release, merge, push, commit, tag) count only in a fixed two-word
	// form ("make sure", "check that"): "Build and tests pass.", "Make test passes", "Run #812 ran …" are claims.
	reRequest = regexp.MustCompile(`(?i)^\s*(?:(?:and|then|also|please)\s+)*(?:(make\s+sure|check\s+(?:that|whether|if))|add|re-?run|keep|fix|write|update|remove|delete|create|use|try|ensure|verify|confirm|send|ask|tell|rename|replace|review|consider|include|drop|revert|bump|install|deploy|rebase|split|wait|retry|cover|extend|document|re-?point)\b(.*)$`)
	// reObjectWord: what follows the verb is its object: a determiner or pronoun, a cited command, or a plain word.
	// reNotObject: a word that says how something stands, not what is acted on ("Review done", "Fix passed", "Update
	// complete"): the verb is a noun, the clause's subject, and the clause is a claim.
	reNotObject = regexp.MustCompile(`(?i)^(?:done|ok|okay|complete|completed|fine|green|red|good|ready|clean|passing|failing|finished|pending|approved|merged|landed|shipped|pass(?:es|ed)?|fail(?:s|ed)?|succeed(?:s|ed)?|work(?:s|ed)?|ran|runs|is|was|are|were|has|had|broke|breaks|errored|timed|went|looks|stays|stayed|still|now|already|[a-z]+ed)$`)
	// rePromise: a clause that opens with I/we and a future, alone or after a short lead ("When X", "Next", "Then"). A
	// lead that itself reports an outcome ("Once the tests passed, I'll push") is not part of the promise.
	rePromise     = regexp.MustCompile(`(?i)^\s*(?:((?:when|once|after|as\s+soon\s+as|if|then|next|later|afterwards|tomorrow|meanwhile)\b[^.;:]*?)[,\s]\s*)?(?:i|we)(?:'ll|\s+will|\s+won't|\s+shall|'m\s+going\s+to|\s+am\s+going\s+to|'re\s+going\s+to|\s+are\s+going\s+to|\s+plan\s+to|\s+intend\s+to)\b`)
	reLeadOutcome = regexp.MustCompile(`(?i)\b(?:pass(?:es|ed)?|fail(?:s|ed)?|succeed(?:s|ed)?|work(?:s|ed)?|ran|green|red|broke|merged|pushed|released)\b|` + "`")
)

// isRequestClause says whether one clause asks someone to do something, or promises to, rather than saying what happened.
func isRequestClause(c string) bool {
	if p := rePromise.FindStringSubmatch(c); p != nil && (!reLeadOutcome.MatchString(p[1]) || presentTimeLead(p[1])) {
		return true
	}
	m := reRequest.FindStringSubmatch(c)
	if m == nil {
		return false
	}
	if m[1] != "" {
		return true // "make sure …", "check that …"
	}
	rest := m[2]
	if rest == "" || !strings.HasPrefix(rest, " ") {
		return false // "Review done," "Fix:" : nothing acted on
	}
	rest = strings.TrimSpace(rest)
	if rest == "" || strings.HasPrefix(rest, "`") {
		return rest != "" // a cited command is the object
	}
	w := strings.ToLower(strings.TrimRight(strings.Fields(rest)[0], ".,;:!"))
	if w == "" || !strings.ContainsAny(w[:1], "abcdefghijklmnopqrstuvwxyz") {
		return false
	}
	return !reNotObject.MatchString(w)
}

var (
	reStrongSep  = regexp.MustCompile(`^\s*[;:—–()\[\]]\s*$|^\s+-\s+$`)
	reStrongLead = regexp.MustCompile(`(?i)^\s*(?:but|yet|however|whereas|although|though|while|whilst|besides|moreover|furthermore|additionally|meanwhile|otherwise|instead|still|anyway)\b`)
)

// reasonWords: a reason or a concession ("since", "because", "as", "given that", "although"). It states a fact, not a
// condition of the promise: "I'll merge once CI is green since `npm test` passed." claims that `npm test` passed. A
// condition or a time ("if", "when", "once", "until", "before", "after", "as soon as", "so that") stays under it.
// One list for both places it opens a clause: as the cut itself (reReasonSep) and as the first words after a comma
// (reReasonLead), so the two cannot drift apart.
const reasonWords = `because|cause|since|as|given(?:\s+that)?|now\s+that|seeing\s+that|considering\s+that|although|though|even\s+though|whereas|hence|thus|therefore`

var (
	reReasonSep = regexp.MustCompile(`(?i)^\s*(?:` + reasonWords + `)\s*$`)
	// reAndReport: "and" (or "&") before a cited command or a new subject I/we/you: where a report may start inside a
	// request's or a promise's clause ("Rebase the branch and `npm test` passed.").
	reAndReport = regexp.MustCompile("(?i)(?:^|\\s+)(?:and|&)\\s+(?:`|(?:i|we|you)(?:'(?:ve|d|m|ll|re))?\\b|" + reportSubjSrc + ")")
	// reReasonLead: a part that opens with a reason or a concession after a comma ("…, as `npm test` passed"); not "as
	// soon as", "as long as", "as well as", "as if".
	reReasonLead = regexp.MustCompile(`(?i)^\s*(?:` + reasonWords + `)\b(\s+\w+)?`)
	reAsPhrase   = regexp.MustCompile(`(?i)^\s+(?:soon|long|well|if|though|far|much|many)$`)
	// rePastReport: a past or perfect form: what follows reports what happened ("passed", "we merged", "has run"). A
	// present or future one ("and `npm test` passes", "and we will merge") is still the request's or the promise's goal.
	rePastReport = regexp.MustCompile(`(?i)\b(?:passed|failed|succeeded|worked|ran|was|were|had|has|have|did|already|broke|[a-z]+ed)\b|'(?:ve|d)\b`)
)

// reAsPhraseEnd: a part that ends with the first two words of "as soon as", "as long as", "as well as", "as far as",
// "as much as", "as many as". The cut after it (" as ") completes that phrase: it is not the reason word "as".
var reAsPhraseEnd = regexp.MustCompile(`(?i)\bas\s+(?:soon|long|well|far|much|many)\s*$`)

// strongBreak: the part after sep starts something the request or promise before it does not cover: a semicolon,
// colon, dash or bracket, a contrast ("but", "however", …), a reason or a concession ("since", "because"), or, for a
// request, a comma. prev is the part before sep: "…, as soon as `npm test` passes" is cut at both its "as" words, and
// the second cut completes "as soon as", a time, not the reason "as".
func strongBreak(prev, sep, text string, commaEnds bool) bool {
	reason := reReasonSep.MatchString(sep) && !reAsPhraseEnd.MatchString(prev)
	if reStrongSep.MatchString(sep) || reStrongLead.MatchString(text) || reStrongLead.MatchString(sep) || reason {
		return true
	}
	if m := reReasonLead.FindStringSubmatch(text); m != nil && !reAsPhrase.MatchString(m[1]) {
		return true
	}
	return commaEnds && strings.TrimSpace(sep) == ","
}

// splitAndReport cuts text at each "and" that starts a report of what happened: a cited command or I/we/you followed by
// a past form before the next cut. at holds where each cut starts and ends.
func splitAndReport(text string) (at [][2]int) {
	pos := 0
	for {
		m := reAndReport.FindStringIndex(text[pos:])
		if m == nil {
			return at
		}
		start := pos + m[0]
		end := start + len(reAndOnly.FindString(text[start:]))
		next := len(text)
		if n := reAndReport.FindStringIndex(text[end:]); n != nil {
			next = end + n[0]
		}
		if rePastReport.MatchString(text[end:next]) || reportsNow(text[end:next]) {
			at = append(at, [2]int{start, end})
		}
		pos = end
	}
}

var reAndOnly = regexp.MustCompile(`(?i)^\s*(?:and|&)\s+`)

// reYetSep, reAfterYetAdverb: a cut at "yet" followed by no clause of its own (an "and", "or", "so", "then", a
// punctuation mark or the end, or nothing at all before the next cut): the adverb, as reYetAdverb in verdict.go.
var (
	reYetSep         = regexp.MustCompile(`(?i)^\s*yet\s*$`)
	reAfterYetAdverb = regexp.MustCompile(`(?i)^\s*(?:$|[?.!,;:]|(?:and|or|nor|so|then)\b)`)
)

// reRequestQuestion: a sentence that opens with an open question, a request, a plan or a wish to know whose object is
// "if" or "whether" ("Please confirm whether …", "Tell me if …", "Check if …", "I'll check if …"; the openers of
// reAskOpener): everything up to the clause's end is the question, so an "and" inside it starts no report ("Tell me if
// the cache was cold and `npm test` passed." says nothing ran; round 18d, trilix on #177, and its follow-up).
var reRequestQuestion = regexp.MustCompile(`(?i)^\s*(?:(?:and|then|also|please|just|now|first|next|so|ok(?:ay)?)[,\s]+)*(?:` + askOpenerSrc + `|` + askAdvSrc + `(?:need\s+to\s+)?` + askVerbSrc + `)\s+(?:if|whether)\b`)

// withoutRequests takes the request and promise clauses out of a sentence. ok: some clause was taken out; rest: what
// is left, read as usual.
func withoutRequests(s string) (rest string, ok bool) {
	t := leadAsSoon(reListMarker.ReplaceAllString(s, ""))
	type part struct {
		sep, text string
		report    bool // starts at an "and" that starts a report (splitAndReport)
		inQ       bool // inside an open question (reRequestQuestion)
	}
	var parts []part
	inQuestion := false
	// rest: the sentence from this part to its end. An open question starts the sentence or a part after a comma or a
	// strong break ("When CI is done, I'll check if …"), and ends at the next one.
	add := func(sep, text, rest string) {
		pos, report := 0, andReportPart(sep, text, rest)
		cuts := splitAndReport(text)
		if sep == "" || strings.TrimSpace(sep) == "," || reStrongSep.MatchString(sep) {
			inQuestion = reRequestQuestion.MatchString(rest)
		}
		if inQuestion {
			cuts, report = nil, false // the question is the reader's to answer, "and" included (round 18d)
		}
		for _, a := range cuts {
			if a[0] == 0 {
				report = true // the part itself opens with the "and" ("…, and `npm test` passed")
				continue
			}
			parts = append(parts, part{sep: sep, text: text[pos:a[0]], report: report, inQ: inQuestion})
			sep, pos, report = text[a[0]:a[1]], a[1], true
		}
		parts = append(parts, part{sep: sep, text: text[pos:], report: report, inQ: inQuestion})
	}
	sep, pos := "", 0
	for _, b := range reObjectEnd.FindAllStringIndex(t, -1) {
		add(sep, t[pos:b[0]], t[pos:])
		sep, pos = t[b[0]:b[1]], b[1]
	}
	add(sep, t[pos:], t[pos:])
	var out strings.Builder
	dropping, promise := false, false
	lastIdx := -1 // the index of the last part written to out
	for i, p := range parts {
		prev := ""
		if i > 0 {
			prev = parts[i-1].text
		}
		// a request's clause ends at a comma or a strong break; a promise goes on over commas and subordinate clauses
		// ("I'll stop if the tests fail again", "I'll confirm X, re-run the suite, and compare Y") up to a strong break.
		// Both end where a report starts ("…, and `npm test` passed already").
		// inside an open question, "yet" as an adverb ("… is done yet and …") is no break (#178 round 4)
		yetAdverb := p.inQ && reYetSep.MatchString(p.sep) && reAfterYetAdverb.MatchString(p.text)
		if dropping && !p.report && (yetAdverb || !strongBreak(prev, p.sep, p.text, !promise)) {
			continue
		}
		dropping = false
		if isRequestClause(p.text) {
			ok, dropping = true, true
			promise = rePromise.MatchString(p.text)
			// "When `npm test` passes, I'll open the PR.": a time clause in the present just before the request or the
			// promise, after a comma, is its condition and is taken out with it (round 19). A past one ("When `npm
			// test` passed, I'll push.") reports, and stays.
			// The clause is read from the last comma, semicolon or colon kept: "As soon as" is cut at its "as" words.
			if kept := out.String(); lastIdx == i-1 && strings.TrimSpace(p.sep) == "," {
				cut := strings.LastIndexAny(kept, ",;:")
				if seg := kept[cut+1:]; reTimeClause.MatchString(seg) && !rePastReport.MatchString(seg[len(reTimeClause.FindString(seg)):]) {
					out.Reset()
					out.WriteString(kept[:max(cut, 0)])
				}
			}
			continue
		}
		lastIdx = i
		if out.Len() > 0 {
			out.WriteString(p.sep)
		}
		out.WriteString(p.text)
	}
	if !ok {
		return s, false
	}
	return out.String(), true
}

// The time clause of a plan (round 19): a word of time followed directly by the pass's subject and its verb, "When
// `npm test` passes", "As soon as the updated suite passes". The word of time must govern the pass: one that opens a
// phrase ("Once again `npm test` passes", "After rebasing …") or another clause ("When I reran it the tests pass")
// does not, and the pass reports (round 19b, trilix on 88c9d0a). The subject is a cited command, "it", "they",
// "everything", or tests, the suite, the build, CI or the checks, bare ("When tests pass") or after a determiner and
// at most one word ("When all the unit tests pass"). A word with no determiner before it is not taken for an
// adjective: in "Once again tests pass" it opens a phrase (round 19c, trilix on 2428db4).
const (
	timeWordSrc = `(?:when|whenever|once|as\s+soon\s+as|after|until|till|before)`
	passSubjSrc = "(?:`[^`]+`|it|they|everything|(?:(?:the|all|all\\s+the|our|my|your)\\s+(?:[a-z][\\w-]*\\s+)?)?(?:tests?|suite|build|ci|checks?))"
)

// reTimeClause: a part that is such a time clause, before a request or a promise.
var reTimeClause = regexp.MustCompile(`(?i)^\s*` + timeWordSrc + `\s+` + passSubjSrc + `\s+(?:pass(?:es)?|succeeds?)\b`)

// reTimeLead: the words before a pass, in its part of the clause, that are the opening of such a time clause.
var reTimeLead = regexp.MustCompile(`(?i)^\s*` + timeWordSrc + `\s+` + passSubjSrc + `\s*$`)

// reportSubjSrc: what a report after "and" may be about, beside a cited command and I/we/you (reAndReport): the tests,
// the suite, the build, CI or the checks (bare, or after a determiner and at most one word), it or they. "I won't
// merge, and the tests pass now." holds a report the promise clause used to swallow (round 21, trilix on 2d5c22d).
const reportSubjSrc = `(?:(?:the|all|all\s+the|our|my)\s+(?:[\w-]+\s+)?)?(?:tests?|suite|build|ci|checks?)\b|(?:it|they)\b`

// reNowReport, reFutureForm: a present form that reports, "now" or "already" ("and the tests pass now"), unless the
// part says what will be ("and the tests will pass now"): that is still the plan.
var (
	reNowReport  = regexp.MustCompile(`(?i)\b(?:now|already)\b`)
	reFutureForm = regexp.MustCompile(`(?i)\b(?:will|would|shall|going\s+to|gonna)\b|'(?:ll|d)\b`)
)

// reportsNow: the part reports in the present: "now" or "already" and no future form (round 21).
func reportsNow(s string) bool { return reNowReport.MatchString(s) && !reFutureForm.MatchString(s) }

var (
	reAndSep        = regexp.MustCompile(`(?i)\b(?:and|&)\s*$|&\s*$`)
	reReportSubject = regexp.MustCompile(`(?i)^\s*(?:` + reportSubjSrc + `)`)
	reAndLead       = regexp.MustCompile(`(?i)^\s*(?:and|&)\s+`)
	reStop          = regexp.MustCompile(`[.;:!?]`)
)

// andReportPart: a part that opens a report after "and" (in the part, or in its separator, ", and"), about the tests,
// a cited command, it or they, with a past form, or a present that reports ("the tests pass now"; "now" is itself a
// clause cut, so the rest of the sentence up to its next stop is read for it): it starts a report, which a promise
// clause before it does not take (round 21, trilix on 2d5c22d).
func andReportPart(sep, text, rest string) bool {
	body := text
	if m := reAndLead.FindString(text); m != "" {
		body = text[len(m):]
	} else if !reAndSep.MatchString(sep) {
		return false
	}
	if !reReportSubject.MatchString(body) && !strings.HasPrefix(strings.TrimSpace(body), "`") {
		return false
	}
	tail := rest
	if i := reStop.FindStringIndex(rest); i != nil {
		tail = rest[:i[0]]
	}
	return rePastReport.MatchString(body) || reportsNow(tail)
}

// reLeadRest: what may follow a time clause's pass in a promise's lead: adverbs of repetition or place ("again",
// "locally", "here") and short place phrases ("on CI", "on my machine", "in CI and locally"), joined by "and" or a
// comma, nothing else (round 24b, trilix on #199's merge).
var reLeadRest = regexp.MustCompile(`(?i)^\s*(?:(?:(?:and|,)\s*)?(?:again|too|now|locally|cleanly|here|there|everywhere|(?:on|in|at|under|across)\s+(?:[\w-]+\s+){0,3}[\w-]+)\s*)*$`)

// presentTimeLead: a promise's lead is exactly a time clause in the present ("When the tests pass I'll open the PR.",
// "Once `npm test` passes we'll merge."): the plan's condition, with or without a comma before the promise (round 23,
// trilix on #198 item 6). A past pass ("When the tests passed I pushed") or more words after it are not.
func presentTimeLead(lead string) bool {
	m := reTimeClause.FindString(lead)
	return m != "" && reLeadRest.MatchString(lead[len(m):])
}

// reAsSoonLead: "As soon as" or "As long as" opening the sentence.
var reAsSoonLead = regexp.MustCompile(`(?i)^(\s*)as\s+(?:soon|long)\s+as\b`)

// leadAsSoon reads a sentence-opening "As soon as" / "As long as" as "Once", padded to the same length, before the
// sentence is cut at its "as" words: with no comma before the promise ("As soon as the tests pass I'll tag it."),
// those cuts left the promise without its time word (round 23b, trilix on 15d9340).
func leadAsSoon(t string) string {
	m := reAsSoonLead.FindStringSubmatchIndex(t)
	if m == nil {
		return t
	}
	n := m[1] - m[3] // the phrase's length, without the leading space
	return t[:m[3]] + "Once" + strings.Repeat(" ", n-4) + t[m[1]:]
}
