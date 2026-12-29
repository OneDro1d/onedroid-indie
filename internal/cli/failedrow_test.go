// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"strings"
	"testing"
)

// A submitted row that says all tests pass and cites a run that failed is disproven by that run. Any other row on a
// failed run keeps its mark: the command ran, and the hash is of what it printed.
func TestARowThatSaysAllPassOnAFailedRun(t *testing.T) {
	const cmd, bad, good = "pytest", "1 failed, 11 passed in 0.10s\n", "12 passed in 0.10s\n"
	const shown = "Exit code 1\n" + bad // all Claude Code keeps of a failed call is this text
	failed := auditCall{id: "toolu_f", cmd: cmd, out: bad, fail: true}
	passed := auditCall{id: "toolu_p", cmd: cmd, out: good}
	piped := auditCall{id: "toolu_q", cmd: "pytest | cat", out: bad}
	grep := auditCall{id: "toolu_g", cmd: "grep -c x f", out: "0\n", fail: true}
	gotest := auditCall{id: "toolu_t", cmd: "go test ./...", out: "--- FAIL: TestReverse (0.00s)\nFAIL\texample.com/reverse\t0.01s\nFAIL\n", fail: true}
	npm := auditCall{id: "toolu_n", cmd: "npm test", out: "Tests:       1 failed, 11 passed, 12 total\n", fail: true}
	for _, c := range []struct {
		name  string
		calls []auditCall
		row   string
		mark  string
	}{
		{"all tests, pytest", []auditCall{failed}, expectRow("C-001", "All tests pass.", "", cmd, shown), "🔴"},
		{"all tests, go", []auditCall{gotest}, expectRow("C-001", "All tests pass.", "", "go test ./...", "Exit code 1\n"+gotest.out), "🔴"},
		{"all tests, npm", []auditCall{npm}, expectRow("C-001", "All tests pass.", "", "npm test", "Exit code 1\n"+npm.out), "🔴"},
		{"the suite", []auditCall{failed}, expectRow("C-001", "The test suite passes", "", cmd, shown), "🔴"},
		{"the tests", []auditCall{failed}, expectRow("C-001", "the tests pass", "", cmd, shown), "🔴"},
		{"expect pass", []auditCall{failed}, expectRow("C-001", "the parser works", "pass", cmd, shown), "🔴"},
		{"a later run passed, the failed one is cited", []auditCall{failed, passed}, expectRow("C-001", "All tests pass.", "", cmd, shown), "🔴"},
		{"the passed run is cited", []auditCall{failed, passed}, expectRow("C-001", "All tests pass.", "pass", cmd, good), "🟢"},
		{"an earlier pass is cited, a later run failed", []auditCall{passed, failed}, expectRow("C-001", "the parser works", "pass", cmd, good), "🟢"},
		{"failures behind a pipe", []auditCall{piped}, expectRow("C-001", "All tests pass.", "pass", "pytest | cat", bad), "🟠"},
		{"a log line that ends a word in a number", []auditCall{{id: "toolu_v", cmd: "npm test", out: "round1 failed (502)\n      Tests  998 passed (998)\n"}},
			expectRow("C-001", "All tests pass.", "pass", "npm test", "round1 failed (502)\n      Tests  998 passed (998)\n"), "🟢"},
		{"it says the suite fails", []auditCall{failed}, expectRow("C-001", "the test suite fails", "", cmd, shown), "🟢"},
		{"it failed before the fix", []auditCall{failed}, expectRow("C-001", "the tests failed before the fix", "", cmd, shown), "🟢"},
		{"both counts", []auditCall{failed}, expectRow("C-001", "11 tests pass and 1 fails", "", cmd, shown), "🟢"},
		{"RED then counts", []auditCall{failed}, expectRow("C-001", "At the RED commit the image tests fail against the old code: 1 failed, 11 passed.", "", cmd, shown), "🟢"},
		{"expect fail", []auditCall{failed}, expectRow("C-001", "the new test fails", "fail", cmd, shown), "🟢"},
		{"expect fail, a text that says pass", []auditCall{failed}, expectRow("C-001", "All tests pass.", "fail", cmd, shown), "🔴"},
		{"one named test", []auditCall{failed}, expectRow("C-001", "TestReverse passes", "", cmd, shown), "🟢"},
		{"a part of the run", []auditCall{failed}, expectRow("C-001", "In the same run my round 2 test of claims joined to a promise or request passes", "", cmd, shown), "🟢"},
		{"a part by its folder", []auditCall{failed}, expectRow("C-001", "the parser tests pass", "", cmd, shown), "🟢"},
		{"all but one", []auditCall{failed}, expectRow("C-001", "All tests pass except test_parser", "", cmd, shown), "🟢"},
		{"no test run", []auditCall{grep}, expectRow("C-001", "All tests pass.", "pass", "grep -c x f", "Exit code 1\n0\n"), "🟢"},
		{"a check that passed", []auditCall{{id: "toolu_h", cmd: "gh pr checks 194", out: "macOS pass\nlint fail\n", fail: true}},
			expectRow("C-001", "#194's macOS check passed", "", "gh pr checks 194", "Exit code 1\nmacOS pass\nlint fail\n"), "🟢"},
	} {
		t.Run(c.name, func(t *testing.T) {
			dir, tp := auditSession(t, c.calls)
			a := stopWith(t, dir, tp, "Done.\n"+strings.TrimPrefix(block(c.row), "Done.\n"))
			all := a["reason"] + a["systemMessage"]
			if !strings.Contains(all, c.mark+" C-001") || (c.mark == "🟢") == (a["decision"] == "block") {
				t.Fatalf("want %s: %v", c.mark, a)
			}
			if c.mark != "🟢" && !strings.Contains(all, "failed") {
				t.Errorf("the reason does not say that the run failed: %v", a)
			}
		})
	}
}

// The same log line beside the same sentence in the reply.
func TestALogLineIsNoFailingTestInTheReply(t *testing.T) {
	dir, tp := auditSession(t, []auditCall{{id: "toolu_v", cmd: "npm test", out: "round1 failed (502)\n      Tests  998 passed (998)\n"}})
	if a := stopWith(t, dir, tp, "All tests pass."); a["decision"] == "block" || !strings.Contains(a["systemMessage"], "🟢") {
		t.Errorf("want it proven: %v", a)
	}
}

// Only a proven row is read against its run: a promise that cites one keeps its mark.
func TestAPromiseOnAFailedRunKeepsItsMark(t *testing.T) {
	const cmd, bad = "pytest", "1 failed, 11 passed in 0.10s\n"
	dir, tp := auditSession(t, []auditCall{{id: "toolu_f", cmd: cmd, out: bad, fail: true}})
	row := strings.Replace(expectRow("C-001", "All tests pass.", "pass", cmd, "Exit code 1\n"+bad), `"process"`, `"promise"`, 1)
	if a := stopWith(t, dir, tp, block(row)); a["decision"] == "block" || !strings.Contains(a["systemMessage"], "⚪ C-001") {
		t.Errorf("want ⚪: %v", a)
	}
}
