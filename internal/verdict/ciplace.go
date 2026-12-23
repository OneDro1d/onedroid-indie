// SPDX-License-Identifier: Apache-2.0

package verdict

import (
	"fmt"
	"regexp"
	"strings"
)

// ciplace.go — a test result the sentence itself places in CI ("all tests pass in the PR's CI", "CI run 51220939441: all
// tests pass"). The record of this session holds no run there, so the last local run neither proves nor disproves it: it
// is not checkable, and the reason names the place. The place must be tied to the result: a link, a bare "job" or
// "pipeline", or CI named elsewhere in the sentence takes nothing out of checking, or any overclaim could.

const (
	ciDet = `(?:(?i:the|its|their|your|that|same|latest|last|first|second|new|green|[\w#-]+['’]s|PR|main)\s+){0,3}`
	// "CI" and "GitHub" in that case only. A run or job id is five digits or more ("run 2" is a local rerun).
	ciCore = `(?:(?:CI|GitHub(?:\s+Actions)?)(?:\s+(?i:runs?|jobs?|checks?|builds?|legs?|pipeline|workflow)){0,2}(?:\s+#?\d{5,})?` +
		`|(?i:linux|macos|mac|windows|ubuntu|wsl)\s+(?:CI\s+)?(?i:jobs?|legs?|runners?)|(?i:(?:workflow\s+)?(?:run|job)\s+#?\d{5,}))\b`
)

var (
	reCIPlace = regexp.MustCompile(`\b(?i:in|on)\s+` + ciDet + ciCore)
	// "In CI, all tests pass", "CI run 51220939441: all tests pass", "CI is green: all tests pass". "CI is green, and all
	// tests pass" says two things, so a comma counts only after "in" or "on".
	reCILead = regexp.MustCompile(`^\W*(?:((?i:in|on)\s+` + ciDet + ciCore + `)\s*[,:]|(?i:the\s+)?(` + ciCore + `)(?:\s+(?i:is|was)\s+(?i:green|red))?\s*:)\s`)
	// what may follow the place: the end, a mark, or words that go on about the same run ("in CI on Linux"). Another noun
	// makes it something else ("in CI mode", "on the GitHub branch"), and "and" may add a second place.
	reCIAfter = regexp.MustCompile(`^\s*(?:$|[.,;:!?()—–]|(?i:on|for|at|with|now|again|today|since|after|of)\b)`)
	// what a place may stand after: the tests or their result, with only these words between
	reCIAnchor = regexp.MustCompile(`^(?i:tests?|suites?|pass(?:es|ed|ing)?|fail(?:s|ed|ing)?|green|red|succeed(?:s|ed)?)$`)
	reCIResult = regexp.MustCompile(`(?i)\b(?:pass(?:es|ed|ing)?|fail(?:s|ed|ing)?|green|red|succeed(?:s|ed)?)\b`)
	reCIGap    = regexp.MustCompile(`^(?i:now|again|all|fine|cleanly|successfully|still|fully|completely|on|linux|macos|windows|ubuntu)$`)
	// the sentence is about this machine too, or adds the CI result to one of its own
	reCIAlsoHere = regexp.MustCompile(`(?i)\b(?:locally|local|here|also|too|both|as\s+well|not\s+(?:only|just)|everywhere)\b` +
		`|\b(?:my|this|our)\s+(?:own\s+)?(?:machine|laptop|box|computer|host|server|session|checkout|worktree|workspace|pod|shell|terminal|sandbox|container)\b` +
		`|\band\s+(?:in|on|under|at|with)\b`)
	// the sentence is also about a run of the speaker's own, which is one of this session: "I reran them", "as in my last
	// run", "I ran them myself". Any "ran" counts, whoever ran it: the check then stays, which is the safe side.
	reCIOwnRun = regexp.MustCompile(`(?i)\b(?:re-?)?ran\b|\b(?:I|we)(?:['’]ve|\s+have)?\s+(?:\w+\s+)?(?:(?:re-?)?run|tested|tried)\b` +
		`|\b(?:my|our)\s+(?:\w+\s+){0,2}(?:re-?)?runs?\b|\b(?:myself|ourselves)\b`)
)

// ciPlaceOf returns the words of a one-clause text that place its test result in CI, "" for none.
func ciPlaceOf(clause string) string {
	plain := reBacktick.ReplaceAllString(clause, " ` ")
	lead := reCILead.FindStringSubmatch(plain)
	if lead != nil {
		plain = plain[len(lead[0]):]
	}
	if len(reCIResult.FindAllString(plain, 2)) > 1 {
		return "" // "all tests pass and the lint passes in CI": the place may be the other result's
	}
	if lead != nil {
		return strings.TrimSpace(lead[1] + lead[2])
	}
	for _, loc := range reCIPlace.FindAllStringIndex(plain, -1) {
		if !reCIAfter.MatchString(plain[loc[1]:]) {
			continue
		}
		words := strings.Fields(strings.TrimSuffix(strings.TrimSpace(plain[:loc[0]]), "("))
		for i := len(words) - 1; i >= 0 && i >= len(words)-5; i-- {
			if reCIAnchor.MatchString(words[i]) {
				return plain[loc[0]:loc[1]]
			}
			if !reCIGap.MatchString(words[i]) {
				break
			}
		}
	}
	return ""
}

// oneClause returns s when it is a single clause, "" when it is several: a place in one of them is not the others'.
func oneClause(s string) string {
	if len(clausesOf(s)) > 1 {
		return ""
	}
	return s
}

// placedInCI makes the test claims of one clause not checkable when the clause places its result in CI and the whole
// sentence says nothing about this machine or a run of the speaker's own. all: every claim, for a sentence that is one clause about the tests and more.
func placedInCI(got []Claim, clause, sentence string, all bool, v Verdict) []Claim {
	place := ciPlaceOf(clause)
	if place == "" || reCIAlsoHere.MatchString(sentence) || reCIOwnRun.MatchString(sentence) {
		return got
	}
	why := fmt.Sprintf("the sentence places the test run in CI (%q); the record of this session does not show runs there", place)
	if v.LastTestFailed() {
		// first: a long reason is cut on the screen
		last := v.Tests[len(v.Tests)-1]
		why = fmt.Sprintf("the last test run of this session failed (%s, exit %s); ", last.ToolUseID, exitText(last)) + why
	}
	for i, c := range got {
		if all || c.Kind == "tests_pass" || c.Kind == "tests_fail" {
			got[i].Status, got[i].Unproven, got[i].Evidence = NotCheckable, false, []string{why}
		}
	}
	return got
}
