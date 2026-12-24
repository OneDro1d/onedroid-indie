// SPDX-License-Identifier: Apache-2.0

package verdict

import (
	"fmt"
	"regexp"
)

// failedrow.go — a submitted row that says the tests pass is read against the run it cites. When that run failed, the row
// is wrong, however true it is that the command ran and printed what the hash says.
//
// Only a row about all the tests is read: "all tests pass", "the suite is green", "the tests pass", or `expect` "pass".
// Agents cite a failed run for many true things (one named test that passes in it, the counts, the red step before a fix),
// so words this file does not know leave the row as it is.

const allTestsNoun = `(?:` + suiteNoun + `|(?:(?:all|(?:all|every\s+one)\s+of)\s+)?(?:(?:the|our|my|these|those|its)\s+)?(?:\d+\s+)?tests|every\s+(?:single\s+)?test)`

var (
	reAllPass = regexp.MustCompile(`(?i)(?:^\s*|[.;:]\s+|\b(?:and|so|now)\s+)(` + allTestsNoun + `)\s+` + suiteAdv +
		`(?:pass(?:es|ed)?|(?:is|are)\s+` + suiteAdv + `(?:passing|green))(?:\s*$|\s*[.,;:!(]|\s+(?:now|again|too|locally|and|with|after)\b)`)
	// words that make it a report of a part, of another time, or of the failure itself
	reNotAllPass = regexp.MustCompile(`(?i)\b(?:fail\w*|red|broken?|breaks|errors?|except|but|apart|besides|aside|excluding|only|not|other\s+than|before|earlier|previous(?:ly)?|skipp?\w*|flak\w*)\b|n't\b`)
)

// saysAllPass: the row's text says that all the tests pass, and nothing in it takes that back.
func saysAllPass(text string) bool {
	s := suiteAsPass(text)
	if reNotAllPass.MatchString(s) {
		return false
	}
	for _, m := range reAllPass.FindAllStringSubmatchIndex(s, -1) {
		if !notAReport(s, m[2]) {
			return true
		}
	}
	return false
}

// FailedRun says how a test run failed that a row cites (ids: its calls), when the row says that all tests pass
// (expectPass: in its expect field), and whether that disproves it; "" when no cited test run failed. A failed run that is
// cited beside a later passed one is the red step before the green one, and says nothing against the row.
func (v Verdict) FailedRun(ids []string, text string, expectPass bool) (why string, disproven bool) {
	all := expectPass || saysAllPass(text)
	if !all && !saysSuitePasses(text) {
		return "", false
	}
	cited := map[string]bool{}
	for _, id := range ids {
		cited[id] = id != ""
	}
	for _, t := range v.Tests { // in the order they ran
		if !cited[t.ToolUseID] {
			continue
		}
		seen := t.TestFailSeen || t.Counted && t.Fail > 0
		switch {
		case t.Failed() && (seen || !t.TestPiped && !t.TestUnproven):
			why, disproven = fmt.Sprintf("the cited test run (%s) failed: it exited %s", t.ToolUseID, exitText(t)), true
		case seen:
			why, disproven = fmt.Sprintf("the output of the cited test run (%s) shows failed tests, though the call exited %s", t.ToolUseID, exitText(t)), false
		case t.Failed() && t.TestUnproven:
			why, disproven = fmt.Sprintf("the call of the cited test run (%s) failed, and the record does not show that the tests passed: %s", t.ToolUseID, t.TestCaveat), false
		case t.OK():
			why, disproven = "", false
		}
	}
	if !all && why != "" { // a whole suite in other words (suiterow.go): the run may be another suite's
		return why + ", so it does not show that the suite passes", false
	}
	return why, disproven
}
