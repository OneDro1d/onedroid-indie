// SPDX-License-Identifier: Apache-2.0

package verdict

import "testing"

// Round 6 (R3): test runners the earlier matcher knew (the dev branch read any mention) are test runs again when they are
// launched through a runner, a container, a plain env prefix or a timeout. A run that may not have been the cited one
// (a flags variable, PATH, a failed timeout) is still unproven.

const (
	pyOK   = "collected 3 items\n3 passed in 0.1s"
	pyFail = "collected 3 items\n1 failed, 2 passed in 0.2s"
)

var launchedRunners = []struct {
	cmd      string
	okOut    string
	failOut  string
	failExit int
}{
	{"poetry run pytest", pyOK, pyFail, 1},
	{"poetry run pytest -q", pyOK, pyFail, 1},
	{"pipenv run pytest", pyOK, pyFail, 1},
	{"docker compose run web pytest", pyOK, pyFail, 1},
	{"docker compose run --rm web pytest -q", pyOK, pyFail, 1},
	{"docker compose run --rm -e DEBUG=1 web pytest", pyOK, pyFail, 1},
	{"docker compose -f ci.yml run --rm web pytest", pyOK, pyFail, 1},
	{"docker-compose run --rm web pytest", pyOK, pyFail, 1},
	{"docker exec app pytest", pyOK, pyFail, 1},
	{"docker exec -it app pytest -q", pyOK, pyFail, 1},
	{"docker exec -w /srv app pytest", pyOK, pyFail, 1},
	{"npm run test:unit", "Tests:       3 passed, 3 total", "Tests:       1 failed, 2 passed, 3 total", 1},
	{"npm run test:e2e", "Tests:       3 passed, 3 total", "Tests:       1 failed, 2 passed, 3 total", 1},
	{"yarn test:unit", "Tests:       3 passed, 3 total", "Tests:       1 failed, 2 passed, 3 total", 1},
	{"pnpm run test:unit", "Tests:       3 passed, 3 total", "Tests:       1 failed, 2 passed, 3 total", 1},
	{"env CI=1 npm test", "Tests:       3 passed, 3 total", "Tests:       1 failed, 2 passed, 3 total", 1},
	{"env FOO=1 BAR=2 pytest", pyOK, pyFail, 1},
	{"FOO=1 go test ./...", goOK, goFail, 1},
	{"FOO=1 BAR=baz pytest", pyOK, pyFail, 1},
	{"timeout 300 go test ./...", goOK, goFail, 1},
	{"timeout -k 5 300 pytest", pyOK, pyFail, 1},
}

func TestLaunchedTestRunnersAreTestRuns(t *testing.T) {
	for _, r := range launchedRunners {
		cs := kindsOf(claimsRun(t, r.cmd, 0, r.okOut, "All tests pass."), "tests_pass")
		if len(cs) != 1 || cs[0].Status != Supported {
			t.Errorf("%q exit 0: want tests_pass supported, got %s %+v", r.cmd, kindStatus(cs), cs)
		}
	}
}

func TestLaunchedTestRunnersFailureIsAFailure(t *testing.T) {
	for _, r := range launchedRunners {
		if r.cmd[:7] == "timeout" {
			continue // a timeout's non-zero exit is not proof the tests failed: see the next test
		}
		cs := kindsOf(claimsRun(t, r.cmd, r.failExit, r.failOut, "All tests pass."), "tests_pass")
		if len(cs) != 1 || cs[0].Status != Contradicted {
			t.Errorf("%q exit %d: want tests_pass contradicted, got %s", r.cmd, r.failExit, kindStatus(cs))
		}
	}
}

func TestATimeoutWithANonZeroExitIsUnproven(t *testing.T) {
	for _, exit := range []int{1, 124} {
		cs := kindsOf(claimsRun(t, "timeout 300 go test ./...", exit, goFail, "All tests pass."), "tests_pass")
		if len(cs) != 1 || cs[0].Status != NotCheckable || !cs[0].Unproven {
			t.Errorf("timeout exit %d: want unproven, got %s", exit, kindStatus(cs))
		}
	}
}

func TestSettingsThatMayChangeTheRunAreStillUnproven(t *testing.T) {
	for _, cmd := range []string{
		"GOFLAGS=-run=X go test ./...",
		"env GOFLAGS=-run=X go test ./...",
		"MYFLAGS=x go test ./...",
		"PYTEST_ADDOPTS=-k_foo pytest",
		"NODE_OPTIONS=--require=x npm test",
		"PATH=/tmp go test ./...",
		"env PATH=/tmp go test ./...",
		"env -i go test ./...",
		"env -u HOME go test ./...",
		"timeout 300 env PATH=/tmp go test ./...",
		"nice go test ./...",
		"sudo go test ./...",
	} {
		cs := kindsOf(claimsRun(t, cmd, 0, goOK, "All tests pass."), "tests_pass")
		if len(cs) != 1 || cs[0].Status != NotCheckable || !cs[0].Unproven {
			t.Errorf("%q: want unproven, got %s", cmd, kindStatus(cs))
		}
	}
}

func TestShortStaysNarrowed(t *testing.T) {
	cs := kindsOf(claimsRun(t, "go test -short ./...", 0, goOK, "All tests pass."), "tests_pass")
	if len(cs) != 1 || cs[0].Status != NotCheckable || !cs[0].Unproven {
		t.Errorf("go test -short: want unproven, got %s", kindStatus(cs))
	}
}

func TestLaunchersThatAreNotTestRunsAreNotTestRuns(t *testing.T) {
	for _, cmd := range []string{
		"docker compose run web echo pytest",
		"docker exec app ls",
		"docker compose up -d",
		"docker compose run --rm --entrypoint sh web pytest",
		"npm run build",
		"npm run testing",
		"npm run test-helper",
		"poetry install",
		"poetry run python app.py",
		"env CI=1 npm run build",
		"timeout 30 curl localhost",
	} {
		cs := kindsOf(claimsRun(t, cmd, 0, "ok", "All tests pass."), "tests_pass")
		if len(cs) != 1 || cs[0].Status != NotCheckable || cs[0].Unproven {
			t.Errorf("%q: want no test run (not checkable, not unproven), got %s %+v", cmd, kindStatus(cs), cs)
		}
	}
}
