// SPDX-License-Identifier: Apache-2.0

package verdict

import (
	"strings"
	"testing"
)

// Which later run takes the place of an earlier one (samesuite.go), and what unittest's summary says (counts.go).

const (
	acPy53    = "============================== 53 passed in 0.51s =============================="
	acUnit54  = "Ran 54 tests in 0.010s\n\nOK"
	acUnitBad = "Ran 54 tests in 0.010s\n\nFAILED (failures=1)"
)

func countStatus(t *testing.T, name string, steps []step, say string, proven bool) {
	t.Helper()
	cs := kindsOf(claimsSeq(t, steps, say), "tests_pass")
	if len(cs) != 1 {
		t.Errorf("%s: want one claim, got %s", name, kindStatus(cs))
		return
	}
	if got := cs[0].Status == Supported; got != proven || (!proven && !cs[0].Unproven) {
		t.Errorf("%s: %q: proven %v, want %v: %s %v", name, say, got, proven, kindStatus(cs), evidenceOf(cs))
	}
}

func TestAFailedUnittestRunProvesNoCount(t *testing.T) {
	jest := step{"npx jest", 0, acJest45}
	py := step{"pytest", 0, acPy54}
	for name, steps := range map[string][]step{
		"the exit code is hidden":          {{"python3 -m unittest; echo done", 0, acUnitBad + "\ndone"}},
		"the same, an earlier run":         {{"python3 -m unittest; echo done", 0, acUnitBad + "\ndone"}, jest},
		"errors, not failures":             {{"python3 -m unittest || true", 0, "Ran 54 tests in 0.010s\n\nFAILED (errors=2, skipped=1)"}},
		"an unexpected success":            {{"python3 -m unittest || true", 0, "Ran 54 tests in 0.010s\n\nFAILED (unexpected successes=1)"}},
		"two in one call, the first fails": {{"python3 -m unittest a; python3 -m unittest b", 0, acUnitBad + "\n" + acUnit54}},
		"it ends the search":               {py, {"python3 -m unittest || true", 0, acUnitBad}},
		"it ends the search from between":  {py, {"python3 -m unittest || true", 0, acUnitBad}, jest},
	} {
		countStatus(t, name, steps, "The plugin's 54 tests pass.", false)
	}
	for _, res := range []string{"errors=2, skipped=1", "unexpected successes=1", "expected failures=1, unexpected successes=1"} {
		countStatus(t, "it ends the search: "+res, []step{py, {"python3 -m unittest || true", 0, "Ran 9 tests in 0.010s\n\nFAILED (" + res + ")"}}, "54 tests pass.", false)
	}
	countStatus(t, "a passed one does not", []step{py, {"python3 -m unittest || true", 0, acUnit}}, "54 tests pass.", true)
}

func TestTestsThatDidNotRunAreNotPassing(t *testing.T) {
	unit := func(rest string) []step {
		return []step{{"python3 -m unittest", 0, "Ran 54 tests in 0.010s\n\nOK" + rest}}
	}
	for _, c := range []struct {
		rest, say string
		proven    bool
	}{
		{"", "54 tests pass.", true},
		{" (skipped=54)", "54 tests pass.", false},
		{" (skipped=4)", "54 tests pass.", false},
		{" (skipped=4)", "50 tests pass.", true},
		{" (expected failures=4)", "54 tests pass.", false},
		{" (expected failures=4)", "50 tests pass.", true},
		{" (skipped=3, expected failures=4)", "47 tests pass.", true},
		{" (skipped=3, expected failures=4)", "51 tests pass.", false},
	} {
		countStatus(t, "OK"+c.rest, unit(c.rest), c.say, c.proven)
		countStatus(t, "earlier, OK"+c.rest, append(unit(c.rest), step{"npx jest", 0, acJest45}), c.say, c.proven)
	}
	// the result line is not there: how many were skipped is not known
	countStatus(t, "no result line", []step{{"python3 -m unittest", 0, "Ran 54 tests in 0.010s\n"}}, "54 tests pass.", false)
	countStatus(t, "two runs in one call", []step{{"python3 -m unittest a && python3 -m unittest b", 0,
		"Ran 30 tests in 0.010s\n\nOK (skipped=2)\nRan 24 tests in 0.010s\r\n\r\nOK"}}, "52 tests pass.", true)
}

// The reason names only what passed, and nothing for a run that failed.
func TestTheReasonOfAUnittestRunNamesWhatPassed(t *testing.T) {
	for _, c := range []struct{ out, why string }{
		{"Ran 54 tests in 0.010s\n\nOK (skipped=4)", "shows 50 passing, not 54"},
		{acUnitBad + "\nRan 20 tests in 0.010s\n\nOK", "printed no test counts the record can read"},
	} {
		cs := kindsOf(claimsSeq(t, []step{{"python3 -m unittest a; python3 -m unittest b", 0, c.out}}, "54 tests pass."), "tests_pass")
		if len(cs) != 1 || !cs[0].Unproven || !strings.Contains(strings.Join(cs[0].Evidence, " "), c.why) {
			t.Errorf("%q: want unproven with %q, got %s %v", c.out, c.why, kindStatus(cs), evidenceOf(cs))
		}
	}
}

func TestTheSameTestsRunAgainReplaceTheEarlierRun(t *testing.T) {
	for _, c := range [][2]string{
		{"pytest", "pytest -q"},
		{"pytest", "pytest  "},
		{"pytest  tests", "pytest tests"},
		{"pytest", "set -o pipefail; pytest | tail -1"},
		{"pytest", "pytest 2>&1"},
		{"pytest", "python -m pytest"},
		{"python3 -m pytest", "poetry run pytest -vv"},
		{"pytest", "pytest --tb short"},
		{"pytest", "pytest --tb=short -n 4 --durations 5"},
		{"pytest tests/", "pytest -x ./tests"},
		{"pytest", "pytest --some-plugin-flag value"},
		{"go test -v ./...", "go test -coverprofile out/c.out -v ./..."},
		{"pytest .", "pytest"},
		{"pytest a.py b.py", "pytest b.py a.py"},
		{"pytest -k slow", "pytest -q -k slow"},
		{"pytest -k slow", "pytest -k=slow"},
		{"cd plugin && pytest", "cd plugin && pytest -q"},
		{"python -m unittest", "python3 -m unittest -v"},
		{"npx jest", "npx jest --silent"},
	} {
		first := step{c[0], 0, acPy54}
		countStatus(t, c[0]+" then "+c[1], []step{first, {c[1], 0, acPy53}}, "54 tests pass.", false)
		countStatus(t, c[1]+" then "+c[0], []step{{c[1], 0, acPy54}, {c[0], 0, acPy53}, {"go test ./...", 0, goOK}}, "54 tests pass.", false)
	}
}

func TestOtherTestsDoNotReplaceTheEarlierRun(t *testing.T) {
	for _, c := range [][2]string{
		{"pytest", "pytest tests/a"},
		{"pytest", "pytest -q tests/a"},
		{"pytest", "pytest -v unit"},
		{"pytest", "pytest --tb short tests/a"},
		{"pytest", "pytest -k slow"},
		{"pytest", "pytest -kslow"},
		{"pytest -k slow", "pytest -k fast"},
		{"pytest", "pytest --ignore=tests/a"},
		{"pytest", "cd plugin && pytest"},
		{"cd core && pytest", "cd plugin && pytest"},
		{"pytest", "npx jest"},
		{"pytest", "python -m unittest"},
		{"python -m unittest discover -s core", "python -m unittest discover -s plugin"},
		{"python -m unittest discover --start-directory core", "python -m unittest discover --start-directory plugin"},
		{"pytest", "pytest --verbose tests/a"},
		{"npm test", "npm --prefix web test"},
		{"go test -v ./a", "go test -v -count 1 ./b"},
		{"go -C a test -v ./...", "go -C b test -v ./..."},
	} {
		countStatus(t, c[0]+" then "+c[1], []step{{c[0], 0, acPy54}, {c[1], 0, acPy12}}, "54 tests pass.", true)
	}
}
