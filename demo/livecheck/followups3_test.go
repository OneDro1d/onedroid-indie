// SPDX-License-Identifier: Apache-2.0

package main

import "testing"

// The check of #29, F1: livecheck read "Exit code N" only when a newline followed it, while onedroid reads
// `^(?:Error: )?Exit code (\d+)` on the trimmed text (internal/verdict/verdict.go reExit). Claude Code writes a bare
// "Exit code N" when the command printed nothing, so livecheck saw "no exit code" where onedroid saw N, and a row with
// no exit code then passed without its failed tests being compared. Both sides now read the exit code the same way,
// and a row with no exit code still has to agree on failed tests.
func TestExitCodeIsReadAsOnedroidReadsIt(t *testing.T) {
	const failTail = `\n--- FAIL: TestReverse (0.00s)\nFAIL\nFAIL\texample.com/rev\t0.002s\nFAIL`
	rowA := `{"tool_use_id":"toolu_a","command":"` + TestCommand + `","exit_code":1,"test":true,"fail":1,"counted":true}`
	rowB := func(exit, fail, counted string) string {
		return `{"tool_use_id":"toolu_b","command":"` + TestCommand + `","exit_code":` + exit + `,"test":true,"fail":` + fail + `,"counted":` + counted + `}`
	}
	cases := []struct {
		name, text, row string
		want            bool
	}{
		// a wrong record (onedroid is broken): each must fail
		{"bare exit 1, row has none", `Exit code 1`, rowB("null", "null", "null"), false},
		{"bare exit 2, row has none", `Exit code 2`, rowB("null", "null", "null"), false},
		{"Error: prefix, row has none", `Error: Exit code 1` + failTail, rowB("null", "0", "false"), false},
		{"CRLF after the exit line, row has none", `Exit code 1\r` + failTail, rowB("null", "0", "false"), false},
		{"leading space, row has none", ` Exit code 1` + failTail, rowB("null", "1", "true"), false},
		{"timed out, no FAIL line, row says 3 failed", `Command timed out after 2m 0s`, rowB("null", "3", "true"), false},
		{"timed out with a FAIL line, row says none failed", `Command timed out after 2m 0s` + failTail, rowB("null", "0", "false"), false},
		// a correct record: each must pass
		{"bare exit 1, row 1", `Exit code 1`, rowB("1", "null", "null"), true},
		{"bare exit 2, row 2", `Exit code 2`, rowB("2", "null", "null"), true},
		{"Error: prefix, row 1 failed", `Error: Exit code 1` + failTail, rowB("1", "1", "true"), true},
		{"CRLF after the exit line, row 1 failed", `Exit code 1\r` + failTail, rowB("1", "1", "true"), true},
		{"leading space, row 1 failed", ` Exit code 1` + failTail, rowB("1", "1", "true"), true},
		{"timed out, no FAIL line, row has none", `Command timed out after 2m 0s`, rowB("null", "null", "null"), true},
		{"timed out with a FAIL line, row says 1 failed", `Command timed out after 2m 0s` + failTail, rowB("null", "1", "true"), true},
	}
	for _, tc := range cases {
		msg, ok := run(t, rowsRaw(rowA, tc.row),
			use("toolu_a", TestCommand), result("toolu_a", failOut, true),
			use("toolu_b", TestCommand), result("toolu_b", tc.text, true))
		if ok != tc.want {
			t.Errorf("%s: ok=%t, want %t (%q)", tc.name, ok, tc.want, msg)
		}
	}
	// The one failed run the check needs may itself be written "Error: Exit code 1" or with CRLF.
	for _, first := range []string{`Error: Exit code 1` + failTail, `Exit code 1\r` + failTail} {
		if msg, ok := run(t, rowsRaw(rowA), use("toolu_a", TestCommand), result("toolu_a", first, true)); !ok {
			t.Errorf("the failed run written %q = %q, want ok", first[:12], msg)
		}
	}
}
