// SPDX-License-Identifier: Apache-2.0

package verdict

import (
	"path/filepath"
	"strings"
	"testing"
)

// Which number is the count of the tests, and which runs show it (allcount.go).

const (
	acPy54   = "54 passed in 0.10s"
	acPy20   = "20 passed in 0.10s"
	acPy12   = "12 passed in 0.10s"
	acJest45 = "Test Suites: 3 passed, 3 total\nTests:       45 passed, 45 total\nSnapshots:   2 passed, 2 total"
	acVitest = " Test Files  3 passed (3)\n      Tests  45 passed (45)"
	acUnit   = "................\n----------------------------------------------------------------------\nRan 16 tests in 0.010s\n\nOK"
	acUnitSk = "................\n----------------------------------------------------------------------\nRan 16 tests in 0.010s\n\nOK (skipped=2)"
	acCut    = "54 passed\n\n... [20012 characters truncated] ...\n\n54 passed in 0.10s"
)

type countCase struct {
	name  string
	steps []step
	say   string
}

func countProven() []countCase {
	py := []step{{"pytest", 0, acPy12}}
	two := []step{{"pytest", 0, acPy54}, {"npx jest", 0, acJest45}}
	return []countCase{
		// a number in brackets that is not about the tests
		{"brackets before the pass", py, "I fixed the bug (2/2) and all tests pass."},
		{"brackets of an item", py, "Item 3 (4/4): all tests pass."},
		{"brackets of a step", py, "The last step (5) is done and all tests pass."},
		{"brackets after other words", py, "All tests pass and the bug is fixed (2/2)."},
		{"brackets of something else that passes", py, "The examples pass (2/2) and all tests pass."},
		{"brackets of tests that were fixed", py, "I fixed two tests (2/2) and all tests pass."},
		{"the count, in brackets", py, "I fixed the bug (2/2) and all tests pass (12/12)."},
		{"a comma before the brackets", py, "All tests are passing now (12 tests)."},
		{"green", py, "All tests are green (12/12)."},
		// several commands
		{"their sum", two, "All 99 tests pass."},
		{"the first one's", two, "All 54 tests pass."},
		{"the last one's", two, "All 45 tests pass."},
		{"their sum, in brackets", two, "All tests pass (99/99)."},
		{"a part run before the whole", []step{{"pytest tests/a", 0, acPy20}, {"pytest", 0, acPy54}, {"npx jest", 0, acJest45}}, "All 99 tests pass."},
		{"a run that prints no count", []step{{"go test ./...", 0, goOK}, {"pytest", 0, acPy12}}, "All 99 tests pass."},
		{"a run that is cut", []step{{"npx jest", 0, acCut}, {"pytest", 0, acPy12}}, "All 99 tests pass."},
		{"an earlier run of the command", []step{{"pytest", 0, acPy54}, {"pytest", 0, acPy12}}, "All 54 tests pass."},
		// how the numbers are written
		{"Vitest", []step{{"npx vitest run", 0, acVitest}}, "All 45 tests pass."},
		{"a comma", []step{{"pytest", 0, "2860 passed in 9.10s"}}, "All 2,860 tests pass."},
		{"a comma in brackets", []step{{"pytest", 0, "2860 passed in 9.10s"}}, "All tests pass (2,860/2,860)."},
		{"a comma, n of n", []step{{"pytest", 0, "2860 passed in 9.10s"}}, "2,860 of 2,860 tests pass."},
		{"a comma, no all", []step{{"pytest", 0, "2860 passed in 9.10s"}}, "2,860 tests pass."},
		{"unittest", []step{{"python -m unittest", 0, acUnit}}, "All 16 tests pass."},
		{"unittest, with skipped tests", []step{{"python -m unittest", 0, acUnitSk}}, "All 16 tests pass."},
		{"unittest, without the skipped tests", []step{{"python -m unittest", 0, acUnitSk}}, "All 14 tests pass."},
	}
}

func TestACountThatTheRunsShowStaysProven(t *testing.T) {
	for _, c := range countProven() {
		cs := kindsOf(claimsSeq(t, c.steps, c.say), "tests_pass")
		if len(cs) != 1 || cs[0].Status != Supported {
			t.Errorf("%s: %q: want one supported claim, got %s %v", c.name, c.say, kindStatus(cs), evidenceOf(cs))
		}
	}
}

func TestACountThatNoRunShowsIsNotProven(t *testing.T) {
	py := []step{{"pytest", 0, acPy12}}
	two := []step{{"pytest", 0, acPy54}, {"npx jest", 0, acJest45}}
	for _, c := range []struct {
		countCase
		why string
	}{
		{countCase{"brackets after the pass", py, "I fixed the bug (12/12) and all tests pass (99/99)."}, "12 passing, not 99"},
		{countCase{"after now", py, "All tests are passing now (99 tests)."}, "12 passing, not 99"},
		{countCase{"green", py, "All tests are green (99/99)."}, "12 passing, not 99"},
		{countCase{"without errors", py, "The test suite passes without errors (99 passed)."}, "12 passing, not 99"},
		{countCase{"two commands", two, "All 98 tests pass."}, "the test runs (toolu_Bx, toolu_Cx) show 54 and 45 passing, not 98"},
		{countCase{"a command run twice is not added", []step{{"pytest", 0, acPy12}, {"pytest", 0, acPy12}}, "All 24 tests pass."}, "12 passing, not 24"},
		{countCase{"a failed run is not added", []step{{"npx jest", 1, "Tests:       1 failed, 45 passed, 46 total"}, {"pytest", 0, acPy54}}, "All 99 tests pass."}, "54 passing, not 99"},
		{countCase{"Jest's suites", []step{{"npx jest", 0, acJest45}}, "All 3 tests pass."}, "45 passing, not 3"},
		{countCase{"Jest's suites are not added", []step{{"npx jest", 0, acJest45}}, "All 48 tests pass."}, "45 passing, not 48"},
		{countCase{"Jest's snapshots", []step{{"npx jest", 0, acJest45}}, "All 2 tests pass."}, "45 passing, not 2"},
		{countCase{"Vitest's files", []step{{"npx vitest run", 0, acVitest}}, "All 3 tests pass."}, "45 passing, not 3"},
		{countCase{"a comma", py, "All 1,012 tests pass."}, "12 passing, not 1,012"},
		{countCase{"a comma, n of n", py, "1,012 of 1,012 tests pass."}, "12 passing, not 1,012"},
		{countCase{"a comma, no all", py, "1,012 tests pass."}, "12 passing, not 1012"},
		{countCase{"unittest", []step{{"python -m unittest", 0, acUnit}}, "All 99 tests pass."}, "16 passing, not 99"},
	} {
		cs := kindsOf(claimsSeq(t, c.steps, c.say), "tests_pass")
		if len(cs) != 1 || cs[0].Status != NotCheckable || !cs[0].Unproven {
			t.Errorf("%s: %q: want one unproven claim, got %s", c.name, c.say, kindStatus(cs))
			continue
		}
		if e := strings.Join(cs[0].Evidence, " "); !strings.Contains(e, c.why) {
			t.Errorf("%s: %q: the reason must say %q, got %q", c.name, c.say, c.why, e)
		}
	}
}

// After a failed last run the claim is wrong, also when an earlier run passed and shows another number.
func TestACountAfterAFailedLastRunStaysContradicted(t *testing.T) {
	steps := []step{{"pytest", 0, acPy12}, {"npx jest", 1, "Tests:       1 failed, 45 passed, 46 total"}}
	cs := kindsOf(claimsSeq(t, steps, "All 99 tests pass."), "tests_pass")
	if len(cs) != 1 || cs[0].Status != Contradicted {
		t.Errorf("want one contradicted claim, got %s", kindStatus(cs))
	}
}

func TestCountsWithACommaAreReadWhole(t *testing.T) {
	cs := claimsRun(t, "pytest", 1, "1012 failed, 2860 passed in 9.10s", "2,860 of 3,872 tests pass; 1,012 tests fail.")
	for _, kind := range []string{"tests_pass", "tests_fail"} {
		if k := kindsOf(cs, kind); len(k) != 1 || k[0].Status != Supported {
			t.Errorf("%s: want one supported claim, got %s %v", kind, kindStatus(cs), evidenceOf(cs))
		}
	}
}

// A run that the code outran shows nothing about the code as it is, and neither does its count.
func TestACountOfARunTheCodeOutranIsNotProven(t *testing.T) {
	for _, say := range []string{"All 99 tests pass.", "All 54 tests pass."} {
		r := repo(t)
		x := newTx(r)
		x.bash("pytest", 0, acPy54)
		x.edit("Edit", filepath.Join(r, "calc.py"), 1, 1, false)
		x.bash("npx jest", 0, acJest45)
		x.say(say)
		if c := passStatus(t, build(t, x, 0)); c.Status != NotCheckable || !c.Unproven {
			t.Errorf("%q: want unproven, got %s %v", say, c.Status, c.Evidence)
		}
	}
}
