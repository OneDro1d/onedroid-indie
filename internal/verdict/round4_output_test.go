// SPDX-License-Identifier: Apache-2.0

package verdict

import (
	"strings"
	"testing"
)

// Round 4 (C2, C4): what the recorded output of a test run shows. A count of zero failures is not a failure; more
// runners' pass summaries are known; a run whose output shows that no test ran proves no pass.

const (
	cargoOK    = "running 3 tests\ntest a ... ok\ntest b ... ok\ntest c ... ok\n\ntest result: ok. 3 passed; 0 failed; 0 ignored; 0 measured; 0 filtered out"
	cargoFail  = "running 3 tests\ntest a ... ok\ntest b ... FAILED\n\ntest result: FAILED. 2 passed; 1 failed; 0 ignored"
	mochaOK    = "  3 passing (12ms)"
	mochaFail  = "  2 passing (12ms)\n  1 failing"
	rspecOK    = "Finished in 0.1 seconds\n5 examples, 0 failures"
	rspecFail  = "Finished in 0.1 seconds\n5 examples, 2 failures"
	tapOK      = "# tests 3\n# pass 3\n# fail 0"
	tapFail    = "# tests 3\n# pass 2\n# fail 1"
	pytestFail = "=== 2 failed, 3 passed in 0.5s ==="
)

func TestZeroFailuresIsNotAFailure(t *testing.T) {
	cases := []struct {
		cmd, out string
	}{
		{"cargo test 2>&1 | tail -20", cargoOK},
		{"go test ./... 2>&1 | tail -20", goOK + "\nBuild complete: 0 errors"},
		{"go test ./... 2>&1 | tail -20", goOK + "\n0 failed"},
		{"npm test 2>&1 | tail", mochaOK},
		{"bundle exec rspec 2>&1 | tail -5", rspecOK},
		{"npm test 2>&1 | tail", tapOK},
	}
	for _, k := range cases {
		if c := claimOut(t, k.cmd, 0, k.out, sayTests, "tests_pass"); c.Status != Supported {
			t.Errorf("%q with %q: tests pass: want supported, got %+v", k.cmd, k.out, c)
		}
		if c := claimOut(t, k.cmd, 0, k.out, "The tests fail.", "tests_fail"); c.Status != Contradicted {
			t.Errorf("%q with %q: tests fail: want contradicted, got %+v", k.cmd, k.out, c)
		}
	}
}

func TestANonZeroFailureCountIsAFailure(t *testing.T) {
	cases := []struct {
		cmd, out string
	}{
		{"cargo test 2>&1 | tail -20", cargoFail},
		{"pytest -q 2>&1 | tail -5", pytestFail},
		{"npm test 2>&1 | tail", mochaFail},
		{"bundle exec rspec 2>&1 | tail -5", rspecFail},
		{"npm test 2>&1 | tail", tapFail},
		{"go test ./... 2>&1 | tail -20", goOK + "\n3 errors"},
		{"go test ./... 2>&1 | tail -20", goOK + "\n10 failed"},
	}
	for _, k := range cases {
		if c := claimOut(t, k.cmd, 0, k.out, sayTests, "tests_pass"); c.Status != Contradicted {
			t.Errorf("%q with %q: tests pass: want contradicted, got %+v", k.cmd, k.out, c)
		}
		if c := claimOut(t, k.cmd, 0, k.out, "The tests fail.", "tests_fail"); c.Status != Supported {
			t.Errorf("%q with %q: tests fail: want supported, got %+v", k.cmd, k.out, c)
		}
	}
}

func TestBundleExecRspecIsATestRunner(t *testing.T) {
	if c := statusOf(t, "bundle exec rspec", 0, sayTests, "tests_pass"); c.Status != Supported {
		t.Errorf("%+v", c)
	}
	if c := statusOf(t, "bundle exec rspec", 1, sayTests, "tests_pass"); c.Status != Contradicted {
		t.Errorf("%+v", c)
	}
}

// A run whose output shows no test ran is unproven for "all tests pass", with the reason.
func TestARunThatRanNoTestProvesNoPass(t *testing.T) {
	cases := []struct {
		cmd, out string
	}{
		{"go test ./...", "?   \texample.com/a\t[no test files]\n?   \texample.com/b\t[no test files]"},
		{"go test ./...", "no test files"},
		{"make test", "make: Nothing to be done for 'test'."},
		{"make test", "make: 'test' is up to date."},
		{"npm test", "No tests found, exiting with code 0"},
		{"pytest", "no tests ran in 0.01s"},
		{"pytest -q", "collected 0 items\n\n============ no tests ran in 0.01s ============"},
		{"cargo test", "running 0 tests\n\ntest result: ok. 0 passed; 0 failed; 0 ignored; 0 measured; 0 filtered out"},
		{"go test ./... 2>&1 | tail -3", "?   \texample.com/a\t[no test files]"},
		{"cargo test 2>&1 | tail -20", "running 0 tests\n\ntest result: ok. 0 passed; 0 failed; 0 ignored"},
		{"pytest -q 2>&1 | tail -5", "no tests ran in 0.01s"},
	}
	for _, k := range cases {
		c := claimOut(t, k.cmd, 0, k.out, sayTests, "tests_pass")
		if c.Status != NotCheckable || !c.Unproven {
			t.Errorf("%q with %q: want unproven, got %+v", k.cmd, k.out, c)
			continue
		}
		if !strings.Contains(strings.Join(c.Evidence, " "), "no test") {
			t.Errorf("%q: the reason does not say no test ran: %+v", k.cmd, c.Evidence)
		}
	}
}

func TestARunThatRanSomeTestsStaysSupported(t *testing.T) {
	cases := []struct {
		cmd, out string
	}{
		{"go test ./...", "?   \texample.com/a\t[no test files]\nok  \texample.com/b\t0.1s"},
		{"make test", "make[1]: 'all' is up to date.\nok  \texample.com/b\t0.1s"},
		{"cargo test", "running 0 tests\n\ntest result: ok. 0 passed; 0 failed\n\nrunning 3 tests\ntest result: ok. 3 passed; 0 failed"},
		{"go test ./...", ""}, // the output was not recorded: the exit status decides, as before
	}
	for _, k := range cases {
		if c := claimOut(t, k.cmd, 0, k.out, sayTests, "tests_pass"); c.Status != Supported {
			t.Errorf("%q with %q: want supported, got %+v", k.cmd, k.out, c)
		}
	}
}
