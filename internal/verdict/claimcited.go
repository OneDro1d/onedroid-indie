// SPDX-License-Identifier: Apache-2.0

package verdict

import (
	"regexp"

	"github.com/OneDro1d/onedroid-indie/internal/shellcmd"
)

// passAdverbs: words that may stand between a cited command and the verb that says it passes.
const passAdverbs = `(?:now|also|all|still|both|already|again|just|finally|fully|indeed|actually|really|then|eventually|successfully|consistently|reliably|cleanly)`

var (
	// rePassAfter: what follows a cited command or test when the sentence says it passes. An adverb may stand before the
	// verb ("`npm test` already passed", "`npm test` again passed"), and "has"/"have" before the participle ("`npm test`
	// has passed"): each hid the claim before (round 17). A negation ("never", "not") or a modal ("should") is not in
	// the list, so "`npm test` never passed" is still no pass claim.
	rePassAfter = regexp.MustCompile(`(?i)^[\s,:]*(?:` + passAdverbs + `\s+)*(?:(?:has|have)\s+(?:` + passAdverbs + `\s+)*)?(?:pass(?:es|ed|ing)?|succeed(?:s|ed)?|(?:is|are) (?:now |all )?(?:green|passing))\b`)
	// reTestIdent: one test named in backticks (a Go test, a Python test, a path with a case).
	reTestIdent = regexp.MustCompile(`^(?:Test[A-Z0-9_]\w*|Test|test_\w+|\w+(?:::|\.)test_\w+)(?:/[\w./-]+)?$`)
	reFailWord  = regexp.MustCompile(`(?i)\bfail\w*`)
)

// citedPassSubject finds, in a clause that says something in backticks passes, what passes: a test runner command
// ("`cargo test --workspace` passes") or one test ("`TestParseDuration` passes"). kind is "runner" or "test", "" when the
// clause says no such thing. plain is the clause with its quoted spans removed.
func citedPassSubject(s, plain string) (cited, kind string) {
	plain = reZeroFail.ReplaceAllString(plain, " ") // "(0 failed)" says there is no failure
	if negatedText(plain) || reFailWord.MatchString(plain) {
		return "", ""
	}
	for _, m := range reBacktick.FindAllStringSubmatchIndex(s, -1) {
		if !rePassAfter.MatchString(s[m[1]:]) {
			continue
		}
		text := cleanCited(s[m[2]:m[3]])
		switch {
		case reTestIdent.MatchString(text):
			return text, "test"
		case looksLikeCommand(text) && len(shellcmd.FindFunc(text, testRunner)) > 0:
			return text, "runner"
		}
	}
	return "", ""
}
