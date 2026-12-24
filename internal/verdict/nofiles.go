// SPDX-License-Identifier: Apache-2.0

package verdict

import "regexp"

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

// reNonePass: "none", "nobody" or "no ... tests" before a pass, in the same part of the clause. Group 1: what stands between.
// reOwnSubject: a word in between that starts something new ("none of them fail and all tests pass").
var (
	reNonePass   = regexp.MustCompile(`(?i)\b(?:none|nobody|no\s+one|no\s+(?:\w+\s+){0,2}?tests?)\b([^,;:.|()]*?)\b(?:pass(?:es|ed|ing)?|green|succeed(?:s|ed)?)\b`)
	reOwnSubject = regexp.MustCompile(`(?i)\b(?:and|so|while|because)\b`)
)

// nonePass: the clause says that no test passed, or that nobody said so.
func nonePass(s string) bool {
	m := reNonePass.FindStringSubmatch(s)
	return m != nil && !reOwnSubject.MatchString(m[1])
}
