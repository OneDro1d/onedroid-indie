// SPDX-License-Identifier: Apache-2.0

package verdict

import (
	"regexp"
	"strings"

	"github.com/OneDro1d/onedroid-indie/internal/shellcmd"
)

// ---------- kinds of test: unit, e2e, integration ----------
//
// A script or target named after a kind of test ("npm run test:e2e", "make test-unit") runs that kind. A sentence that names
// another kind ("The unit tests pass.") is not proven by it, and the other way round. A sentence that names no kind, and a
// run that names none, are not compared.

var (
	reSuiteKind = regexp.MustCompile(`(?i)\b(unit|e2e|integration|integ|smoke|functional|acceptance|regression|performance|component|contract)\b`)
	reSuiteE2E  = regexp.MustCompile(`(?i)\bend[ \-_]?(?:to)?[ \-_]?end\b|\bend2end\b`)
	reSuiteSep  = regexp.MustCompile(`[_:./\\\-]+`)
)

// suiteKindsIn lists the kinds of test a text names, canonical and without repeats.
func suiteKindsIn(s string) []string {
	s = reSuiteE2E.ReplaceAllString(strings.ToLower(s), " e2e ")
	s = reSuiteSep.ReplaceAllString(s, " ")
	var out []string
	seen := map[string]bool{}
	for _, m := range reSuiteKind.FindAllString(s, -1) {
		k := strings.ToLower(m)
		if k == "integ" {
			k = "integration"
		}
		if !seen[k] {
			seen[k] = true
			out = append(out, k)
		}
	}
	return out
}

// runSuiteKinds lists the kinds of test the test runs of a command line are named after: the scripts and targets they run
// (test:e2e, test-unit, integration-test), not the paths or names they are given.
func runSuiteKinds(line string) []string {
	var all []string
	for _, h := range shellcmd.FindFuncLenient(line, testRunner) {
		if h.Never != "" || len(h.Words) < 2 {
			continue
		}
		for _, w := range h.Words[1:] {
			if strings.HasPrefix(w, "-") || strings.Contains(w, "/") {
				continue
			}
			if isTestScript(w) || strings.HasSuffix(w, ":test") || reMakeSubSuite.MatchString(w) {
				all = append(all, suiteKindsIn(w)...)
			}
		}
	}
	return uniqueStrings(all)
}

func uniqueStrings(in []string) []string {
	var out []string
	seen := map[string]bool{}
	for _, s := range in {
		if !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	return out
}

// sharedKinds: the kinds that both lists hold.
func sharedKinds(a, b []string) []string {
	var out []string
	for _, x := range a {
		for _, y := range b {
			if x == y {
				out = append(out, x)
			}
		}
	}
	return uniqueStrings(out)
}

// allSuiteWords: every word of the selection is a kind of test (the run was only a named sub-suite).
func allSuiteWords(sel []string) bool {
	if len(sel) == 0 {
		return false
	}
	for _, w := range sel {
		if len(suiteKindsIn(w)) == 0 {
			return false
		}
	}
	return true
}
