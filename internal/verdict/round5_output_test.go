// SPDX-License-Identifier: Apache-2.0

package verdict

import "testing"

// Round 5 (F3): a failure marker in recorded output is a runner's summary or result line, not free log text. Ordinary
// log lines in a passing run are not failures; colour codes do not hide a summary.

const piped = "go test ./... 2>&1 | tail -20"

func TestLogTextInAPassingRunIsNotAFailure(t *testing.T) {
	for _, log := range []string{
		"retry_test.go:40: 2 errors injected, as expected",
		"cli_test.go:12: exit status 1 (expected)",
		"    server_test.go:8: 3 failed attempts, then ok",
		"    foo_test.go:9: panic: recovered as expected",
		"    foo_test.go:9: FAIL path exercised on purpose",
		"WARN 4 errors were retried",
		"    foo_test.go:9: 2 failing probes (expected)",
	} {
		out := goOK + "\n" + log
		if c := claimOut(t, piped, 0, out, sayTests, "tests_pass"); c.Status != Supported {
			t.Errorf("log %q: tests pass: want supported, got %+v", log, c)
		}
		if c := claimOut(t, piped, 0, out, "The tests fail.", "tests_fail"); c.Status != Contradicted {
			t.Errorf("log %q: tests fail: want contradicted, got %+v", log, c)
		}
	}
}

func TestRunnerSummariesAreStillFailures(t *testing.T) {
	cases := []struct{ cmd, out string }{
		{piped, goFail},
		{piped, goOK + "\nFAIL\texample.com/c\t0.1s"},
		{piped, goOK + "\n--- FAIL: TestY (0.00s)"},
		{piped, goOK + "\n    --- FAIL: TestY/sub (0.00s)"},
		{piped, goOK + "\npanic: boom"},
		{piped, goOK + "\nexit status 1\nFAIL\texample.com/c\t0.1s"},
		{"pytest -q 2>&1 | tail -5", "2 failed, 3 passed in 0.5s"},
		{"pytest 2>&1 | tail -5", "=========== 2 failed, 3 passed in 0.5s ==========="},
		{"pytest 2>&1 | tail -5", "=========== 1 error in 0.5s ==========="},
		{"npx jest 2>&1 | tail", "Tests:       1 failed, 4 passed, 5 total"},
		{"npx vitest run 2>&1 | tail", "      Tests  1 failed | 4 passed (5)\nTests: 1 failed, 4 passed"},
		{"cargo test 2>&1 | tail -20", cargoFail},
		{"npm test 2>&1 | tail", mochaFail},
		{"npm test 2>&1 | tail", "TAP version 13\nnot ok 1 - x"},
		{"npm test 2>&1 | tail", tapFail},
		{"bundle exec rspec 2>&1 | tail -5", rspecFail},
	}
	for _, k := range cases {
		if c := claimOut(t, k.cmd, 0, k.out, sayTests, "tests_pass"); c.Status != Contradicted {
			t.Errorf("%q with %q: tests pass: want contradicted, got %+v", k.cmd, k.out, c)
		}
	}
}

func TestColouredSummariesAreRead(t *testing.T) {
	green := []struct{ cmd, out string }{
		{"pytest 2>&1 | tail -5", "\x1b[32m=========== 5 passed in 0.5s ===========\x1b[0m"},
		{"npx jest 2>&1 | tail", "\x1b[1mTests:\x1b[22m       \x1b[32m5 passed\x1b[39m, 5 total"},
		{piped, "\x1b[32mok  \x1b[0m\texample.com/a\t0.1s"},
	}
	for _, k := range green {
		if c := claimOut(t, k.cmd, 0, k.out, sayTests, "tests_pass"); c.Status != Supported {
			t.Errorf("%q with coloured %q: want supported, got %+v", k.cmd, k.out, c)
		}
	}
	red := []struct{ cmd, out string }{
		{"pytest 2>&1 | tail -5", "\x1b[31m\x1b[1m=========== 2 failed, 3 passed in 0.5s ===========\x1b[0m"},
		{"npx jest 2>&1 | tail", "\x1b[1mTests:\x1b[22m       \x1b[31m1 failed\x1b[39m, \x1b[32m4 passed\x1b[39m, 5 total"},
	}
	for _, k := range red {
		if c := claimOut(t, k.cmd, 0, k.out, sayTests, "tests_pass"); c.Status != Contradicted {
			t.Errorf("%q with coloured %q: want contradicted, got %+v", k.cmd, k.out, c)
		}
	}
}
