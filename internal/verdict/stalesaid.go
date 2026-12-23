// SPDX-License-Identifier: Apache-2.0

package verdict

import (
	"fmt"
	"regexp"
	"strings"
)

// stalesaid.go — "The tests passed before I edited calc.py." after a pass and a later edit is what an agent should say when
// it does not rerun: it is true, and the record shows both halves. staleIfChanged leaves such a sentence proven and names
// the change. The reading is narrow: a sentence it does not know is held back, and rerunning or saying it plainly settles it.

const (
	changedVerb = `(?:edited|changed|modified|rewrote|touched|updated|fixed|corrected|refactored|renamed|added|removed|deleted|replaced|moved|reverted|rebased)`
	changeNoun  = `(?:edits?|changes?|modifications?|fix(?:es)?|corrections?|rewrite|refactor(?:ing)?|updates?|rebase)`
	changing    = `(?:editing|changing|modifying|rewriting|touching|updating|fixing|correcting|refactoring|renaming|adding|removing|deleting|replacing|moving|reverting|rebasing)`
	aChange     = `(?:` + changedVerb + `|` + changeNoun + `)`
	whose       = `(?:my|the|this|that|these|those|its|an?)`
	fewWords    = `(?:\s+[\w./'’-]+)`
	testsHere   = `(?:(?:the|all|my|our|these|those|every|each|full|whole|test|unit|last|of)\s+)*(?:tests?|suite|checks?|run)\s+(?:(?:all|had|have|has)\s+)*passed`
	laterWord   = `(?:afterwards?|since|then|later|subsequently)`
)

var (
	reSaidPassed = regexp.MustCompile(`(?i)\bpassed\b`)
	// a pass of now ("and still pass", "the suite is green"): the sentence claims the changed code too
	reSaidPassesNow = regexp.MustCompile(`(?i)\bpass(?:es)?\b|\b(?:is|are)\s+(?:(?:now|still|all|again)\s+)*(?:green|passing|clean)\b`)
	// "I edited x after the tests passed", "After the tests passed, I edited x": written as "passed afterwards"
	reAfterThePass = regexp.MustCompile(`(?i)\bafter\s+` + testsHere + `\b`)
	// "after that run", "after that, I": the run, not a change
	reAfterThatRun = regexp.MustCompile(`(?i)\bafter\s+(?:(?:that|this|the|my)\s+(?:(?:last|latest|full|green|test)\s+)*(?:run|pass)\b|(?:it|them|that)(\s*[,.;:]|\s*$|\s+(?:i|we)\b))`)
	// "but I have not rerun them since the edit"
	reNotRerun = regexp.MustCompile(`(?i)(?:\bnot|\bnever|n['’]t)\s+(?:been\s+)?(?:re-?run|run|repeated|re-?tested)\b[^.;]*\b(?:since|after)\b[^.;]*\b` + aChange + `\b`)
	// "passed before I edited x", "before my last edit", "on the version before this edit", "before editing x"
	reBeforeChange = regexp.MustCompile(`(?i)\b(?:before|prior\s+to)\s+(?:` + changing + `|` + whose + fewWords + `{0,2}\s+` + changeNoun +
		`|(?:i|we|it|[\w./-]+)\s+(?:(?:was|were|had|have|has|then|last|again|also)\s+)*` + changedVerb + `)\b`)
	// "but calc.py changed afterwards", "calc.py has changed since", "then I edited x"
	reChangedLater = regexp.MustCompile(`(?i)\b` + aChange + fewWords + `{0,8}\s+` + laterWord + `\b|\b` + laterWord + `,?` + fewWords + `{0,6}\s+` + aChange + `\b`)
	reChangedThen  = regexp.MustCompile(`(?i)\b` + changedVerb + fewWords + `{0,6}\s+passed afterwards\b`)
	// the pass is about the changed code: "passed after my edit", "since I changed x", "with my change", "on the changed code"
	reOnTheChange     = regexp.MustCompile(`(?i)\b(?:after|since|than|with|following|despite|on|against|for|once|when|including)\s+(?:` + whose + `|i|we|it|all|both|each|every)\b` + fewWords + `{0,5}?\s+` + aChange + `\b`)
	reSaidPassedLater = regexp.MustCompile(`(?i)\bpassed\s+(?:later|afterwards?|since|then|subsequently)\b`)
	// a change denied, made small or of something else: nothing, only the README, comments, the pull request's text
	reNoRealChange = regexp.MustCompile(`(?i)\b(?:no|not|nothing|none|never|without|unchanged|only|merely|cosmetic|comments?|docs?|documentation|readme|notes?|changelog|descriptions?|titles?|messages?|pull\s+requests?|prs?|tickets?|issues?|pages?)\b|n['’]t\b|\.md\b`)
)

// SaysChangedAfter: the claim is such a sentence.
func (c Claim) SaysChangedAfter() bool { return saysChangedAfter(c.Text) }

// saysChangedAfter: the sentence reports a pass in the past tense and says itself that the code changed after it.
func saysChangedAfter(text string) bool {
	s := reAfterThePass.ReplaceAllString(text, "passed afterwards")
	s = reAfterThatRun.ReplaceAllString(s, "afterwards$1")
	at := reSaidPassed.FindAllStringIndex(s, -1)
	if len(at) == 0 || reSaidPassesNow.MatchString(s) || reSaidPassedLater.MatchString(text) {
		return false
	}
	rest := s[at[len(at)-1][1]:] // what follows the last pass the sentence names
	switch {
	case reNotRerun.MatchString(rest):
		return true
	case reNoRealChange.MatchString(rest):
		return false
	case reBeforeChange.MatchString(rest):
		return !reOnTheChange.MatchString(strings.ReplaceAll(rest, " on the version before", " before"))
	case reChangedThen.MatchString(s) && !reNoRealChange.MatchString(s):
		return true
	}
	return reChangedLater.MatchString(rest) && !reOnTheChange.MatchString(rest)
}

const saidReason = "the tests passed (%s) and, as the sentence says, the code changed later: %s"

// saidAsItWas proves a sentence that conservativeWhy set aside only as being about an earlier state ("passed before I
// edited x", "passed earlier, but ..."), when the record shows both halves. Its words up to the pass are judged alone:
// held back for nothing but the later change means that the run it names passed and that the code changed after it.
func saidAsItWas(cs []Claim, v Verdict, red Redact) []Claim {
	if !v.LastTestStale() {
		return cs
	}
	for i, c := range cs {
		if c.Kind != "tests_pass" || !c.Unproven || len(c.Evidence) != 1 || c.Evidence[0] != whyNarrative || !saysChangedAfter(c.Text) {
			continue
		}
		at := reSaidPassed.FindAllStringIndex(c.Text, -1)
		pass := claims(c.Text[:at[len(at)-1][1]]+".", v, red)
		if len(pass) != 1 || !pass[0].HeldBackAsStale() {
			continue
		}
		last := v.Tests[len(v.Tests)-1]
		cs[i].Status, cs[i].Unproven = Supported, false
		cs[i].Evidence = []string{fmt.Sprintf(saidReason, last.ToolUseID, last.TestStale)}
	}
	return cs
}
