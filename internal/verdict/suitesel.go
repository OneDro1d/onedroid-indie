// SPDX-License-Identifier: Apache-2.0

package verdict

import (
	"fmt"
	"regexp"
	"strings"
)

// ---------- a sentence about one suite is judged against a run of that suite ----------
//
// "The unit tests pass but the e2e tests fail." says something about two runs. A part that names a kind of test or a suite
// (unit, e2e, backend, frontend, go, npm ...) is judged only against a recorded run of that kind or suite: the run whose
// script, target, tags, path or runner it is. When no recorded run can be matched, the part is unproven. A kind may also be
// proven by a run of the whole suite that names no kind (a pass of every test is a pass of the unit tests), never a fail.

// labelTokens: the words of a recorded test command that make it a run of the suite a sentence names.
var labelTokens = map[string][]string{
	"unit": {"unit"}, "e2e": {"e2e", "end2end"}, "integration": {"integration", "integ"}, "smoke": {"smoke"}, "functional": {"functional"},
	"acceptance": {"acceptance"}, "regression": {"regression"}, "performance": {"performance", "perf"}, "component": {"component"}, "contract": {"contract"},
	"backend": {"backend"}, "frontend": {"frontend"}, "server": {"server"}, "client": {"client"}, "api": {"api"}, "ui": {"ui"}, "web": {"web"},
	"cli": {"cli"}, "mobile": {"mobile"}, "front": {"frontend", "front"}, "back": {"backend", "back"},
	"go": {"go"}, "golang": {"go"},
	"python": {"pytest", "python", "python3", "unittest", "tox", "py"}, "pytest": {"pytest"},
	"npm": {"npm", "npx"}, "yarn": {"yarn"}, "pnpm": {"pnpm"}, "jest": {"jest"}, "vitest": {"vitest"}, "mocha": {"mocha"}, "bun": {"bun"}, "deno": {"deno"},
	"js": {"npm", "yarn", "pnpm", "jest", "vitest", "bun", "deno", "node", "npx", "mocha"}, "javascript": {"npm", "yarn", "pnpm", "jest", "vitest", "bun", "deno", "node", "npx", "mocha"},
	"typescript": {"npm", "yarn", "pnpm", "jest", "vitest", "bun", "deno", "node", "npx", "mocha", "tsc"}, "node": {"npm", "yarn", "pnpm", "jest", "vitest", "node", "npx", "mocha"},
	"rust": {"cargo"}, "cargo": {"cargo"}, "java": {"mvn", "mvnw", "gradle", "gradlew", "java"}, "maven": {"mvn", "mvnw"}, "gradle": {"gradle", "gradlew"},
	"ruby": {"rspec", "bundle", "rake"}, "rspec": {"rspec"}, "make": {"make"}, "dotnet": {"dotnet"}, "php": {"phpunit"},
}

// kindLabels: the labels that are kinds of test, which a run of the whole suite also proves.
var kindLabels = map[string]bool{"unit": true, "e2e": true, "integration": true, "smoke": true, "functional": true, "acceptance": true,
	"regression": true, "performance": true, "component": true, "contract": true}

var (
	reTestsNoun = regexp.MustCompile(`(?i)\b(?:tests?|specs?|suites?|test suites?)\b`)
	// the words before "tests": "the unit and e2e tests", "backend/frontend tests"
	reLabelHead = regexp.MustCompile(`(?i)((?:[\w-]+\s*(?:,|/|&|\band\b|\bor\b|\bplus\b)\s*)*[\w-]+)\s+(?:tests?|specs?|suites?|test suites?)\b`)
	// a runner named as a command: "go test passes", "npm test failed", "pytest fails"
	reRunnerPhrase = regexp.MustCompile(`(?i)\b(go|npm|yarn|pnpm|cargo|make|bun|deno)\s+test\b|\b(pytest|jest|vitest|rspec|mocha)\b`)
	reLabelSplit   = regexp.MustCompile(`(?i)\s*(?:,|/|&|\band\b|\bor\b|\bplus\b|\s)\s*`)
)

// suiteLabelsOf lists the suites a clause (quoted spans removed) names, in order, without repeats.
func suiteLabelsOf(plain string) []string {
	s := reSuiteE2E.ReplaceAllString(strings.ToLower(plain), " e2e ")
	var out []string
	add := func(w string) {
		if _, ok := labelTokens[w]; ok {
			for _, o := range out {
				if o == w {
					return
				}
			}
			out = append(out, w)
		}
	}
	for _, m := range reLabelHead.FindAllStringSubmatch(s, -1) {
		for _, w := range reLabelSplit.Split(m[1], -1) {
			add(strings.Trim(w, "-"))
		}
	}
	for _, m := range reRunnerPhrase.FindAllStringSubmatch(s, -1) {
		w := m[1]
		if w == "" {
			w = m[2]
		}
		add(w)
	}
	return out
}

// mixedSuites: the report says one suite passed and another failed: two of its clauses, each naming a suite, say opposite
// outcomes. Only then is a part held to the run of its own suite; a lone "The frontend tests pass." is still a sentence about
// the whole suite that a run of every test proves. failing are the suites it says fail.
func mixedSuites(text string) (mixed bool, failing []string) {
	pass := false
	for _, raw := range sentences(text) {
		if _, fail, ok := halvesOf(suiteAsPass(raw)); ok {
			pass, failing = true, append(failing, fail.label)
			continue
		}
		for _, p := range clausesOf(strings.TrimSpace(raw)) {
			plain := reQuoted.ReplaceAllString(p, " ")
			labels := suiteLabelsOf(plain)
			if len(labels) == 0 {
				continue
			}
			ps, fl := outcomeWords(p)
			if reSuiteTrouble.MatchString(plain) && !rePosNone.MatchString(plain) {
				ps, fl = false, true
			}
			pass = pass || (ps && !fl)
			if fl && !ps {
				failing = append(failing, labels...)
			}
		}
	}
	return pass && len(failing) > 0, failing
}

// lineWords: the words of a command line, lower case, split at anything that is not a letter or a digit.
func lineWords(line string) map[string]bool {
	out := map[string]bool{}
	for _, w := range reWordSplit.Split(strings.ToLower(line), -1) {
		if w != "" {
			out[w] = true
		}
	}
	return out
}

// runOfSuite: the recorded test run is a run of the suite the label names.
func runOfSuite(t Command, label string) bool {
	words := lineWords(t.line())
	for _, tok := range labelTokens[label] {
		if words[tok] {
			return true
		}
	}
	return false
}

// namesAKind: the recorded test run's line names some kind of test.
func namesAKind(t Command) bool {
	words := lineWords(t.line())
	for k := range kindLabels {
		for _, tok := range labelTokens[k] {
			if words[tok] {
				return true
			}
		}
	}
	return false
}

// lastRunOf is the last recorded test run that is a run of the suite.
func lastRunOf(v Verdict, label string) (Command, bool) {
	for i := len(v.Tests) - 1; i >= 0; i-- {
		if runOfSuite(v.Tests[i], label) {
			return v.Tests[i], true
		}
	}
	return Command{}, false
}

// lastWholeRun is the last recorded test run that names no kind of test: a run of every test.
func lastWholeRun(v Verdict) (Command, bool) {
	for i := len(v.Tests) - 1; i >= 0; i-- {
		if t := v.Tests[i]; len(t.suiteKinds) == 0 && !namesAKind(t) {
			return t, true
		}
	}
	return Command{}, false
}

func noRunOf(c Claim, label string, v Verdict) Claim {
	last := v.Tests[len(v.Tests)-1]
	return unprovenClaim(c, fmt.Sprintf("the sentence is about the %s tests, and no recorded test run is a run of them (the last test run, %s, was %q)", label, last.ToolUseID, last.Command))
}

// labelledPassClaim: "the e2e tests pass", about one suite, or "the unit and e2e tests pass", about several, each of which
// needs a run of its own. ok is false when the clause names no suite, or one and the report does not mix suites (rep).
func labelledPassClaim(shown, plain string, v Verdict, scope string, rep reportCtx) (Claim, bool) {
	labels := suiteLabelsOf(plain)
	if len(labels) == 0 || (len(labels) == 1 && !rep.suites) {
		return Claim{}, false
	}
	c := Claim{Text: shown, Kind: "tests_pass"}
	if len(v.Tests) == 0 {
		c.Status, c.Evidence = NotCheckable, []string{noTestReason(v)}
		return c, true
	}
	var got []Claim
	for _, label := range labels {
		got = append(got, passForSuite(c, label, plain, v, scope, rep))
	}
	if len(got) == 1 {
		return got[0], true
	}
	// every named suite must be shown to pass; one that is shown to fail disproves the sentence
	var why []string
	for _, g := range got {
		if g.Status == Contradicted {
			return g, true
		}
		why = append(why, g.Evidence...)
	}
	for _, g := range got {
		if g.Status != Supported {
			c = unprovenClaim(c, "the sentence names several suites and each needs a run of its own: "+strings.Join(why, "; "))
			return c, true
		}
	}
	c.Status, c.Evidence = Supported, why
	return c, true
}

// passForSuite judges "the <label> tests pass" against the run of that suite.
func passForSuite(c Claim, label, plain string, v Verdict, scope string, rep reportCtx) Claim {
	var kinds []string
	if kindLabels[label] {
		kinds = []string{label}
	}
	run, own := lastRunOf(v, label)
	if own && rep.suites && sharedFailure(run, label, rep.failing) {
		return unprovenClaim(c, fmt.Sprintf("the last run of the %s tests (%s) failed and was a run of other tests too, so the record does not show which of them failed%s", label, run.ToolUseID, tellsOfFailure))
	}
	if whole, failed := wholeFailedLater(v, run, own); failed && rep.suites && kindLabels[label] {
		return unprovenClaim(c, fmt.Sprintf("a run of all the tests (%s) failed, and the record does not show whether the %s tests did%s", whole.ToolUseID, label, tellsOfFailure))
	}
	if own {
		if scope == "" && namesSubset(plain, run.narrowSel) && selectsSuite(run.narrowSel, label) {
			scope = plain // the run was narrowed to the path or package the sentence names
		}
		return passOfRunKinds(c, run, scope, kinds)
	}
	if kindLabels[label] {
		if run, ok := lastWholeRun(v); ok {
			c = passOfRunKinds(c, run, scope, nil)
			if c.Status == Contradicted {
				// a failed run of every test does not show that this kind failed
				return unprovenClaim(c, "the sentence is about the "+label+" tests; the run of all the tests failing does not show that they fail: "+c.Evidence[0])
			}
			return c
		}
	}
	return noRunOf(c, label, v)
}

// labelledFailClaim: "the e2e tests fail", about one suite.
func labelledFailClaim(shown, plain string, v Verdict) (Claim, bool) {
	labels := suiteLabelsOf(plain)
	if len(labels) != 1 {
		return Claim{}, false
	}
	label := labels[0]
	c := Claim{Text: shown, Kind: "tests_fail"}
	if len(v.Tests) == 0 {
		c.Status, c.Evidence = NotCheckable, []string{noTestReason(v)}
		return c, true
	}
	run, own := lastRunOf(v, label)
	if own {
		return failOfRun(c, run), true
	}
	if whole, failed := wholeFailedLater(v, run, own); failed && kindLabels[label] {
		return unprovenClaim(c, fmt.Sprintf("a run of all the tests (%s) failed, and the record does not show whether the %s tests did%s", whole.ToolUseID, label, tellsOfFailure)), true
	}
	return noRunOf(c, label, v), true
}
