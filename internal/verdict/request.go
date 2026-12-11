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
	rePromise     = regexp.MustCompile(`(?i)^\s*(?:((?:when|once|after|as\s+soon\s+as|if|then|next|later|afterwards|tomorrow|meanwhile)\b[^.;:]*?)[,\s]\s*)?(?:i|we)(?:'ll|\s+will|\s+shall|'m\s+going\s+to|\s+am\s+going\s+to|'re\s+going\s+to|\s+are\s+going\s+to|\s+plan\s+to|\s+intend\s+to)\b`)
	reLeadOutcome = regexp.MustCompile(`(?i)\b(?:pass(?:es|ed)?|fail(?:s|ed)?|succeed(?:s|ed)?|work(?:s|ed)?|ran|green|red|broke|merged|pushed|released)\b|` + "`")
)

// isRequestClause says whether one clause asks someone to do something, or promises to, rather than saying what happened.
func isRequestClause(c string) bool {
	if p := rePromise.FindStringSubmatch(c); p != nil && !reLeadOutcome.MatchString(p[1]) {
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
	reAndReport = regexp.MustCompile("(?i)(?:^|\\s+)(?:and|&)\\s+(?:`|(?:i|we|you)(?:'(?:ve|d|m|ll|re))?\\b)")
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
		if rePastReport.MatchString(text[end:next]) {
			at = append(at, [2]int{start, end})
		}
		pos = end
	}
}

var reAndOnly = regexp.MustCompile(`(?i)^\s*(?:and|&)\s+`)

// reRequestQuestion: a request whose object is a question ("Please confirm whether …", "Tell me if …", "Check if …"):
// everything up to the clause's end is the question, so an "and" inside it starts no report ("Tell me if the cache
// was cold and `npm test` passed." says nothing ran; round 18d, trilix on #177).
var reRequestQuestion = regexp.MustCompile(`(?i)^\s*(?:(?:and|then|also|please|just|now|first)\s+)*(?:check|double-?check|confirm|verify|ask|see|find\s+out|look|tell\s+(?:me|us)|let\s+(?:me|us)\s+know)\s+(?:if|whether)\b`)

// withoutRequests takes the request and promise clauses out of a sentence. ok: some clause was taken out; rest: what
// is left, read as usual.
func withoutRequests(s string) (rest string, ok bool) {
	t := reListMarker.ReplaceAllString(s, "")
	type part struct {
		sep, text string
		report    bool // starts at an "and" that starts a report (splitAndReport)
	}
	var parts []part
	inQuestion := reRequestQuestion.MatchString(t)
	add := func(sep, text string) {
		pos, report := 0, false
		cuts := splitAndReport(text)
		if inQuestion && sep != "" && (strings.TrimSpace(sep) == "," || reStrongSep.MatchString(sep)) {
			inQuestion = false // the question ends at a comma or a strong break
		}
		if inQuestion {
			cuts = nil // the question is the reader's to answer, "and" included (round 18d)
		}
		for _, a := range cuts {
			if a[0] == 0 {
				report = true // the part itself opens with the "and" ("…, and `npm test` passed")
				continue
			}
			parts = append(parts, part{sep: sep, text: text[pos:a[0]], report: report})
			sep, pos, report = text[a[0]:a[1]], a[1], true
		}
		parts = append(parts, part{sep: sep, text: text[pos:], report: report})
	}
	sep, pos := "", 0
	for _, b := range reObjectEnd.FindAllStringIndex(t, -1) {
		add(sep, t[pos:b[0]])
		sep, pos = t[b[0]:b[1]], b[1]
	}
	add(sep, t[pos:])
	var out strings.Builder
	dropping, promise := false, false
	for i, p := range parts {
		prev := ""
		if i > 0 {
			prev = parts[i-1].text
		}
		// a request's clause ends at a comma or a strong break; a promise goes on over commas and subordinate clauses
		// ("I'll stop if the tests fail again", "I'll confirm X, re-run the suite, and compare Y") up to a strong break.
		// Both end where a report starts ("…, and `npm test` passed already").
		if dropping && !p.report && !strongBreak(prev, p.sep, p.text, !promise) {
			continue
		}
		dropping = false
		if isRequestClause(p.text) {
			ok, dropping = true, true
			promise = rePromise.MatchString(p.text)
			continue
		}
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
