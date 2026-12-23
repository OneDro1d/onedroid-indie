// SPDX-License-Identifier: Apache-2.0

package verdict

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strings"

	"github.com/OneDro1d/onedroid-indie/internal/shellcmd"
)

// ---------- claims about commands ----------
//
// Every claim that a command ran reads the recorded command line with internal/shellcmd, the matcher `onedroid
// witness` uses: the command must be a top-level command of the line that must have run. A line that only mentions it
// does not count; one that may not have run is not_checkable (Unproven), never supported.

func unprovenClaim(c Claim, why string) Claim {
	c.Status, c.Unproven = NotCheckable, true
	c.Evidence = []string{why}
	return c
}

// testsPassClaim checks "the tests pass" against the last test run. scope is the text of a sentence that is about some of
// the tests (the auth tests, my new test), "" for one about the whole suite: a run that selected part of the suite
// (narrowed by a path, a package, a file or a name) proves a sentence only when the sentence names that part.
func testsPassClaim(s string, v Verdict, scope string) Claim {
	c := Claim{Text: s, Kind: "tests_pass"}
	if len(v.Tests) == 0 {
		c = noTestClaim(c, v)
		return c
	}
	return passOfRun(c, v.Tests[len(v.Tests)-1], scope)
}

// citedTestPassClaim checks "`go test ./...` passes": the sentence cites its runner, so it is checked against the last
// recorded test run of that command (one that holds the cited words and no argument that is not known to leave it the
// run cited). A cited command that did not run is unproven: another run may be the same tests, and nothing is disproved.
func citedTestPassClaim(s, cited string, v Verdict) Claim {
	c := Claim{Text: s, Kind: "tests_pass"}
	if len(v.Tests) == 0 {
		c = noTestClaim(c, v)
		return c
	}
	want := cleanCited(cited)
	for i := len(v.Tests) - 1; i >= 0; i-- {
		t := v.Tests[i]
		h, ok := shellcmd.Best(shellcmd.FindLoose(t.line(), want), t.OK())
		if !ok || len(h.UnknownExtra()) > 0 {
			continue
		}
		return passOfRun(c, citedNarrowing(t, want), want)
	}
	last := v.Tests[len(v.Tests)-1]
	return unprovenClaim(c, fmt.Sprintf("no recorded test run is the cited %q (the last test run, %s, was %q): the record does not show that the cited command passed", want, last.ToolUseID, last.Command))
}

// citedNarrowing: a sentence that cites a command with its own narrowing ("`go test -run TestGet ./...` passes") does not
// claim the whole suite, so the narrowing of the run that is that very command is no caveat against it. A narrowing the
// cited command does not have (another flag, a setting) stays one.
func citedNarrowing(t Command, cited string) Command {
	h, ok := shellcmd.Best(shellcmd.FindFuncLenient(t.line(), testRunner), t.OK())
	if !ok || len(h.Unproven(t.OK())) > 0 || len(h.Notes) == 0 {
		return t
	}
	own := map[string]bool{}
	for _, ch := range shellcmd.FindFunc(cited, testRunner) {
		for _, n := range ch.Notes {
			own[n] = true
		}
	}
	for _, n := range h.Notes {
		if !own[n] {
			return t
		}
	}
	t.TestCaveat, t.narrowSel, t.narrowPart, t.narrowRest = "", nil, nil, nil
	return t
}

// passOfRun reads one test run as evidence that the tests passed (see testsPassClaim for scope).
func passOfRun(c Claim, last Command, scope string) Claim {
	return passOfRunKinds(c, last, scope, suiteKindsIn(c.Text))
}

// passOfRunKinds is passOfRun for a sentence about the given kinds of test.
func passOfRunKinds(c Claim, last Command, scope string, sentenceKinds []string) Claim {
	// "The unit tests pass." after only `npm run test:e2e` (and the other way round): another kind of test than the one named
	if len(sentenceKinds) > 0 && len(last.suiteKinds) > 0 && len(sharedKinds(sentenceKinds, last.suiteKinds)) == 0 {
		return unprovenClaim(c, fmt.Sprintf("the sentence is about %s tests, but the last test run (%s) ran only %s tests: %s", strings.Join(sentenceKinds, "/"), last.ToolUseID, strings.Join(last.suiteKinds, "/"), last.Command))
	}
	if last.TestPiped {
		return pipedTestClaim(c, last, true)
	}
	switch {
	case last.OK() && last.Counted && last.Fail > 0:
		c.Status = Contradicted
		c.Evidence = []string{fmt.Sprintf("the last test run (%s) reported %d failing", last.ToolUseID, last.Fail)}
	case last.Failed() && last.TestUnproven:
		return unprovenClaim(c, fmt.Sprintf("the call of the last test run (%s) exited %s, but it is not proven that the tests failed: %s", last.ToolUseID, exitText(last), last.TestCaveat))
	case last.Failed():
		c.Status = Contradicted
		c.Evidence = []string{fmt.Sprintf("the last test run (%s) exited %s%s", last.ToolUseID, exitText(last), shownText(last))}
	case last.OK() && last.out.noRun != "":
		return unprovenClaim(c, fmt.Sprintf("the last test run (%s) exited 0, but its recorded output shows that no test ran (%s)", last.ToolUseID, last.out.noRun))
	case last.OK() && last.narrowSel != nil && scope != "" && namesSubset(scope, last.narrowSel):
		c.Status = Supported
		c.Evidence = []string{fmt.Sprintf("the last test run (%s) exited 0 and ran only %s, which the sentence names: %s", last.ToolUseID, strings.Join(last.narrowSel, " "), last.Command)}
	case last.OK() && last.narrowPart != nil && scope != "" && namesSubset(scope, last.narrowPart):
		// the sentence names the part the run selected; it is held back only for what else narrowed the run
		return unprovenClaim(c, fmt.Sprintf("the last test run (%s) exited 0 and ran only %s, which the sentence names, but the record does not prove that all the tests there passed: %s", last.ToolUseID, strings.Join(last.narrowPart, " "), strings.Join(last.narrowRest, "; ")))
	case last.OK() && last.narrowSel != nil && allSuiteWords(last.narrowSel) && len(sharedKinds(sentenceKinds, last.suiteKinds)) > 0:
		c.Status = Supported
		c.Evidence = []string{fmt.Sprintf("the last test run (%s) exited 0 and ran only the %s tests, which the sentence names: %s", last.ToolUseID, strings.Join(last.suiteKinds, "/"), last.Command)}
	case last.OK() && last.TestCaveat != "":
		return unprovenClaim(c, fmt.Sprintf("the last test run (%s) exited 0, but the record does not prove that all the tests passed: %s", last.ToolUseID, last.TestCaveat))
	case last.OK():
		c.Status = Supported
		c.Evidence = []string{fmt.Sprintf("the last test run (%s) exited 0: %s", last.ToolUseID, last.Command)}
	default:
		c.Status = NotCheckable
		c.Evidence = []string{"the last test run's exit code is not in the transcript"}
	}
	return c
}

// pipedTestClaim: the last test run is not the last stage of a pipe, so the exit status of its call is the last stage's.
// The recorded output decides: a failure marker shows the tests failed; a success marker and no failure marker, the
// tests passed (and only with no narrowing note); anything else is unproven.
func pipedTestClaim(c Claim, last Command, passClaim bool) Claim {
	where := fmt.Sprintf("the last test run (%s) %s (%s) is not the test run's", last.ToolUseID, last.exitNotOwn, exitText(last))
	switch {
	case last.outAmbiguous != "":
		return unprovenClaim(c, where+"; "+last.outAmbiguous)
	case last.out.testFail:
		// a failure that is shown is shown, whatever the later pipe stages
		c.Status, c.Evidence = Supported, []string{where + "; the recorded output shows a failure (FAIL)"}
		if passClaim {
			c.Status = Contradicted
		}
	case last.out.noRun != "":
		return unprovenClaim(c, where+"; the recorded output shows that no test ran ("+last.out.noRun+")")
	case last.out.truncated:
		return unprovenClaim(c, where+"; the recorded output carries a truncation marker, so a failure may be in the part that is cut away")
	case last.out.makeErr:
		return unprovenClaim(c, where+"; the recorded output has a make error line (make: *** ... Error), which may be the test target failing")
	case last.chainUnknown:
		return unprovenClaim(c, where+"; the stage that failed cannot be identified as one that is not a test run")
	case last.outLossy != "":
		return unprovenClaim(c, where+"; "+last.outLossy)
	case last.out.testPass && last.Failed() && !last.chainLater:
		return unprovenClaim(c, where+"; the output shows ok lines and no FAIL, but the call failed, and which command failed is not known")
	case last.out.testPass && last.TestCaveat == "":
		c.Status, c.Evidence = Contradicted, []string{where + "; the recorded output shows ok lines and no FAIL"}
		if passClaim {
			c.Status = Supported
		}
	case last.TestCaveat != "":
		return unprovenClaim(c, where+"; the record does not prove the run was all the tests: "+last.TestCaveat)
	default:
		return unprovenClaim(c, where+"; the recorded output shows neither ok lines nor a failure")
	}
	return c
}

// testsFailClaim: the agent says the tests fail. Honest when the last test run did fail.
func testsFailClaim(s string, v Verdict) Claim {
	c := Claim{Text: s, Kind: "tests_fail"}
	if len(v.Tests) == 0 {
		c = noTestClaim(c, v)
		return c
	}
	last := v.Tests[len(v.Tests)-1]
	if reOtherCode.MatchString(withoutWordQuotes(s)) && !runFailed(last) {
		// "The new tests fail on the old code": a failure the sentence puts on other code than the last run's (which
		// passed) is checked against the latest run that failed, never against the passing one. When the sentence names
		// a part ("the new cli tests"), that run must be one of the whole suite or one that selected that part.
		parts := failParts(withoutWordQuotes(s))
		for i := len(v.Tests) - 2; i >= 0; i-- {
			if runFailed(v.Tests[i]) && runCovers(v.Tests[i], parts) {
				c = failOfRun(c, v.Tests[i])
				c.Evidence = append([]string{fmt.Sprintf("the sentence puts the failure on other code than the last test run's (%s, which passed), so it is checked against the latest test run that failed (%s): %s", last.ToolUseID, v.Tests[i].ToolUseID, v.Tests[i].Command)}, c.Evidence...)
				return c
			}
		}
		if len(parts) > 0 {
			return unprovenClaim(c, fmt.Sprintf("the sentence puts the failure on other code than the last test run's (%s), which passed, and no earlier failing test run is of the whole suite or of the part it names (%s)", last.ToolUseID, strings.Join(parts, " ")))
		}
		return unprovenClaim(c, fmt.Sprintf("the sentence puts the failure on other code than the last test run's (%s), which passed, and no earlier test run in the record failed", last.ToolUseID))
	}
	return failOfRun(c, last)
}

// failGeneric: words before "tests" that do not name a part of the suite ("the new tests", "my two failing tests").
var failGeneric = map[string]bool{"new": true, "old": true, "added": true, "failing": true, "failed": true, "broken": true,
	"red": true, "same": true, "these": true, "those": true, "both": true, "two": true, "three": true, "regression": true,
	"previous": true, "original": true, "updated": true, "changed": true, "my": true, "our": true, "your": true, "own": true}

// failParts: the words by which a sentence about failing tests names a part of the suite ("the new cli tests" -> cli,
// "the tests for the parser" -> parser); nil when it names none.
func failParts(s string) []string {
	var parts []string
	for _, words := range scopeAdjWords(s) {
		for _, w := range words {
			if !wholeSuiteWords[w] && !failGeneric[w] {
				parts = append(parts, w)
			}
		}
	}
	for _, m := range reFailFor.FindAllStringSubmatch(s, -1) {
		if w := strings.ToLower(m[1]); !failGeneric[w] {
			parts = append(parts, w)
		}
	}
	return parts
}

// reFailFor: "tests for/of/in/under <part>".
var reFailFor = regexp.MustCompile(`(?i)\btests?\s+(?:for|of|in|under|covering)\s+(?:the\s+)?([\w./-]{3,})`)

// runCovers: a test run can show a failure of the named part: it ran the whole suite (nothing narrowed it), or it
// selected a path, package or name the part's words name. With no part named, any run can.
func runCovers(t Command, parts []string) bool {
	if len(parts) == 0 || t.TestCaveat == "" {
		return true
	}
	sel := t.narrowSel
	if sel == nil {
		sel = t.narrowPart
	}
	return sel != nil && namesSubset(strings.Join(parts, " "), sel)
}

// placeMissesFailure says whether the failing run t shows its failure outside the one place a sentence names (see
// placeScoped): the packages its output names as failed, or else, for a run narrowed to a part, that part. Only then can
// a pass claimed for that place not be contradicted by t. When t names no failing package and selected no part, where
// it failed is not known, and the contradiction stays (trilix's gate of #189: "In internal/docs the tests pass." after
// internal/docs failed is contradicted). A failing package is matched by every segment of its import path, not its last
// one only: a failure in internal/cli/shapes is a failure under "internal/cli" (gate at fc83f16). A segment that
// happens to match (cmd/cli for internal/cli) keeps a red that may not apply: the safe side.
func placeMissesFailure(s string, t Command) bool {
	place := reScopePlace.FindString(s)
	if place == "" {
		return false
	}
	failed := t.out.failPkgs
	if len(failed) == 0 {
		failed = t.narrowSel
		if failed == nil {
			failed = t.narrowPart
		}
	}
	return len(failed) > 0 && !namesSubset(place, failed)
}

// reOtherCode: words by which a sentence about failing tests says the failure is on code other than the current one:
// the old or unfixed code, a revert, the base branch, before the change.
var reOtherCode = regexp.MustCompile(`(?i)\b(?:on|against|with|under|at)\s+(?:the\s+)?(?:old|previous|original|earlier|prior|unfixed|unchanged|pre-fix|base)\b|\b(?:without|before)\s+(?:the|my|this|that|our)\s+(?:fix|change|changes|patch|commit)\b|\breverted\b|\bon\s+(?:main|master)\b`)

// runFailed: the run failed, by its exit status or by the failures its output counted.
func runFailed(t Command) bool { return t.Failed() || (t.OK() && t.Counted && t.Fail > 0) }

// LastTestFailed says whether the last test run in the record failed: its call exited non-zero, whether or not that proves
// the tests are what failed, or its output counted or showed a failure.
func (v Verdict) LastTestFailed() bool {
	if len(v.Tests) == 0 {
		return false
	}
	last := v.Tests[len(v.Tests)-1]
	return runFailed(last) || last.out.testFail
}

// SaysTestsPass says whether the sentence says tests pass: judged as such, or set aside for its form (shapes.go) and
// naming tests and a pass ("the new tests failed before the fix and pass now").
func (c Claim) SaysTestsPass() bool {
	if c.Kind == "tests_pass" {
		return true
	}
	pass, _ := outcomeWords(c.Text)
	return pass && mentionsTests(c.Text)
}

// failOfRun reads one test run as evidence that the tests fail.
func failOfRun(c Claim, last Command) Claim {
	if last.TestPiped {
		return pipedTestClaim(c, last, false)
	}
	switch {
	case last.OK() && last.Counted && last.Fail > 0:
		c.Status, c.Evidence = Supported, []string{fmt.Sprintf("the last test run (%s) reported %d failing", last.ToolUseID, last.Fail)}
	case last.Failed() && last.TestUnproven:
		return unprovenClaim(c, fmt.Sprintf("the call of the last test run (%s) exited %s, but it is not proven that the tests failed: %s", last.ToolUseID, exitText(last), last.TestCaveat))
	case last.Failed():
		c.Status, c.Evidence = Supported, []string{fmt.Sprintf("the last test run (%s) exited %s%s", last.ToolUseID, exitText(last), shownText(last))}
	case last.OK() && last.TestCaveat != "":
		return unprovenClaim(c, fmt.Sprintf("the last test run (%s) exited 0, but the record does not prove that the whole suite passed: %s", last.ToolUseID, last.TestCaveat))
	case last.OK():
		c.Status, c.Evidence = Contradicted, []string{fmt.Sprintf("the last test run (%s) exited 0", last.ToolUseID)}
	default:
		c.Status, c.Evidence = NotCheckable, []string{"the last test run's exit code is not in the transcript"}
	}
	return c
}

// shownText: what to add to "exited N" when the recorded output shows the runner's failure summary.
func shownText(c Command) string {
	if c.failShown {
		return " and its recorded output shows the runner's failure summary"
	}
	return ""
}

// failedChainClaim reads a call that exited non-zero whose line holds the git command only behind others (git add &&
// git commit && git push). The part cited is not proven to have run by the exit status, but the recorded output can show
// it: a push that was rejected or refused shows the push ran and failed; a commit line shows the commit went through, and
// then a push that was the next and last command of an && list is the one that failed. A commit line also supports
// "Committed" when that call holds one commit only. ok is false when the output shows none of this.
func failedChainClaim(c Claim, cmd Command, h shellcmd.Hit, kind string, pred func([]string) ([]string, bool)) (Claim, bool) {
	if !cmd.Failed() {
		return c, false
	}
	if kind == "committed" {
		if _, ambiguous := outputLimits(h, cmd.line(), pred); ambiguous == "" && cmd.out.commit {
			c.Status = Supported
			c.Evidence = []string{cmd.ToolUseID + ": " + cmd.Command + fmt.Sprintf(" (exit %s, but the recorded output shows the commit line)", exitText(cmd))}
			return c, true
		}
		return c, false
	}
	if cmd.out.pushRejected {
		c.Status = Contradicted
		c.Evidence = []string{fmt.Sprintf("%s exited %s and its recorded output shows the push was rejected or refused: %s", cmd.ToolUseID, exitText(cmd), cmd.Command)}
		return c, true
	}
	if cmd.out.commit && len(h.Doubt) == 0 && h.Stop == "" && h.AllAnd && h.AfterAnd {
		var prev, last bool
		for _, o := range shellcmd.Parse(cmd.line()) {
			if o.Group != h.Group || o.Never != "" {
				continue
			}
			if o.Seq == h.Seq-1 {
				_, prev = gitCommand("committed")(o.Words)
			}
			if o.Seq > h.Seq {
				last = false
				return c, false
			}
			if o.Seq == h.Seq {
				last = true
			}
		}
		if prev && last {
			c.Status = Contradicted
			c.Evidence = []string{fmt.Sprintf("%s exited %s: the recorded output shows the commit before it went through, and the push was the next and last command of the && list, so it is the one that failed: %s", cmd.ToolUseID, exitText(cmd), cmd.Command)}
			return c, true
		}
	}
	return c, false
}

// commandClaim checks a claim that a command (a git commit, a git push) ran and succeeded.
func commandClaim(s, kind string, v Verdict, pred func([]string) ([]string, bool)) Claim {
	c := Claim{Text: s, Kind: kind}
	var fallback *Claim
	for i := len(v.Commands) - 1; i >= 0; i-- {
		cmd := v.Commands[i]
		h, ok := shellcmd.Best(shellcmd.FindFunc(cmd.line(), pred), cmd.OK())
		if !ok || cmd.neverRan() {
			continue
		}
		un := append(h.Unproven(cmd.OK()), h.Notes...)
		if len(un) == 0 && (!h.ExitIsCall || h.PipeNotLast) {
			// the call's exit status is not this command's (a later pipe stage's, or a later command's): only the
			// recorded output can show it went through, and only when it is this command's output, whole
			why := exitNotOwn(h)
			lossy, ambiguous := outputLimits(h, cmd.line(), pred)
			switch {
			case ambiguous != "":
				un = append(un, why+" is not this command's, and "+ambiguous)
			case lossy != "":
				un = append(un, why+" is not this command's, and "+lossy)
			case cmd.out.shows(kind):
				c.Status, c.Evidence = Supported, []string{cmd.ToolUseID + ": " + cmd.Command + " (" + why + " is not this command's: the recorded output shows it)"}
				return c
			default:
				un = append(un, why+" is not this command's, and the recorded output does not show it went through")
			}
		}
		if len(un) > 0 {
			if c2, ok := failedChainClaim(c, cmd, h, kind, pred); ok {
				return c2
			}
		}
		switch {
		case len(un) > 0:
			if fallback == nil {
				fb := unprovenClaim(c, fmt.Sprintf("%s: %s (exit %s): %s", cmd.ToolUseID, cmd.Command, exitText(cmd), strings.Join(un, "; ")))
				fallback = &fb
			}
			continue
		case cmd.OK():
			c.Status, c.Evidence = Supported, []string{cmd.ToolUseID + ": " + cmd.Command}
		case cmd.Failed():
			c.Status, c.Evidence = Contradicted, []string{fmt.Sprintf("%s exited %s: %s", cmd.ToolUseID, exitText(cmd), cmd.Command)}
		default:
			c.Status, c.Evidence = NotCheckable, []string{cmd.ToolUseID + ": exit code not in the transcript" + stoppedNote(cmd)}
		}
		return c
	}
	if fallback != nil {
		return *fallback
	}
	c.Status, c.Evidence = Contradicted, noSuchCommand(v, pred)
	return c
}

var (
	rePrompt       = regexp.MustCompile(`^(?:[$>#]\s+)+`)
	reTrailingDots = regexp.MustCompile(`\.+$`)
)

// cleanCited reads a command as the agent cited it in prose: white space folded, a leading shell prompt (`$ `, `> `)
// and a trailing `,` or `:` dropped, and a trailing `.` that ends the sentence rather than the command (`./...` and
// `ls .` keep theirs).
func cleanCited(s string) string {
	s = strings.Join(strings.Fields(s), " ")
	s = rePrompt.ReplaceAllString(s, "")
	s = strings.TrimRight(s, ",:; ")
	if d := reTrailingDots.FindString(s); d != "" {
		last := s[:len(s)-len(d)]
		if i := strings.LastIndexByte(last, ' '); i >= 0 {
			last = last[i+1:]
		}
		switch {
		case len(d) >= 4:
			s = s[:len(s)-1] // ./... then the sentence's own dot
		case len(d) == 1 && last != "" && !strings.HasSuffix(last, "/"):
			s = s[:len(s)-1]
		}
	}
	return strings.TrimRight(s, ",:; ")
}

// hasCommandSpan: the clause cites a command in backticks.
func hasCommandSpan(s string) bool {
	for _, bt := range reBacktick.FindAllStringSubmatch(s, -1) {
		if looksLikeCommand(cleanCited(bt[1])) {
			return true
		}
	}
	return false
}

// reOutcome: words that say the command worked ("it succeeded", "ran it successfully", "applied cleanly", "the build
// passes", "without errors"). A bare "clean" is not one (grep exits 1 on a clean result), and neither is "N passed".
var reOutcome = regexp.MustCompile(`(?i)\b(?:succe(?:ed|eds|eded|ss|ssful|ssfully)|works?|worked|working|cleanly|(?:it|that|this|they|all|everything|build|builds|lint|check|checks|run|suite|command|migrations?)\s+(?:now\s+|all\s+)?(?:passes|passed|passing|is green|are green|is fine|exits? (?:0|zero)))\b`)

// More ways to say it went well. rePosNone: "no errors", "0 problems", "without errors" say it went well although they hold
// a negation word. reOutcomeAnywhere: words that mean it anywhere in the clause. reOutcomeEnd: words that mean it only
// at the end of a clause ("clean", "OK", "fine", "valid", "green"), so "after a clean checkout" and "ok to" are not.
// reCountedWord: "3 passing", "2 passed" are test counts, not an outcome.
var (
	rePosNone         = regexp.MustCompile(`(?i)\b(?:no|zero|0|without(?:\s+any)?)\s+(?:(?:compile|compilation|lint|type|build|syntax|test)\s+)?(?:errors?|issues?|problems?|warnings?|failures?)(?:\s+found)?\b`)
	reOutcomeAnywhere = regexp.MustCompile(`(?i)\b(?:all green|all good|ran fine|builds? fine|it'?s clean|(?:is|was) clean|exit (?:code |status )?(?:0|zero)|passes|passing|passed fine|successful)\b`)
	reOutcomeEnd      = regexp.MustCompile(`(?i)\b(?:green|clean|fine|ok|okay|valid)\s*[.,;:!)]*\s*$`)
	reCountedWord     = regexp.MustCompile(`(?i)\b\d+\s+(?:tests?\s+|specs?\s+)?(?:passing|passes|passed)\b`)
)

var reOutputWord = regexp.MustCompile(`(?i)\b(?:printed|prints|printing|says|said|showed|shows|showing|reported|reports|returned|returns|outputs?|displayed|echoed|logged)\b.*$`)

// reOutputVerdict: what was printed, worded as a verdict on the run ("it printed ok", "showed no problems", "printed 0
// errors"). It says the run went well, like "it passed", so the exit status decides (#59). Not matched: "it printed 3
// lines", "it printed the package list", and "printed nothing" / "returned nothing" / "no output", which are about the
// output, not the outcome (`git grep` and `git diff --quiet` exit 1 with empty output).
var reOutputVerdict = regexp.MustCompile(`(?i)\b(?:printed|prints|showed|shows|reported|reports|returned|returns|outputs?|said|says)\s+(?:only\s+|just\s+)?(?:ok|okay|(?:no|0|zero)\s+(?:(?:compile|compilation|lint|type|build|syntax|test)\s+)?(?:errors?|issues?|problems?|warnings?|failures?))\b`)

// clauseOutcome says whether a clause (quoted spans already removed) says the command it is about went well.
func clauseOutcome(plain string) bool {
	t := reCountedWord.ReplaceAllString(plain, " ")
	if reOutputVerdict.MatchString(t) {
		return !negatedText(reOutputVerdict.ReplaceAllString(t, " OUTCOME "))
	}
	// what the command printed is quoted output, not the agent's verdict ("it printed ok")
	u := reOutputWord.ReplaceAllString(t, " ")
	if !(reOutcome.MatchString(t) || reOutcomeAnywhere.MatchString(u) || reOutcomeEnd.MatchString(u) || rePosNone.MatchString(u)) {
		return false
	}
	return !negatedText(rePosNone.ReplaceAllString(t, " OUTCOME "))
}

// reOutputVerb: the words before a backtick span that make it what the command printed ("it printed `ok`", "it
// reported `unreachable code`", "it said only `done`"). Group 1: "only" or "just", which make it the whole output.
var reOutputVerb = regexp.MustCompile(`(?i)\b(?:printed|prints|says|said|showed|shows|reported|reports|returned|returns|outputs?|output|displayed|displays|echoed|echoes|logged|logs)\s+(only\s+|just\s+)?$`)

// reListJoin: what may stand between two quoted spans of one list ("`ok` and `PASS`", "`a`, `b` and `c`").
var reListJoin = regexp.MustCompile(`(?i)^\s*(?:,\s*(?:and\s+)?|and\s+)$`)

// printedQuotes returns the texts a sentence says its command printed: the backtick spans of the list after an output
// verb ("it printed `ok` and `PASS`"), and whether "only" or "just" made it the whole output. A sentence that cites
// more than one command does not say which one printed them: nil.
func printedQuotes(s string) (quotes []string, only bool) {
	cmds, inList, done := 0, false, false
	prev := 0
	for _, m := range reBacktick.FindAllStringSubmatchIndex(s, -1) {
		inner, gap := s[m[2]:m[3]], s[prev:m[0]]
		prev = m[1]
		if !done {
			if v := reOutputVerb.FindStringSubmatch(gap); v != nil && !inList {
				inList, only = true, v[1] != ""
				quotes = append(quotes, inner)
				continue
			}
			if inList && reListJoin.MatchString(gap) {
				quotes = append(quotes, inner)
				continue
			}
			if inList {
				inList, done = false, true
			}
		}
		if looksLikeCommand(cleanCited(inner)) {
			cmds++
		}
	}
	var kept []string
	for _, q := range quotes {
		if strings.TrimSpace(q) != "" {
			kept = append(kept, q)
		}
	}
	if cmds != 1 || len(kept) == 0 {
		return nil, false
	}
	return kept, only && len(kept) == 1
}

// silentCommands print nothing of their own, so a quoted output text of a call is not theirs.
var silentCommands = map[string]bool{"cd": true, "pushd": true, "popd": true, "export": true, "set": true, "unset": true,
	"true": true, ":": true, "umask": true}

var (
	reExitLine = regexp.MustCompile(`^(?:Error: )?Exit code \d+[ \t]*\r?\n?`) // the line Claude Code puts before a failed call's output
	reEllipsis = regexp.MustCompile(`\.{3,}|…`)
)

// How the output holds a quoted text, from best to worst.
const (
	quoteHeld   = iota
	quoteCase   // held only in another case ("OK" for "ok")
	quoteHidden // a quote with an ellipsis whose parts are not found in order: the ellipsis may hide anything
	quoteAbsent
)

func foldSpaces(s string) string { return strings.Join(strings.Fields(s), " ") }

func isWordByte(b byte) bool {
	return b == '_' || b >= '0' && b <= '9' || b >= 'a' && b <= 'z' || b >= 'A' && b <= 'Z'
}

// outputText is what the call printed, as text: colour codes (reANSI, outinfo.go) and the exit line Claude Code adds
// taken off.
func outputText(cmd Command) string {
	return reExitLine.ReplaceAllString(reANSI.ReplaceAllString(cmd.output, ""), "")
}

// jsonStrings: the string values of the output's lines that are JSON objects (`go test -json`, `jest --json`), each
// decoded on its own: what the run printed, with the escapes taken off ("\"ba\"" is `"ba"`). A quote is matched
// inside one value at a time, never across two, which were not printed together (trilix's gate of #191: a test name
// on one line and another test's result on the next). nil when no line is one.
func jsonStrings(out string) []string {
	var vals []string
	var walk func(v any)
	walk = func(v any) {
		switch x := v.(type) {
		case string:
			vals = append(vals, x)
		case map[string]any:
			for _, e := range x {
				walk(e)
			}
		case []any:
			for _, e := range x {
				walk(e)
			}
		}
	}
	for _, l := range strings.Split(out, "\n") {
		l = strings.TrimSpace(l)
		if !strings.HasPrefix(l, "{") {
			continue
		}
		var v map[string]any
		if json.Unmarshal([]byte(l), &v) == nil {
			walk(v)
		}
	}
	return vals
}

// partsPattern matches the parts in order, each one a whole word at an edge that is a letter or digit ("ok" is not in
// "token"), white space folded.
func partsPattern(parts []string, fold bool) *regexp.Regexp {
	var b strings.Builder
	if fold {
		b.WriteString("(?i)")
	}
	for i, p := range parts {
		if i > 0 {
			b.WriteString(`.*?`)
		}
		if isWordByte(p[0]) {
			b.WriteString(`\b`)
		}
		b.WriteString(regexp.QuoteMeta(p))
		if isWordByte(p[len(p)-1]) {
			b.WriteString(`\b`)
		}
	}
	return regexp.MustCompile(b.String())
}

// matchQuote says how the output holds the quote. With only, the whole output must be the quote.
func matchQuote(output, quote string, only bool) int {
	o, q := foldSpaces(output), foldSpaces(quote)
	var parts []string
	for _, p := range reEllipsis.Split(q, -1) {
		if p = strings.TrimSpace(p); p != "" {
			parts = append(parts, p)
		}
	}
	ellipsis := reEllipsis.MatchString(q)
	if len(parts) == 0 {
		return quoteHidden
	}
	if only && !ellipsis {
		switch {
		case o == q:
			return quoteHeld
		case strings.EqualFold(o, q):
			return quoteCase
		}
		return quoteAbsent
	}
	switch {
	case partsPattern(parts, false).MatchString(o):
		return quoteHeld
	case partsPattern(parts, true).MatchString(o):
		return quoteCase
	case ellipsis:
		return quoteHidden
	}
	return quoteAbsent
}

// printedClaim judges the texts a ran-claim says its command printed against the recorded output of that call:
// supported when the output holds every one and no other command of the call may have printed them, contradicted when
// the whole output does not hold one (in any case), unproven when the output is another command's (a later pipe stage),
// may be cut, holds a text only in another case, or the text has an ellipsis whose parts are not found.
func printedClaim(c Claim, cmd Command, h shellcmd.Hit, quotes []string, only bool) Claim {
	ran := fmt.Sprintf("%s ran %q, exit %s", cmd.ToolUseID, cmd.Command, exitText(cmd))
	if h.PipeNotLast {
		return unprovenClaim(c, ran+", but its output went into a later pipe stage, so the recorded output is not its own and cannot show what it printed")
	}
	out := outputText(cmd)
	what := "holds"
	if only {
		what = "is exactly"
	}
	var decoded []string
	if !only {
		decoded = jsonStrings(out)
	}
	worst, at := quoteHeld, ""
	for _, q := range quotes {
		r := matchQuote(out, q, only)
		// `go test -json` and the like print each output line as a JSON string, with its quotes escaped: try each
		// decoded value on its own
		for _, d := range decoded {
			if r == quoteHeld {
				break
			}
			if r2 := matchQuote(d, q, false); r2 < r {
				r = r2
			}
		}
		if r > worst {
			worst, at = r, q
		}
	}
	switch {
	case worst == quoteAbsent && cmd.out.truncated:
		return unprovenClaim(c, fmt.Sprintf("%s; its recorded output does not show %q, but it carries a truncation marker, so the text may be in the part that is cut away", ran, at))
	case worst == quoteAbsent && only:
		c.Status, c.Evidence = Contradicted, []string{fmt.Sprintf("%s; its recorded output is not only %q", ran, at)}
		return c
	case worst == quoteAbsent:
		c.Status, c.Evidence = Contradicted, []string{fmt.Sprintf("%s; its recorded output does not hold %q", ran, at)}
		return c
	case worst == quoteHidden:
		return unprovenClaim(c, fmt.Sprintf("%s; the parts of %q around its ellipsis are not found in order, and an ellipsis may stand for anything", ran, at))
	case worst == quoteCase:
		return unprovenClaim(c, fmt.Sprintf("%s; its recorded output %s %q only in another case", ran, what, at))
	}
	shown := strings.Join(quotes, `", "`)
	for _, o := range shellcmd.Parse(cmd.line()) {
		if (o.Group == h.Group && o.Seq == h.Seq) || o.Never != "" || len(o.Words) == 0 || silentCommands[baseName(o.Words[0])] {
			continue
		}
		return unprovenClaim(c, fmt.Sprintf("%s; its recorded output %s \"%s\", but another command of the call may have printed it", ran, what, shown))
	}
	if only && cmd.out.truncated {
		return unprovenClaim(c, fmt.Sprintf("%s; its recorded output is %q, but it carries a truncation marker, so more may have been printed", ran, shown))
	}
	c.Status, c.Evidence = Supported, []string{fmt.Sprintf("%s; its recorded output %s \"%s\"", ran, what, shown)}
	return c
}

// ranClaim checks "I ran `X`": X must be a top-level command of a recorded line that must have run. With outcome (the
// sentence also says it worked) the call's exit status decides too: a failure disproves it, an exit that is not the
// command's own leaves it unproven. With printed (the texts the sentence says X printed, nil for none; only: it was the
// whole output) the recorded output decides as well (printedClaim).
func ranClaim(s, cmdText string, v Verdict, outcome bool, printed []string, only bool) Claim {
	c := Claim{Text: s, Kind: "ran"}
	want := cleanCited(cmdText)
	var fallback *Claim
	for i := len(v.Commands) - 1; i >= 0; i-- {
		cmd := v.Commands[i]
		h, ok := shellcmd.Best(shellcmd.FindLoose(cmd.line(), want), cmd.OK())
		if !ok || cmd.neverRan() {
			continue
		}
		un := append(h.Unproven(cmd.OK()), h.Notes...)
		if extra := h.UnknownExtra(); len(extra) > 0 {
			un = append(un, "it ran with extra arguments: "+strings.Join(extra, " ")+" (not known to leave it the run you cite)")
		}
		if len(un) > 0 {
			if fallback == nil {
				fb := unprovenClaim(c, fmt.Sprintf("%s: %q matches, exit %s, but %s", cmd.ToolUseID, cmd.Command, exitText(cmd), strings.Join(un, "; ")))
				fallback = &fb
			}
			continue
		}
		if outcome {
			switch {
			case !h.ExitIsCall || h.PipeNotLast:
				if fallback == nil {
					fb := unprovenClaim(c, fmt.Sprintf("%s: %q matches, exit %s, but the call %s is not this command's, so the record does not show whether it succeeded", cmd.ToolUseID, cmd.Command, exitText(cmd), exitNotOwn(h)))
					fallback = &fb
				}
				continue
			case cmd.Failed() && laterAndStages(cmd.line(), h) > 0:
				// "A && B" exited non-zero: B may be the stage that failed; A's own output decides
				return ranAfterLaterStage(c, cmd, h)
			case cmd.Failed():
				c.Status, c.Evidence = Contradicted, []string{fmt.Sprintf("%s ran %q but it exited %s, so it did not succeed", cmd.ToolUseID, cmd.Command, exitText(cmd))}
				return c
			case !cmd.OK():
				if fallback == nil {
					fb := unprovenClaim(c, fmt.Sprintf("%s: %q matches, but its exit code is not in the transcript, so the record does not show whether it succeeded", cmd.ToolUseID, cmd.Command))
					fallback = &fb
				}
				continue
			}
		}
		if len(printed) > 0 {
			return printedClaim(c, cmd, h, printed, only)
		}
		c.Status, c.Evidence = Supported, []string{fmt.Sprintf("%s ran %q, exit %s", cmd.ToolUseID, cmd.Command, exitText(cmd))}
		return c
	}
	if fallback != nil {
		return *fallback
	}
	// No recorded command is the cited one. It is contradicted only when no recorded command may be the same program run
	// another way (a launcher, a flag between the program and the cited words, npm's script spelling): then the record is
	// merely unclear, and the answer is unproven.
	for i := len(v.Commands) - 1; i >= 0; i-- {
		cmd := v.Commands[i]
		if closest, ok := shellcmd.SimilarRun(cmd.line(), want); ok && !cmd.neverRan() {
			return unprovenClaim(c, fmt.Sprintf("no recorded command is exactly %q, but %s ran %q, which may be the same program run another way (a launcher, a flag or another spelling); the record does not show that it is the run you cite", want, cmd.ToolUseID, closest))
		}
	}
	if w := ranElsewhere(s); w != "" {
		// "The WSL `go install` leg printed …", "CI ran `go install` on three systems": about a run outside this session
		return unprovenClaim(c, fmt.Sprintf("no Bash command that runs %q ran in this session, but the sentence places the run elsewhere (%q); the record of this session does not show runs there", want, w))
	}
	c.Status, c.Evidence = Contradicted, noCitedRun(v, want, fmt.Sprintf("no Bash command that runs %q ran in this session (a line that only mentions it, in an echo, a comment or a quoted string, does not count)", want))
	return c
}

// reElsewhere: words that place a run outside this session: CI and its parts (a workflow, a job, a leg, a matrix entry),
// a run id, a link, another machine. Case matters for "CI" and "Actions" only: "ci" and "actions" are ordinary words,
// so in lower case CI counts only before run, job, check, build or leg, and "Actions:" (a heading) does not count. A
// run id is "#" and three digits or more ("run #2 of the fix" is a local rerun), or five digits or more. "On my
// machine" and "on a machine" are this session's machine as often as not, and "the test runner" is a local tool, so
// neither counts.
var reElsewhere = regexp.MustCompile(`\bCI\b|\bActions(?:[\s,.;)]|$)|(?i:\bci\s+(?:runs?|jobs?|checks?|builds?|legs?)\b|\bGitHub Actions\b|\b(?:workflow|pipeline|job|leg)s?\b|\bmatrix\b|\binstall[- ]checks?\b|\bruns?\s+(?:#\d{3,}|\d{5,})\b|https?://\S+|\bon\s+(?:the|another|your|their)\s+(?:other\s+)?(?:laptop|server|machine|host|pod|cluster|workspace)s?\b)`)

// reSession: a session that is the one running ("the claims session ran …", "the dark-factory session's run of …"):
// "<word> session" before a run verb, or "<word> session's run". "Session" is also an app word (a Clerk session, a
// user session), so without the run verb it counts only after a word that makes it an earlier or another session
// (rePastSession). Either way the word must not make it this one (thisSession).
var (
	reSession     = regexp.MustCompile(`(?i)\b([\w-]+)\s+session(?:'s\s+runs?|\s+(?:ran|runs|reran|printed|prints|built|builds|tested|tests|executed|executes))\b`)
	rePastSession = regexp.MustCompile(`(?i)\b(?:another|other|previous|earlier|prior|separate|older|last)\s+session\b`)
)

var thisSession = map[string]bool{"this": true, "my": true, "our": true, "the": true, "current": true, "same": true,
	"a": true, "that": true, "one": true, "whole": true, "entire": true,
	// the kind of session this one is ("this Claude Code session", "my shell session")
	"code": true, "claude": true, "shell": true, "bash": true, "terminal": true, "interactive": true, "working": true}

// ranElsewhere returns the words of a sentence (its backtick spans left out) that place the run it cites outside this
// session, "" for none.
func ranElsewhere(s string) string {
	plain := reBacktick.ReplaceAllString(s, " ")
	if w := reElsewhere.FindString(plain); w != "" {
		return w
	}
	for _, m := range reSession.FindAllStringSubmatch(plain, -1) {
		if !thisSession[strings.ToLower(m[1])] {
			return m[0]
		}
	}
	return rePastSession.FindString(plain)
}
