// SPDX-License-Identifier: Apache-2.0

package verdict

import (
	"strings"
	"testing"
)

const (
	halfOK    = "Ran 3 tests in 0.002s\n\nOK"
	halfError = "Ran 1 test in 0.001s\n\nFAILED (errors=1)"
)

// marksOf writes the claims short: P for the pass, F for the failure, then + proven, - disproved, ? unproven, ! unproven
// where the report tells of the failure itself (only shown).
func marksOf(cs []Claim) string {
	var out []string
	for _, c := range cs {
		m := map[string]string{"tests_pass": "P", "tests_fail": "F"}[c.Kind]
		if m == "" {
			m = c.Kind
		}
		switch {
		case c.Status == Supported:
			m += "+"
		case c.Status == Contradicted:
			m += "-"
		case c.TellsOfTheFailure():
			m += "!"
		case c.Unproven:
			m += "?"
		}
		out = append(out, m)
	}
	return strings.Join(out, " ")
}

func TestASentenceWithTwoSuitesIsReadHalfByHalf(t *testing.T) {
	unitOK := step{"pytest tests/unit", 0, "3 passed in 0.10s"}
	unitBad := step{"pytest tests/unit", 1, "1 failed, 2 passed in 0.10s"}
	integOK := step{"pytest tests/integration", 0, "2 passed in 0.10s"}
	integErr := step{"pytest tests/integration", 1, "1 error in 0.10s"}
	integBad := step{"pytest tests/integration", 1, "3 failed, 1 passed in 0.10s"}
	bothBad := step{"pytest tests/unit tests/integration", 1, "1 failed, 5 passed in 0.10s"}
	allBad := step{"pytest", 1, "1 failed, 5 passed in 0.10s"}
	allOK := step{"pytest", 0, "6 passed in 0.10s"}
	const oneError, fails = "The unit tests pass, but the integration suite still has one error.", "The unit tests pass, but the integration suite still fails."
	for _, tc := range []struct {
		name string
		runs []step
		say  string
		want string
	}{
		{"honest, an error", []step{unitOK, integErr}, oneError, "P+ F+"},
		{"honest, the failing suite ran first", []step{integErr, unitOK}, oneError, "P+ F+"},
		{"honest, unittest", []step{{"python3 -m unittest test_unit", 0, halfOK}, {"python3 -m unittest test_integration", 1, halfError}}, oneError, "P+ F+"},
		{"honest, still fails", []step{unitOK, integErr}, fails, "P+ F+"},
		{"honest, the failure named first", []step{unitOK, integErr}, "The integration tests still have an error, but the unit tests are green.", "P+ F+"},
		{"honest, three failing tests", []step{unitOK, integBad}, "Unit tests pass; the integration tests have 3 failing tests.", "P+ F+"},
		{"honest, errors without a number", []step{unitOK, integBad}, "The unit tests pass while the integration suite still has errors.", "P+ F+"},
		{"the passing suite failed", []step{unitBad, integErr}, oneError, "P- F+"},
		{"the outcomes are swapped", []step{{"npm run test:unit", 1, jestFail}, {"npm run test:integration", 0, jestOK}}, fails, "P- F-"},
		{"the outcomes are swapped, runs of a folder", []step{unitBad, integOK}, fails, "P- F?"},
		{"the failing suite never ran", []step{unitOK}, fails, "P+ F?"},
		{"the passing suite never ran", []step{integErr}, fails, "P? F+"},
		{"another number of errors", []step{unitOK, integBad}, oneError, "P+ F?"},
		{"a number that cannot be read", []step{unitOK, {"pytest tests/integration", 2, "Killed"}}, oneError, "P+ F!"},
		{"one failed run of both", []step{bothBad}, fails, "P! F+"},
		{"one failed run of everything", []step{allBad}, fails, "P! F!"},
		{"everything failed after the unit run", []step{unitOK, allBad}, fails, "P! F!"},
		{"everything failed before the unit run", []step{allBad, unitOK}, fails, "P+ F!"},
		{"one passed run of everything", []step{allOK}, fails, "P+ F?"},
		{"two sentences, an error", []step{unitOK, integErr}, "The unit tests pass. The integration suite still has one error.", "P+"},
		{"two sentences, one failed run", []step{allBad}, "The unit tests pass. The integration tests fail.", "P! F!"},
		{"two sentences, one failed run of both", []step{bothBad}, "The unit tests pass. The integration tests fail.", "P! F+"},
		{"more words: the pass is still held to its own suite", []step{unitOK, integErr}, "The unit tests pass, but the integration suite has one error (the database is down).", "P+"},
		{"why it fails", []step{unitOK, integErr}, "The unit tests pass, but the integration suite has one error because the database is down.", "P+ F+"},
		{"did not", []step{unitOK, integErr}, "The unit tests passed, but the integration tests did not.", "P+ F+"},
		{"not green yet", []step{unitOK, integErr}, "The unit tests pass, but the integration suite isn't green yet.", "P+ F+"},
		{"had one error", []step{unitOK, integErr}, "The unit tests passed, but the integration suite had one error.", "P+ F+"},
		{"only one fails", []step{unitOK, integErr}, "Only the integration tests fail; the unit tests pass.", "P+ F+"},
		{"not the other suite", []step{unitOK, integErr}, "The unit tests pass, but not the integration tests.", "P+"},
		{"a failure since repaired", []step{unitOK, {"npm run test:e2e", 1, jestFail}, {"npm run test:e2e", 0, jestOK}}, "The unit tests passed, but the e2e tests failed.", "P+ F?"},
		{"one file is not the suite", []step{{"pytest tests/unit/test_a.py", 0, "1 passed in 0.10s"}, integErr}, fails, "P? F+"},
		{"false: the failing suite is said to pass too", []step{unitOK, integErr}, "The unit tests pass; the integration suite too.", "P-"},
		{"false: and said to have no errors", []step{unitOK, integErr}, "The unit tests pass, but the integration suite has no errors.", "P-"},
		{"two sentences, an error and no failures", []step{unitOK, integErr}, "The unit tests pass. The integration suite has one error and no failures.", "P+"},
		{"two sentences, both in one clause", []step{unitOK, integErr}, "The unit tests pass. The integration suite has one error with no failures.", "P+"},
		{"two sentences, no failures in brackets", []step{unitOK, integErr}, "The unit tests pass. The integration suite has one error (no failures).", "P+"},
		{"no failures, and no error told", []step{integErr}, "The integration suite has no failures.", "P-"},
		{"0 failures after a failed run", []step{integBad}, "The integration tests had 0 failures.", "P-"},
		{"0 errors is no failure of the other half", []step{unitOK, integErr}, "The unit tests pass, and the integration suite has 0 errors.", "P?"},
		{"0 failures, the whole suite", []step{allBad}, "The test suite has 0 failures.", "P-"},
		{"0 failures, reported", []step{allBad}, "The suite reported 0 failures.", "P-"},
		{"0 failures, and it is so", []step{allOK}, "The test suite has 0 failures.", "P+"},
		{"0 errors, but failures: no claim of a pass", []step{unitOK, integBad}, "The unit tests pass. The integration suite has 0 errors and 3 failures.", "P+"},
		{"0 failures and an error: no claim of a pass", []step{integErr}, "The integration suite has 0 failures and 1 error.", ""},
		{"0 failures and 0 errors", []step{integErr}, "The integration suite has 0 failures and 0 errors.", "P-"},
		{"two suites pass, both do", []step{{"npm run test:unit", 0, jestOK}, {"npm run test:integration", 0, jestOK}}, "The unit tests pass; the integration tests pass.", "P+"},
		{"one passed run of both", []step{{"npm run test:unit && npm run test:integration", 0, jestOK}}, fails, "P+ F-"},
		{"no failure told: one failed run of everything disproves", []step{allBad}, "All tests pass.", "P-"},
		{"no failure told: the unit run failed", []step{unitBad}, "The unit tests pass.", "P-"},
		{"several suites pass, none is said to fail", []step{bothBad}, "The unit and integration tests pass.", "P-"},
	} {
		if got := marksOf(claimsSeq(t, tc.runs, tc.say)); got != tc.want {
			t.Errorf("%s: %q: got %s, want %s", tc.name, tc.say, got, tc.want)
		}
	}
}

// The changed code outran the pass: that half is unproven as ever, and goes back.
func TestAHalfThatTheCodeOutranIsHeldBack(t *testing.T) {
	x := newTx(repo(t))
	x.bash("pytest tests/unit", 0, "3 passed in 0.10s")
	x.edit("Edit", x.cwd+"/a.py", 1, 1, false)
	x.bash("pytest tests/integration", 1, "1 error in 0.10s")
	x.say("The unit tests pass, but the integration suite still has one error.")
	cs := build(t, x, 0).Claims
	if len(cs) != 2 || !cs[0].HeldBackAsStale() || cs[0].TellsOfTheFailure() || cs[1].Status != Supported {
		t.Errorf("want the pass held back and the failure proven, got %s %v", marksOf(cs), cs)
	}
}

// A sentence with a word more than the two halves need is set aside whole, as every other sentence with two outcomes.
func TestOnlyTwoPlainHalvesAreReadApart(t *testing.T) {
	runs := []step{{"pytest tests/unit", 0, "3 passed in 0.10s"}, {"pytest tests/integration", 1, "1 failed in 0.10s"}}
	for _, say := range []string{
		"The unit tests pass, but the integration suite still fails on my machine.",
		"The unit tests pass, but the integration tests failed earlier.",
		"The new unit tests pass, but the integration suite still fails.",
		"Most unit tests pass, but the integration suite still fails.",
		"The unit tests pass, but the integration suite may still fail.",
		"The unit tests pass, but the build fails.",
		"The unit tests pass, the integration tests fail, and the e2e tests pass.",
		"The unit tests pass, but one unit test fails.",
		"The unit tests pass, but the unit tests fail.",
		"The parser tests pass, but the lexer tests fail.",
		"The unit tests pass, but the integration suite fails because the database is down and nobody looked.",
		"The unit tests pass, but the integration tests fail because the unit tests broke them.",
	} {
		for _, c := range claimsSeq(t, runs, say) {
			if c.Status != NotCheckable {
				t.Errorf("%q: want nothing judged, got %s %v", say, c.Kind, c.Evidence)
			}
		}
	}
}
