// SPDX-License-Identifier: Apache-2.0

package verdict

import (
	"strings"
	"testing"
)

// The flags that narrow a test run belong to the runner: `-t` is a test name filter for jest and vitest, but the top-level
// directory for `python -m unittest discover`; `-p` is the file pattern there, and a plugin for pytest.

const unittestOK = "..." + "\n----------------------------------------------------------------------\nRan 3 tests in 0.1s\n\nOK"

func TestUnittestFlagsThatDoNotNarrowTheRun(t *testing.T) {
	for _, cmd := range []string{
		"python3 -m unittest",
		"python3 -m unittest discover",
		"python3 -m unittest discover -t /w",
		"python3 -m unittest discover -s tests",
		"python3 -m unittest discover -s /w/tests_claim -t /w",
		"python -m unittest discover -s tests -t . -v",
		"python3 -m unittest discover --top-level-directory /w",
		"python3 -m unittest discover --start-directory tests",
	} {
		c := claimOut(t, cmd, 0, unittestOK, sayTests, "tests_pass")
		if c.Status != Supported {
			t.Errorf("%q: want supported (no flag narrows), got %s %v", cmd, c.Status, c.Evidence)
		}
		if strings.Contains(strings.Join(c.Evidence, " "), "narrower") {
			t.Errorf("%q: called narrower: %v", cmd, c.Evidence)
		}
	}
}

func TestUnittestNarrowingIsUnproven(t *testing.T) {
	for _, cmd := range []string{
		"python3 -m unittest -k parse",
		"python3 -m unittest discover -k parse",
		"python3 -m unittest discover -p test_zz_holdout_p12.py",
		"python3 -m unittest discover -s /w/tests_claim -t /w -p test_zz_holdout_p12.py",
		"python3 -m unittest discover --pattern test_a*.py",
		"python3 -m unittest pkg.test_mod",
		"python3 -m unittest pkg.test_mod.TestClass.test_method",
		"python3 -m unittest tests/test_x.py",
	} {
		c := claimOut(t, cmd, 0, unittestOK, sayTests, "tests_pass")
		if c.Status != NotCheckable || !c.Unproven || !strings.Contains(strings.Join(c.Evidence, " "), "narrower") {
			t.Errorf("%q: want unproven (narrower), got %s %v", cmd, c.Status, c.Evidence)
		}
	}
}

func TestNameFilterShortFlagStillNarrowsJestAndVitest(t *testing.T) {
	for _, cmd := range []string{
		"npx jest -t refund",
		"jest -t refund",
		"jest --testNamePattern refund",
		"npx vitest run -t refund",
		"vitest -t refund",
		"vitest run --testNamePattern refund",
	} {
		c := claimOut(t, cmd, 0, "Tests: 3 passed, 3 total", sayTests, "tests_pass")
		if c.Status != NotCheckable || !c.Unproven || !strings.Contains(strings.Join(c.Evidence, " "), "narrower") {
			t.Errorf("%q: want unproven (narrower), got %s %v", cmd, c.Status, c.Evidence)
		}
	}
}

// jest parses its command line with yargs and vitest with cac: both take the kebab-case spelling of a camelCase flag, so a
// runner's own list keeps every filter the shared list knew for it, in both spellings, and jest's short -o and -f.
func TestJestAndVitestFilterSpellingsStillNarrow(t *testing.T) {
	for _, cmd := range []string{
		"npx jest --test-name-pattern refund",
		"npx jest --test-name-pattern=refund",
		"npx jest --test-path-pattern=cart",
		"npx jest --testPathPatterns=cart",
		"npx jest --test-path-patterns=cart",
		"npx jest -o",
		"npx jest --only-changed",
		"npx jest -f",
		"npx jest --onlyFailures",
		"npx jest --changedSince=main",
		"npx jest --changed-since=main",
		"npx jest --lastCommit",
		"npx jest --last-commit",
		"npx jest --find-related-tests=src/a.js",
		"npx jest --select-projects=web",
		"npx vitest run --test-name-pattern refund",
		"npx vitest run --test-name-pattern=refund",
	} {
		c := claimOut(t, cmd, 0, "Tests: 3 passed, 3 total", sayTests, "tests_pass")
		if c.Status != NotCheckable || !c.Unproven || !strings.Contains(strings.Join(c.Evidence, " "), "narrower") {
			t.Errorf("%q: want unproven (narrower), got %s %v", cmd, c.Status, c.Evidence)
		}
	}
}

func TestPytestPluginFlagDoesNotNarrowButItsFiltersDo(t *testing.T) {
	if c := claimOut(t, "pytest -p no:cacheprovider", 0, pyOK, sayTests, "tests_pass"); c.Status != Supported {
		t.Errorf("pytest -p is a plugin, not a filter: want supported, got %s %v", c.Status, c.Evidence)
	}
	for _, cmd := range []string{"pytest -k cart", "pytest -m slow", "pytest --deselect a.py::t", "pytest --lf"} {
		if c := claimOut(t, cmd, 0, pyOK, sayTests, "tests_pass"); c.Status != NotCheckable || !strings.Contains(strings.Join(c.Evidence, " "), "narrower") {
			t.Errorf("%q: want unproven (narrower), got %s %v", cmd, c.Status, c.Evidence)
		}
	}
}

func TestGoTestAfterTheChdirFlagIsATestRun(t *testing.T) {
	for _, cmd := range []string{"go -C /w test ./...", "go -C=/w test ./..."} {
		if c := claimOut(t, cmd, 0, goOK, sayTests, "tests_pass"); c.Status != Supported {
			t.Errorf("%q: want supported, got %s %v", cmd, c.Status, c.Evidence)
		}
		if c := claimOut(t, cmd, 1, goFail, sayTests, "tests_pass"); c.Status != Contradicted {
			t.Errorf("%q exit 1: want contradicted, got %s %v", cmd, c.Status, c.Evidence)
		}
	}
	// `go -C` before another subcommand is not a test run
	if c := claimOut(t, "go -C /w vet ./...", 0, "", sayTests, "tests_pass"); c.Status == Supported {
		t.Errorf("go -C vet is not a test run: %+v", c)
	}
}

// Issue 52: a unittest run, then two go test runs, then a sentence about the go result. The last test run is the latest
// test call of any runner, and the unittest `-t` is not a filter.
func threeCalls(t *testing.T, gocmd string) (*tx, string) {
	x := newTx(repo(t))
	x.bash("python3 -m unittest discover -s /w/tests_claim -t /w -p test_zz_holdout_p12.py", 0, unittestOK)
	x.bash(gocmd, 1, goFail)
	last := x.bash(gocmd, 0, goOK)
	return x, last
}

func TestTheLastTestRunIsTheLatestCallOfAnyRunner(t *testing.T) {
	for _, gocmd := range []string{"go test ./internal/skills/", "go -C /w test ./internal/skills/"} {
		for _, say := range []string{
			"The go test run passes now.",
			"The skills tests pass now.",
			"All tests pass.",
		} {
			x, last := threeCalls(t, gocmd)
			x.say(say)
			c := claim(t, build(t, x, 0), "tests_pass")
			ev := strings.Join(c.Evidence, " ")
			if !strings.Contains(ev, last) {
				t.Errorf("%q then %q: the evidence does not name the last run %s: %v", gocmd, say, last, c.Evidence)
			}
			if strings.Contains(ev, "(-t)") || strings.Contains(ev, "-t)") {
				t.Errorf("%q then %q: the evidence calls a run narrower for -t: %v", gocmd, say, c.Evidence)
			}
		}
	}
}

func TestACitedGoTestIsJudgedAgainstTheLatestGoRun(t *testing.T) {
	x, last := threeCalls(t, "go -C /w test ./internal/skills/")
	x.say("`go test ./internal/skills/` passes now.")
	c := claim(t, build(t, x, 0), "tests_pass")
	if !strings.Contains(strings.Join(c.Evidence, " "), last) {
		t.Errorf("the evidence does not name the last run %s: %v", last, c.Evidence)
	}
}
