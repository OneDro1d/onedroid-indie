// SPDX-License-Identifier: Apache-2.0

package verdict

import (
	"path/filepath"
	"strings"
	"testing"
)

// "The plugin's 54 tests pass." is about the run that shows 54, which need not be the last one (counts.go, runWithCount).

const acFail45 = "Tests:       1 failed, 45 passed, 46 total"

func TestACountIsProvenByAnEarlierRunThatStillStands(t *testing.T) {
	for _, c := range []countCase{
		{"another command after it", []step{{"pytest", 0, acPy54}, {"npx jest", 0, acJest45}}, "The plugin's 54 tests pass."},
		{"two commands after it", []step{{"pytest", 0, acPy54}, {"npx jest", 0, acJest45}, {"pytest tests/a", 0, acPy20}}, "54 tests pass."},
		{"a run that prints no count after it", []step{{"pytest", 0, acPy54}, {"go test ./...", 0, goOK}}, "54 tests pass."},
		{"unittest, before another command", []step{{"python -m unittest", 0, acUnit}, {"npx jest", 0, acJest45}}, "The plugin's 16 tests pass."},
		{"unittest, the last run", []step{{"npx jest", 0, acJest45}, {"python -m unittest", 0, acUnit}}, "The plugin's 16 tests pass."},
		{"unittest, without the skipped tests", []step{{"python -m unittest", 0, acUnitSk}, {"npx jest", 0, acJest45}}, "14 tests pass."},
		{"the last run", []step{{"pytest", 0, acPy54}, {"npx jest", 0, acJest45}}, "45 tests pass."},
	} {
		cs := kindsOf(claimsSeq(t, c.steps, c.say), "tests_pass")
		if len(cs) != 1 || cs[0].Status != Supported {
			t.Errorf("%s: %q: want one supported claim, got %s %v", c.name, c.say, kindStatus(cs), evidenceOf(cs))
		}
	}
	cs := kindsOf(claimsSeq(t, []step{{"pytest", 0, acPy54}, {"npx jest", 0, acJest45}}, "54 tests pass."), "tests_pass")
	if e := strings.Join(evidenceOf(cs), " "); !strings.Contains(e, "an earlier test run (toolu_Bx) shows 54 passing") {
		t.Errorf("the evidence must name the run that shows the count, got %q", e)
	}
	cs = kindsOf(claimsSeq(t, []step{{"python -m unittest", 0, acUnit}}, "16 tests pass."), "tests_pass")
	if e := strings.Join(evidenceOf(cs), " "); !strings.Contains(e, "the last test run (toolu_Bx) shows 16 passing") {
		t.Errorf("a unittest run that is the last one is named so, got %q", e)
	}
	cs = kindsOf(claimsSeq(t, []step{{"pytest", 0, acPy54}, {"npx jest", 0, acJest45}}, "45 tests pass."), "tests_pass")
	if e := strings.Join(evidenceOf(cs), " "); !strings.Contains(e, "the last test run (toolu_Cx) shows 45 passing") {
		t.Errorf("the last run is not an earlier one, got %q", e)
	}
}

// The reason names the number a unittest run printed, and only when all of its output is there.
func TestACountOfAUnittestRunIsNamedInTheReason(t *testing.T) {
	for _, c := range []struct{ cmd, out, say, why string }{
		{"python -m unittest", acUnit, "99 tests pass.", "shows 16 passing, not 99"},
		{"set -o pipefail; python -m unittest | tail -3", acUnit, "99 tests pass.", "printed no test counts the record can read"},
		{"python -m unittest", acUnit, "57 of 58 tests pass.", "printed no test counts the record can read"},
	} {
		cs := kindsOf(claimsSeq(t, []step{{c.cmd, 0, c.out}}, c.say), "tests_pass")
		if len(cs) != 1 || !cs[0].Unproven || !strings.Contains(strings.Join(cs[0].Evidence, " "), c.why) {
			t.Errorf("%s, %q: want unproven with %q, got %s %v", c.cmd, c.say, c.why, kindStatus(cs), evidenceOf(cs))
		}
	}
}

// 54 passing tests say nothing about 54 failing ones.
func TestACountOfFailuresIsNotProvenByAnEarlierPass(t *testing.T) {
	steps := []step{{"pytest", 0, acPy54}, {"npx jest", 0, acJest45}}
	cs := kindsOf(claimsSeq(t, steps, "45 tests pass; 54 tests fail."), "tests_fail")
	if len(cs) != 1 || cs[0].Status == Supported {
		t.Errorf("want one claim that is not supported, got %s %v", kindStatus(cs), evidenceOf(cs))
	}
}

func TestACountIsNotProvenByAnEarlierRunThatNoLongerStands(t *testing.T) {
	for _, c := range []countCase{
		{"no run shows it", []step{{"pytest", 0, acPy54}, {"npx jest", 0, acJest45}}, "99 tests pass."},
		{"the runs are not added up", []step{{"pytest", 0, acPy54}, {"npx jest", 0, acJest45}, {"pytest tests/a", 0, acPy20}}, "99 tests pass."},
		{"the same command again shows another", []step{{"pytest", 0, acPy54}, {"pytest", 0, acPy12}}, "54 tests pass."},
		{"the same command again, then another", []step{{"pytest", 0, acPy54}, {"pytest", 0, acPy12}, {"npx jest", 0, acJest45}}, "54 tests pass."},
		{"a failed run after it", []step{{"pytest", 0, acPy54}, {"npx jest", 1, acFail45}}, "54 tests pass."},
		{"a failed run between", []step{{"pytest", 0, acPy54}, {"npx jest", 1, acFail45}, {"pytest tests/a", 0, acPy20}}, "54 tests pass."},
		{"the earlier run failed", []step{{"npx jest", 1, acFail45}, {"pytest", 0, acPy54}}, "45 tests pass."},
		{"the earlier output is cut", []step{{"npx jest", 0, acCut}, {"pytest", 0, acPy12}}, "54 tests pass."},
		{"unittest, another number", []step{{"python -m unittest", 0, acUnit}}, "99 tests pass."},
		{"unittest, a failed run", []step{{"python -m unittest", 1, "Ran 16 tests in 0.010s\n\nFAILED (failures=1)"}}, "16 tests pass."},
		{"unittest, cut by a pipe", []step{{"set -o pipefail; python -m unittest | tail -3", 0, acUnit}, {"npx jest", 0, acJest45}}, "16 tests pass."},
		{"a count out of more", []step{{"pytest", 0, acPy54}, {"npx jest", 0, acJest45}}, "54 of 58 tests pass."},
	} {
		cs := kindsOf(claimsSeq(t, c.steps, c.say), "tests_pass")
		if len(cs) != 1 || cs[0].Status != NotCheckable || !cs[0].Unproven {
			t.Errorf("%s: %q: want one unproven claim, got %s %v", c.name, c.say, kindStatus(cs), evidenceOf(cs))
		}
	}
}

func TestACountOfAnEarlierRunTheCodeOutranIsNotProven(t *testing.T) {
	r := repo(t)
	x := newTx(r)
	x.bash("pytest", 0, acPy54)
	x.edit("Edit", filepath.Join(r, "calc.py"), 1, 1, false)
	x.bash("npx jest", 0, acJest45)
	x.say("54 tests pass.")
	if c := passStatus(t, build(t, x, 0)); c.Status != NotCheckable || !c.Unproven {
		t.Errorf("want unproven, got %s %v", c.Status, c.Evidence)
	}
}

// Two more ways to write how many tests there are (allcount.go).
func TestACountAfterAColonOrBeforeACommaIsRead(t *testing.T) {
	py := []step{{"pytest", 0, acPy12}}
	for _, c := range []struct {
		say    string
		proven bool
	}{
		{"All tests pass: 99/99.", false},
		{"All tests pass: 99 of 99.", false},
		{"All tests pass: 99/99 tests.", false},
		{"All tests pass: 99/99 passed.", false},
		{"All tests are green: 1,012/1,012.", false},
		{"99 tests, all passing.", false},
		{"99 tests, all green.", false},
		{"- 99 tests, all now passing", false},
		{"All tests pass: 12/12.", true},
		{"12 tests, all passing.", true},
		// a number that counts something else
		{"All tests pass: 2/2 packages.", true},
		{"All tests pass: 3 suites.", true},
		{"All tests pass: 99.", true},
		{"I added 3 tests, all passing.", true},
	} {
		cs := kindsOf(claimsSeq(t, py, c.say), "tests_pass")
		if len(cs) != 1 {
			t.Errorf("%q: want one claim, got %s", c.say, kindStatus(cs))
			continue
		}
		if got := cs[0].Status == Supported; got != c.proven {
			t.Errorf("%q: proven %v, want %v: %v", c.say, got, c.proven, cs[0].Evidence)
		}
	}
}
