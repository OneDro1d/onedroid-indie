// SPDX-License-Identifier: Apache-2.0

package verdict

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

// suitehalves.go — "The unit tests pass, but the integration suite still has one error." A sentence with two outcomes is set
// aside whole (shapes.go), except in this one form: two halves, each of them one named suite and its outcome and not a word
// more, but for why the one fails. It says what the same words say as two sentences, and is read so: each half against a run
// of its own suite. When one failed run was of both suites, the record does not show which of them failed: then nothing is
// disproved, and since the sentence tells of the failure itself, it is shown to the person and not sent back
// (internal/cli/prosesendback.go).

const (
	halfLead = `^\s*(?:(?:and|but|so|now|currently|then|only)\s+)?(?:(?:all|both|of|the|our|my)\s+)*`
	halfNoun = `([a-z][\w-]*)\s+(?:tests?|specs?|suite|test\s+suite)\s+`
	halfAdv  = `(?:(?:still|now|all|also|currently|again|yet)\s+)*`
	halfEnd  = `(?:\s+(?:now|again|too|yet|either|though))?\s*[.!]*\s*$`
	// why it fails: "because the database is down", "with a connection error"
	halfWhy = `(\s+(?:because|since|as|with|due\s+to|owing\s+to)\s+[^,;:()]+?)?`
	// how many errors: a number above 0, or a word that gives none ("some errors")
	troubleCount = `([1-9]\d*|an?|one|two|three|four|five|six|seven|eight|nine|ten|some|several|a\s+few|a\s+couple\s+of)`
	troubleNoun  = `(?:(?:failing|failed|broken)\s+(?:tests?|specs?|cases?)|(?:test\s+)?(?:errors?|failures?))`
	hasTrouble   = `(?:has|have|had|shows?|showed|reports?|reported)\s+` + halfAdv + `(?:` + troubleCount + `\s+)?` + troubleNoun
	// none of the one kind, and some of the other: "no errors and 3 failures"
	otherTrouble = `(?:has|have|had|shows?|showed|reports?|reported)\s+` + halfAdv + `(?:no|0|zero)\s+` + troubleNoun + `\s*,?\s*(?:(?:and|but)\s+)?` + troubleCount + `\s+` + troubleNoun
	notPassing   = `(?:(?:do|does|did)(?:\s+not|n['’]t)(?:\s+` + halfAdv + `pass)?|(?:is|are|was|were)(?:\s+not|n['’]t)\s+` + halfAdv + `(?:passing|green))`
)

var (
	reHalfPass = regexp.MustCompile(`(?i)` + halfLead + halfNoun + halfAdv + `(?:pass(?:es|ed)?|(?:is|are)\s+` + halfAdv + `(?:passing|green))` + halfEnd)
	reHalfFail = regexp.MustCompile(`(?i)` + halfLead + halfNoun + halfAdv + `(?:fail(?:s|ed)?|(?:is|are)\s+` + halfAdv + `(?:failing|red|broken)|` + hasTrouble + `|` + notPassing + `)` + halfWhy + halfEnd)
	reHalfPast = regexp.MustCompile(`(?i)\b(?:passed|failed|had|showed|reported|did)\b`)
	// a suite in trouble, inside any clause: "the integration suite still has one error, see below", "but not the e2e tests"
	reSuiteTrouble = regexp.MustCompile(`(?i)\b(?:tests?|specs?|suite)\s+` + halfAdv + `(?:` + hasTrouble + `\b|` + otherTrouble + `\b|` + notPassing + `(?:\s+(?:yet|either|though|now))?\s*(?:[.!,]|$)|errors?\s*(?:[.!,]|$))|` +
		`\b(?:tests?|specs?|suite)\s*:\s*[1-9]\d*\s+errors?\b|^\s*not\s+(?:yet\s+)?(?:the\s+)?[\w-]+\s+(?:tests?|specs?|suite)\s*[.!]*\s*$`)
)

// suiteHalf is one half of such a sentence.
type suiteHalf struct {
	label string
	fails bool
	past  bool // "passed", "did not"
	count int  // the errors it counts, 0 when it gives no number
}

// halvesOf reads the sentence as two halves about two suites, one that passes and one that fails.
func halvesOf(s string) (pass, fail suiteHalf, ok bool) {
	s = reSuiteE2E.ReplaceAllString(s, "e2e")
	at := reClauseSep.FindAllStringIndex(maskQuotes(s), -1)
	if len(at) != 1 {
		return pass, fail, false
	}
	a, okA := halfOf(s[:at[0][0]])
	b, okB := halfOf(s[at[0][1]:])
	if !okA || !okB || a.fails == b.fails || a.label == b.label {
		return pass, fail, false
	}
	if a.fails {
		a, b = b, a
	}
	return a, b, true
}

func halfOf(s string) (h suiteHalf, ok bool) {
	m := reHalfPass.FindStringSubmatch(s)
	if m == nil {
		if m = reHalfFail.FindStringSubmatch(s); m == nil {
			return h, false
		}
		h.fails = true
		h.count, _ = numOf(m[2])
		if p, f := outcomeWords(m[3]); p || f || earlierState(m[3]) || len(suiteLabelsOf(m[3])) > 0 {
			return h, false // the reason says more about how a run went
		}
		s = s[:len(s)-len(m[3])]
	}
	h.past = reHalfPast.MatchString(s)
	h.label = strings.ToLower(m[1])
	_, ok = labelTokens[h.label]
	return h, ok
}

// suiteHalvesClaims judges such a sentence, half by half. ok is false when the sentence is not one, or when the record has no
// run the passing half can rest on.
func suiteHalvesClaims(s, shown string, v Verdict) ([]Claim, bool) {
	pass, fail, ok := halvesOf(s)
	if !ok || len(v.Tests) == 0 {
		return nil, false
	}
	rep := reportCtx{suites: true, failing: []string{fail.label}}
	said, passed := "the "+fail.label+" tests still fail", "the "+pass.label+" tests pass"
	if fail.past {
		said = "the " + fail.label + " tests failed"
	}
	if pass.past {
		passed = "the " + pass.label + " tests passed"
	}
	got := clauseClaims(passed, shown, v, false, rep)
	for _, c := range plainFailuresOnly(clauseClaims(said, shown, v, false, rep), said, said) {
		if run, own := lastRunOf(v, fail.label); own && c.Status == Supported && fail.count > 0 {
			c = troubleCounted(c, run, fail.count)
		}
		got = append(got, c)
	}
	return got, true
}

var (
	reErrorsShown = regexp.MustCompile(`\b(\d+) errors?\b|\berrors=(\d+)`)
	reFailedShown = regexp.MustCompile(`\bfailures=(\d+)`)
)

// troubleCounted holds a shown failure back when the number of errors the sentence gives is not one the run's summary shows.
func troubleCounted(c Claim, run Command, n int) Claim {
	fails, errs := 0, 0
	for _, l := range strings.Split(reANSI.ReplaceAllString(run.output, ""), "\n") {
		if !reSumPytest.MatchString(l) && !strings.HasPrefix(l, "FAILED (") {
			continue
		}
		fails, errs = 0, 0 // the last summary counts
		if m := reFailedShown.FindStringSubmatch(l); m != nil {
			fails, _ = strconv.Atoi(m[1])
		}
		if m := reErrorsShown.FindStringSubmatch(l); m != nil {
			errs, _ = strconv.Atoi(m[1] + m[2])
		}
	}
	if run.Counted {
		fails = run.Fail
	}
	switch {
	case fails+errs == 0 || run.outLossy != "" || run.outAmbiguous != "" || cutOutput(run):
		return unprovenClaim(c, c.Evidence[0]+", but how many errors it had cannot be read from its output"+tellsOfFailure)
	case n != fails && n != errs && n != fails+errs:
		return unprovenClaim(c, fmt.Sprintf("%s, but its output shows %d, not %d", c.Evidence[0], fails+errs, n))
	}
	return c
}

// tellsOfFailure ends the reason of a claim that is not proven although its report tells of the failure itself.
const tellsOfFailure = "; the report itself says that tests fail"

// TellsOfTheFailure: the claim is unproven only because the record does not show which suite failed, or how often, and the
// report says that tests fail.
func (c Claim) TellsOfTheFailure() bool {
	return c.Unproven && len(c.Evidence) > 0 && strings.HasSuffix(c.Evidence[0], tellsOfFailure)
}

// sharedFailure: the failed run is also a run of another suite, which the report says fails.
func sharedFailure(run Command, label string, failing []string) bool {
	if !runFailed(run) {
		return false
	}
	for _, f := range failing {
		if f != label && runOfSuite(run, f) {
			return true
		}
	}
	return false
}

// selectsSuite: what narrowed the run is the suite itself ("tests/unit", "test_unit"), not one file of it ("tests/unit/test_a.py").
func selectsSuite(sel []string, label string) bool {
	for _, s := range sel {
		s = strings.TrimRight(strings.TrimSuffix(s, "..."), "/")
		words, named := lineWords(s[strings.LastIndex(s, "/")+1:]), false
		for _, tok := range labelTokens[label] {
			named = named || words[tok]
		}
		if !named {
			return false
		}
	}
	return len(sel) > 0
}

// wholeFailedLater: a run of every test came after the run, or there is no such run (ok is false), and it failed.
func wholeFailedLater(v Verdict, run Command, ok bool) (Command, bool) {
	whole, found := lastWholeRun(v)
	return whole, found && runFailed(whole) && (!ok || whole.order > run.order)
}
