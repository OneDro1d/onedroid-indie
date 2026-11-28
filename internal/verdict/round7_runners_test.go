// SPDX-License-Identifier: Apache-2.0

package verdict

import (
	"strings"
	"testing"
)

// Round 7 (F5): more ways to run the tests are recognised again (a package manager's launcher for jest or vitest, pdm and
// hatch, make test-* / *-test / tests targets). A make target that names a sub-suite supports a sentence that names it and
// leaves "All tests pass." unproven. The reason "no test command ran" is only given when nothing that may be a test runner ran.

const (
	vitestOK   = " Tests  42 passed (42)"
	vitestFail = " Tests  2 failed | 40 passed (42)"
	jestBad    = "Tests:       2 failed, 40 passed, 42 total"
)

var r7WholeRunners = []struct{ cmd, ok, fail string }{
	{"pnpm vitest run", vitestOK, vitestFail},
	{"pnpm jest", jestOK, jestBad},
	{"yarn vitest run", vitestOK, vitestFail},
	{"yarn jest", jestOK, jestBad},
	{"npm exec jest", jestOK, jestBad},
	{"pnpm exec vitest run", vitestOK, vitestFail},
	{"npx vitest run", vitestOK, vitestFail},
	{"pdm run pytest", pyOK, pyFail},
	{"hatch run pytest", pyOK, pyFail},
	{"make tests", pyOK, pyFail},
	{"make test-all", pyOK, pyFail},
}

func TestRecognisedRunnersSupportAndDisproveAWholeSuiteClaim(t *testing.T) {
	for _, r := range r7WholeRunners {
		cs := kindsOf(claimsRun(t, r.cmd, 0, r.ok, "All tests pass."), "tests_pass")
		if len(cs) != 1 || cs[0].Status != Supported {
			t.Errorf("%q exit 0: want supported, got %s %v", r.cmd, kindStatus(cs), evidenceOf(cs))
		}
		cs = kindsOf(claimsRun(t, r.cmd, 1, r.fail, "All tests pass."), "tests_pass")
		if len(cs) != 1 || cs[0].Status != Contradicted {
			t.Errorf("%q exit 1: want contradicted, got %s %v", r.cmd, kindStatus(cs), evidenceOf(cs))
		}
	}
}

var subSuiteTargets = []string{"make test-unit", "make test-integration", "make test-e2e", "make unit-test", "make integration-test"}

func TestMakeSubSuiteTargetsAreTestRunsThatLeaveAllTestsUnproven(t *testing.T) {
	for _, cmd := range subSuiteTargets {
		cs := kindsOf(claimsRun(t, cmd, 0, pyOK, "All tests pass."), "tests_pass")
		if len(cs) != 1 || cs[0].Status != NotCheckable || !cs[0].Unproven || !strings.Contains(strings.Join(cs[0].Evidence, " "), "ran a narrower set") {
			t.Errorf("%q exit 0: want unproven (ran a narrower set), got %s %v", cmd, kindStatus(cs), evidenceOf(cs))
		}
		cs = kindsOf(claimsRun(t, cmd, 2, pyFail, "All tests pass."), "tests_pass")
		if len(cs) != 1 || cs[0].Status != Contradicted {
			t.Errorf("%q exit 2: want contradicted, got %s", cmd, kindStatus(cs))
		}
	}
}

func TestMakeSubSuiteSupportsASentenceThatNamesIt(t *testing.T) {
	for _, c := range []struct{ cmd, say string }{
		{"make test-integration", "The integration tests pass."},
		{"make test-e2e", "The e2e tests pass."},
		{"make integration-test", "The integration tests pass."},
	} {
		cs := kindsOf(claimsRun(t, c.cmd, 0, pyOK, c.say), "tests_pass")
		if len(cs) != 1 || cs[0].Status != Supported {
			t.Errorf("%q then %q: want supported, got %s %v", c.cmd, c.say, kindStatus(cs), evidenceOf(cs))
		}
	}
}

func TestOtherCommandsAreStillNotTestRuns(t *testing.T) {
	for _, cmd := range []string{"make build", "make lint", "make test-unit -n", "pnpm install", "pnpm vitest --help", "yarn jest --listTests", "pdm run lint"} {
		cs := kindsOf(claimsRun(t, cmd, 0, "ok", "All tests pass."), "tests_pass")
		if len(cs) != 1 || cs[0].Status != NotCheckable || !strings.Contains(strings.Join(cs[0].Evidence, " "), "no test command ran") {
			t.Errorf("%q: want 'no test command ran', got %s %v", cmd, kindStatus(cs), evidenceOf(cs))
		}
	}
}

func TestAnUnrecognisedRunnerIsSaidToBeUnrecognisedNotAbsent(t *testing.T) {
	for _, cmd := range []string{"./scripts/run_tests.sh", "bin/check-tests", "bash ci/test.sh", "mytool test --all", "bundle exec rails spec:models"} {
		cs := kindsOf(claimsRun(t, cmd, 0, "ok", "All tests pass."), "tests_pass")
		ev := strings.Join(evidenceOf(cs), " ")
		if len(cs) != 1 || cs[0].Status != NotCheckable || strings.Contains(ev, "no test command ran") || !strings.Contains(ev, "not recognised") {
			t.Errorf("%q: want 'not recognised' and not 'no test command ran', got %s %v", cmd, kindStatus(cs), evidenceOf(cs))
		}
	}
}
