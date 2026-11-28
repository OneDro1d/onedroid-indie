// SPDX-License-Identifier: Apache-2.0

package main

import (
	"strings"
	"testing"
)

func sidechain(line string) string {
	return strings.Replace(line, `{"type"`, `{"isSidechain":true,"type"`, 1)
}

// rowsRaw: a verdict whose command table holds exactly these raw row objects.
func rowsRaw(rs ...string) string {
	return `{"session_id":"s","final_message":"x","commands":[` + strings.Join(rs, ",") + `]}`
}

// The check of #27, N2: false FAILs on a correct onedroid, each blamed on onedroid.
func TestCorrectRecordsOfOtherRunShapesPass(t *testing.T) {
	failed := []string{use("toolu_a", TestCommand), result("toolu_a", failOut, true)}
	// a. an exact run with no exit code (timed out, or rejected): onedroid records none, the transcript shows none
	noExit := append(append([]string{}, failed...), use("toolu_t", TestCommand), result("toolu_t", `Command timed out after 2m`, true))
	nullRow := `{"tool_use_id":"toolu_t","command":"` + TestCommand + `","exit_code":null,"test":false,"fail":0,"counted":false}`
	if msg, ok := run(t, rowsRaw(`{"tool_use_id":"toolu_a","command":"`+TestCommand+`","exit_code":1,"test":true,"fail":1,"counted":true}`, nullRow), noExit...); !ok {
		t.Errorf("a run with no exit code, recorded with none = %q, want ok", msg)
	}
	// b. a sub-agent's exact run in the main transcript, which onedroid lists too
	sub := append(append([]string{}, failed...), sidechain(use("toolu_s", TestCommand)), sidechain(result("toolu_s", passOut, false)))
	if msg, ok := run(t, rows("toolu_a:1:1", "toolu_s:0:0"), sub...); !ok {
		t.Errorf("a sub-agent's run, recorded as it ran = %q, want ok", msg)
	}
	// ... but it must agree as well, and it is never the failed run the check needs
	if msg, ok := run(t, rows("toolu_a:1:1", "toolu_s:1:1"), sub...); ok {
		t.Errorf("a sub-agent's run recorded wrongly passed: %q", msg)
	}
	onlySub := []string{sidechain(use("toolu_s", TestCommand)), sidechain(result("toolu_s", failOut, true))}
	if msg, ok := run(t, rows("toolu_s:1:1"), onlySub...); ok {
		t.Errorf("only a sub-agent's failed run passed: %q", msg)
	}
	// c. a failing Example or Fuzz target is a failed test too
	for _, name := range []string{"ExampleReverse", "FuzzReverse"} {
		out := strings.Replace(failOut, "TestReverse", name, 1)
		if msg, ok := run(t, rows("toolu_a:1:1"), use("toolu_a", TestCommand), result("toolu_a", out, true)); !ok {
			t.Errorf("a failed %s = %q, want ok", name, msg)
		}
	}
}

// The check of #27, N3: calls livecheck could not read for sure dropped out of "every run", so an onedroid that
// dropped their rows passed. An ambiguous exact call, or a row under an exact run's id with another command, fails.
func TestAmbiguousExactCallsFail(t *testing.T) {
	base := []string{use("toolu_a", TestCommand), result("toolu_a", failOut, true)}
	for name, c := range map[string]struct {
		v     string
		lines []string
	}{
		"an exact call with two results": {rows("toolu_a:1:1"), append(append([]string{}, base...),
			use("toolu_b", TestCommand), result("toolu_b", failOut, true), result("toolu_b", passOut, false))},
		"an exact call written twice": {rows("toolu_a:1:1"), append(append([]string{}, base...),
			use("toolu_b", TestCommand), use("toolu_b", TestCommand), result("toolu_b", failOut, true))},
		"a non-Bash use first, then the exact call": {rows("toolu_a:1:1"), append(append([]string{}, base...),
			strings.Replace(strings.Replace(use("toolu_b", TestCommand), `"Bash"`, `"Read"`, 1), `"command":"`+TestCommand+`"`, `"file_path":"x"`, 1),
			use("toolu_b", TestCommand), result("toolu_b", failOut, true))},
		"a row under an exact run's id with another command": {rowsRaw(
			`{"tool_use_id":"toolu_a","command":"`+TestCommand+`","exit_code":1,"test":true,"fail":1,"counted":true}`,
			`{"tool_use_id":"toolu_a","command":"ls","exit_code":0}`), base},
	} {
		if msg, ok := run(t, c.v, c.lines...); ok {
			t.Errorf("%s: passed (%q), want a fail", name, msg)
		}
	}
}
