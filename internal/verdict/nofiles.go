// SPDX-License-Identifier: Apache-2.0

package verdict

import (
	"regexp"
	"strings"
)

// "no test files" is what go prints for a package without tests: it does not say that nothing happened, as "no files" does.
var reNoTestFiles = regexp.MustCompile(`(?i)\bno test files\b(\s+(?:was|were|has|have|had|got|been|yet)\b)?`)

// saysNothing: reNothing, with go's own words left out. "No test files were pushed" is not go's: it counts.
func saysNothing(p string) bool {
	return reNothing.MatchString(reNoTestFiles.ReplaceAllStringFunc(p, func(m string) string {
		if len(m) > len("no test files") {
			return m
		}
		return " "
	}))
}

// reNonePass: "none", "neither", "nobody" or "no ... tests" before a pass, in the same part of the clause. Group 1: what
// stands between.
// reOwnSubject: a word in between that starts something new ("none of them fail and all tests pass").
// reSuiteSubject: the tests as a subject of their own, right before the pass ("with none skipped all tests pass"), unless
// reNotSubject stands before it: "none of all tests", "no test in the suite", "none of them says all tests".
var (
	reNonePass   = regexp.MustCompile(`(?i)\b(?:none|neither|nobody|no\s+one|(?:no|zero)\s+(?:\w+\s+){0,2}?tests?)\b([^,;:.|()]*?)\b(?:pass(?:es|ed|ing)?|green|succeed(?:s|ed)?)\b`)
	reOwnSubject = regexp.MustCompile(`(?i)\b(?:and|so|while|because|now\s+that|since\s+(?:(?:all|the|every)\s+){0,2}(?:tests?|suite))\b`)

	reSuiteSubject = regexp.MustCompile(`(?i)\b(?:all\s+(?:the\s+)?(?:\w+\s+)?tests|every\s+(?:\w+\s+)?test|the\s+(?:(?:whole|full|entire|test)\s+){0,2}suite)\s+(?:(?:is|are|now|still|has|have)\s+)*$`)
	reNotSubject   = regexp.MustCompile(`(?i)\b(?:of|in|from|within|across|among|for|on|to|with|by|that|whether|if|sa(?:y|ys|id|ying)|claim(?:s|ed)?|report(?:s|ed)?|stat(?:e|es|ed)|show(?:s|ed|n)?|mean(?:s|t)?|prove[sdn]?|think|thinks|thought|believe[sd]?|know|knows|knew|see|sees|saw|confirm(?:s|ed)?|check(?:s|ed)?|verif(?:y|ies|ied)|validate[sd]?|ran|test(?:s|ed)|watch(?:es|ed)?|seen|ma(?:de|ke|kes)\s+(?:sure|certain)|ensure[sd]?|guarantee[sd]?|tells?|told|promise[sd]?|expect(?:s|ed)?)\s*$`)
)

// ownSubject: what stands between the "none" and the pass starts something new, so the pass is not the "none"'s.
func ownSubject(between string) bool {
	if reOwnSubject.MatchString(between) {
		return true
	}
	at := reSuiteSubject.FindStringIndex(between)
	return at != nil && strings.TrimSpace(between[:at[0]]) != "" && !reNotSubject.MatchString(between[:at[0]])
}

// nonePass: the clause says that no test passed, or that nobody said so.
func nonePass(s string) bool {
	m := reNonePass.FindStringSubmatch(s)
	return m != nil && !ownSubject(m[1])
}
