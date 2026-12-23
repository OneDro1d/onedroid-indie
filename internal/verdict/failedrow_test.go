// SPDX-License-Identifier: Apache-2.0

package verdict

import (
	"strings"
	"testing"
)

func TestSaysAllPass(t *testing.T) {
	for _, s := range []string{
		"All tests pass.", "all tests passed", "All 12 tests pass", "all of the tests pass", "every one of our tests passes", "Every test passes", "every single test passes",
		"the tests pass", "Tests pass", "our tests are green", "the tests are all passing", "The suite passes.", "The full test suite is green",
		"The whole suite now passes", "the suite ran clean", "The parser is fixed and all tests pass", "Fixed it: all tests pass",
		"The parser is fixed. All tests pass", "All tests pass with the new parser", "all tests pass after the fix", "All tests pass (12)",
		"All tests pass, lint is clean", "the tests pass again",
	} {
		if !saysAllPass(s) {
			t.Errorf("not read: %q", s)
		}
	}
	for _, s := range []string{
		"the test suite fails", "All tests pass except test_parser", "all tests pass but one", "11 tests pass and 1 fails", "the parser tests pass",
		"TestReverse passes", "My new test passes", "all tests pass in internal/cli", "all tests that ran pass", "the unit tests pass",
		"Talos merges when all tests pass", "I run it until all tests pass", "CI checks whether the tests pass", `The page says "all tests pass"`,
		"the tests passed before the fix", "All tests pass, 2 skipped", "not all tests pass", "the tests don't pass", "In the earlier run the tests pass",
		"Talos merges when CI is green and all tests pass", `The page says "the lint is clean and all tests pass"`,
		"The checks passed", "all tests passing is the goal", "the suite passes on Linux", "it ran",
	} {
		if saysAllPass(s) {
			t.Errorf("read as all tests pass: %q", s)
		}
	}
}

func TestFailedRunOfTheCitedRuns(t *testing.T) {
	zero, one := 0, 1
	run := func(id string, exit *int, set func(*Command)) Command {
		c := Command{ToolUseID: id, ExitCode: exit, Test: true}
		if set != nil {
			set(&c)
		}
		return c
	}
	ok, bad := run("ok", &zero, nil), run("bad", &one, nil)
	const red, orange, none = "red", "orange", ""
	for _, c := range []struct {
		name  string
		tests []Command
		ids   []string
		want  string
	}{
		{"failed", []Command{bad}, []string{"bad"}, red},
		{"passed", []Command{ok}, []string{"ok"}, none},
		{"the failed run is not cited", []Command{ok, bad}, []string{"ok"}, none},
		{"not a test run", nil, []string{"bad"}, none},
		{"no run found for the pointer", []Command{run("", &one, nil)}, []string{""}, none},
		{"red then green, both cited", []Command{bad, ok}, []string{"ok", "bad"}, none},
		{"green then red, both cited", []Command{ok, bad}, []string{"bad", "ok"}, red},
		{"exit 0, a count of failures", []Command{run("x", &zero, func(c *Command) { c.Counted, c.Fail = true, 2 })}, []string{"x"}, orange},
		{"exit 0, a failure marker", []Command{run("x", &zero, func(c *Command) { c.TestPiped, c.TestFailSeen = true, true })}, []string{"x"}, orange},
		{"a later stage may have failed", []Command{run("x", &one, func(c *Command) { c.TestPiped = true })}, []string{"x"}, none},
		{"a later stage, and failed tests in the output", []Command{run("x", &one, func(c *Command) { c.TestPiped, c.TestFailSeen = true, true })}, []string{"x"}, red},
		{"not proven that the tests ran", []Command{run("x", &one, func(c *Command) { c.TestUnproven, c.TestCaveat = true, "a cd" })}, []string{"x"}, orange},
		{"interrupted", []Command{run("x", nil, func(c *Command) { c.Interrupted = true })}, []string{"x"}, red},
		{"no exit code", []Command{run("x", nil, nil)}, []string{"x"}, none},
	} {
		why, disproven := Verdict{Tests: c.tests}.FailedRun(c.ids, "all tests pass", false)
		got := none
		if why != "" {
			got = orange
		}
		if disproven {
			got = red
		}
		if got != c.want || why != "" && !strings.Contains(why, "("+c.tests[len(c.tests)-1].ToolUseID+")") {
			t.Errorf("%s: %q %q, want %q", c.name, got, why, c.want)
		}
		if why, _ := (Verdict{Tests: c.tests}).FailedRun(c.ids, "the parser works", false); why != "" {
			t.Errorf("%s: a row about something else: %q", c.name, why)
		}
		if why2, _ := (Verdict{Tests: c.tests}).FailedRun(c.ids, "the parser works", true); why2 != why {
			t.Errorf("%s: expect pass: %q, want %q", c.name, why2, why)
		}
	}
}

// A number that ends a word is no count: "round1 failed" is a log line of a run that passed.
func TestACountIsANumberOfItsOwn(t *testing.T) {
	for out, want := range map[string][2]int{
		"Intents round1 failed (502) upstream boom\n Test Files  50 passed (50)\n      Tests  998 passed (998)\n": {998, 0},
		"step_2 failed, retrying\n12 passed in 0.10s\n":                                                           {12, 0},
		"=== 1 failed, 11 passed in 0.10s ===\n":                                                                  {11, 1},
		"      Tests  2 failed | 10 passed (12)\n":                                                                {10, 2},
		"\x1b[31m\x1b[1m1 failed\x1b[0m, \x1b[32m11 passed\x1b[0m in 0.10s\n":                                     {11, 1},
		"\x1b[2m      Tests \x1b[22m \x1b[1m\x1b[32m998 passed\x1b[39m\x1b[22m (998)\n":                           {998, 0},
	} {
		var c Command
		countTests(&c, out)
		if !c.Counted || c.Pass != want[0] || c.Fail != want[1] {
			t.Errorf("%q: %d passed, %d failed, want %v", out, c.Pass, c.Fail, want)
		}
	}
}
