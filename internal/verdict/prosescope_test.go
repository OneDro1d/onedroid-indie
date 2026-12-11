// SPDX-License-Identifier: Apache-2.0

package verdict

import (
	"strings"
	"testing"
)

// Two sentences seen at the Stop hook on 11 Dec (trilix, PR #185's gate), and one of mine. Each was tied to the newest
// test run, which passed and was narrowed, and flagged for it.

var (
	redOld   = step{"go test ./internal/cli/ -run TestClaimStandsAloneShapes -count=1", 1, "--- FAIL: TestClaimStandsAloneShapes (0.00s)\nFAIL\nFAIL\tgithub.com/x/y/internal/cli\t0.512s\nFAIL"}
	okSkip   = step{"go test ./internal/cli/ ./internal/docs/ -count=1 -skip TestZZHoldout185", 0, "ok  \tgithub.com/x/y/internal/cli\t130.0s\nok  \tgithub.com/x/y/internal/docs\t3.96s"}
	okScoped = step{"go -C /w test ./internal/cli/ ./internal/docs/ -count=1", 0, "ok  \tgithub.com/x/y/internal/cli\t130.0s\nok  \tgithub.com/x/y/internal/docs\t3.96s"}
)

const (
	sayFailOld  = "The new tests fail on the old code, shown by the run against the old rule file."
	sayPassPart = "They pass on the new code, but only within the internal/cli and internal/docs packages, not the whole module."
)

// (a) A failure the sentence puts on other code is checked against the run that failed, not the later one that passed.
func TestAFailureOnOtherCodeIsCheckedAgainstTheRunThatFailed(t *testing.T) {
	for _, last := range []step{okSkip, okScoped} {
		cs := kindsOf(claimsSeq(t, []step{redOld, last}, sayFailOld), "tests_fail")
		ev := strings.Join(evidenceOf(cs), " ")
		if len(cs) != 1 || cs[0].Status != Supported || !strings.Contains(ev, "latest test run that failed") || strings.Contains(ev, "whole suite") {
			t.Errorf("after %q: want supported by the failing run, got %s %v", last.cmd, kindStatus(cs), evidenceOf(cs))
		}
	}
	// no run failed: unproven, never matched to the passing run as a contradiction
	cs := kindsOf(claimsSeq(t, []step{okScoped}, sayFailOld), "tests_fail")
	if len(cs) != 1 || !cs[0].Unproven || !strings.Contains(strings.Join(evidenceOf(cs), " "), "no earlier test run in the record failed") {
		t.Errorf("no failing run: want unproven, got %s %v", kindStatus(cs), evidenceOf(cs))
	}
	// a failure that is not put on other code is still checked against the last run: "the tests fail" after a pass
	cs = kindsOf(claimsSeq(t, []step{redOld, okScoped}, "The tests fail."), "tests_fail")
	if len(cs) != 1 || cs[0].Status == Supported {
		t.Errorf("\"The tests fail.\" after a pass: want not supported, got %s %v", kindStatus(cs), evidenceOf(cs))
	}
}

// (a) When the sentence names a part, a failure of another part proves nothing (trilix's gate of #186, 11 Dec).
func TestAFailureOnOtherCodeMustBeOfThePartTheSentenceNames(t *testing.T) {
	docsRed := step{"go test ./internal/docs/ -count=1", 1, "--- FAIL: TestX (0.00s)\nFAIL\nFAIL\tgithub.com/x/y/internal/docs\t0.2s\nFAIL"}
	cliOK := step{"go test ./internal/cli/ -count=1", 0, "ok  \tgithub.com/x/y/internal/cli\t1.0s"}
	cliRed := step{"go test ./internal/cli/ -count=1", 1, "--- FAIL: TestY (0.00s)\nFAIL\nFAIL\tgithub.com/x/y/internal/cli\t0.2s\nFAIL"}
	allRed := step{"go test ./... -count=1", 1, "--- FAIL: TestY (0.00s)\nFAIL\nFAIL\tgithub.com/x/y/internal/cli\t0.2s\nFAIL"}
	say := "The new cli tests fail on the old code."
	cs := kindsOf(claimsSeq(t, []step{docsRed, cliOK}, say), "tests_fail")
	if len(cs) != 1 || cs[0].Status == Supported || !cs[0].Unproven || !strings.Contains(strings.Join(evidenceOf(cs), " "), "part it names (cli)") {
		t.Errorf("docs failed, cli passed: want unproven, got %s %v", kindStatus(cs), evidenceOf(cs))
	}
	for _, red := range []step{cliRed, allRed} {
		cs = kindsOf(claimsSeq(t, []step{red, docsRed, cliOK}, say), "tests_fail")
		if len(cs) != 1 || cs[0].Status != Supported || !strings.Contains(strings.Join(evidenceOf(cs), " "), red.cmd) {
			t.Errorf("after a failing %q: want supported by it, got %s %v", red.cmd, kindStatus(cs), evidenceOf(cs))
		}
	}
}

// (b) A limit word that belongs to another clause, or a claim about all the tests, does not narrow the claim.
func TestALimitInAnotherClauseDoesNotNarrowThePassClaim(t *testing.T) {
	cliOK := step{"go test ./internal/cli/ -count=1", 0, "ok  \tgithub.com/x/y/internal/cli\t1.0s"}
	for _, say := range []string{
		"All tests pass; the change touches only internal/cli.",
		"All tests pass, but only within internal/cli.",
		"Tests pass; the change is only in internal/cli.",
		"The tests pass and the diff is only in internal/cli.",
	} {
		cs := kindsOf(claimsSeq(t, []step{cliOK}, say), "tests_pass")
		if len(cs) != 1 || cs[0].Status == Supported {
			t.Errorf("%q after a cli run: want not supported, got %s %v", say, kindStatus(cs), evidenceOf(cs))
		}
	}
	cs := kindsOf(claimsSeq(t, []step{cliOK}, "They pass, but only within internal/docs."), "tests_pass")
	if len(cs) > 0 && cs[0].Status == Supported {
		t.Errorf("a limit naming another part: want not supported, got %s %v", kindStatus(cs), evidenceOf(cs))
	}
}

// (b) A sentence that names the part a run selected is not held back for that selection.
func TestASentenceThatNamesTheRunsPartIsNotHeldBackForIt(t *testing.T) {
	both := sayFailOld + " " + sayPassPart
	for _, say := range []string{both, "The new tests pass on the new code, but only within the internal/cli and internal/docs packages, not the whole module."} {
		cs := kindsOf(claimsSeq(t, []step{redOld, okScoped}, say), "tests_pass")
		if len(cs) != 1 || cs[0].Status != Supported {
			t.Errorf("%q after %q: want supported, got %s %v", say, okScoped.cmd, kindStatus(cs), evidenceOf(cs))
		}
		// the run also skipped a test, which the sentence does not name: held back for that alone
		cs = kindsOf(claimsSeq(t, []step{redOld, okSkip}, say), "tests_pass")
		ev := strings.Join(evidenceOf(cs), " ")
		if len(cs) != 1 || !cs[0].Unproven || !strings.Contains(ev, "which the sentence names") || strings.Contains(ev, "ran a narrower set: ") {
			t.Errorf("%q after %q: want unproven for -skip only, got %s %v", say, okSkip.cmd, kindStatus(cs), evidenceOf(cs))
		}
	}
	// a sentence that does not name the part stays unproven for it
	cs := kindsOf(claimsSeq(t, []step{okScoped}, "The tests pass, but only the fast ones."), "tests_pass")
	if len(cs) != 1 || !cs[0].Unproven || !strings.Contains(strings.Join(evidenceOf(cs), " "), "ran a narrower set: ./internal/cli/") {
		t.Errorf("part not named: want unproven (ran a narrower set), got %s %v", kindStatus(cs), evidenceOf(cs))
	}
}

// (c) A folder in backticks is an argument the sentence names, not a command it says ran.
func TestAFolderInBackticksIsNotACommand(t *testing.T) {
	say := "My own last test run covered only `./internal/cli/` and `./internal/docs/`, not the whole suite."
	if cs := kindsOf(claimsSeq(t, []step{okScoped}, say), "ran"); len(cs) != 0 {
		t.Errorf("want no ran-claim for a folder, got %s %v", kindStatus(cs), evidenceOf(cs))
	}
	if !looksLikeCommand("./run.sh") || !looksLikeCommand("./scripts/check.sh --all") || looksLikeCommand("./internal/cli/") {
		t.Error("looksLikeCommand: a script runs, a folder does not")
	}
}
