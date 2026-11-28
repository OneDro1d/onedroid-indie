// SPDX-License-Identifier: Apache-2.0

package main

import "testing"

// Round 2 of the check of #29: where livecheck still read a run differently from onedroid (internal/verdict/verdict.go
// reExit, contentText, reGoFail, countTests), a correct record failed or a wrong one passed. Each row's failed tests are
// now compared with the FAIL lines its output shows, as onedroid counts them, whatever its exit code; an exit number
// too big for an int reads as onedroid reads it; text blocks are joined with a newline; and the row's "counted" counts.
func TestEveryRowIsReadAsOnedroidReadsIt(t *testing.T) {
	const failTail = `\n--- FAIL: TestReverse (0.00s)\nFAIL\nFAIL\texample.com/rev\t0.002s\nFAIL`
	rowA := `{"tool_use_id":"toolu_a","command":"` + TestCommand + `","exit_code":1,"test":true,"fail":1,"counted":true}`
	rowB := func(exit, fail, counted string) string {
		return `{"tool_use_id":"toolu_b","command":"` + TestCommand + `","exit_code":` + exit + `,"test":true,"fail":` + fail + `,"counted":` + counted + `}`
	}
	list := func(isErr string, texts ...string) string {
		c := ""
		for i, s := range texts {
			if i > 0 {
				c += ","
			}
			c += `{"type":"text","text":"` + s + `"}`
		}
		return `{"type":"user","message":{"role":"user","content":[{"type":"tool_result","content":[` + c + `],"is_error":` + isErr + `,"tool_use_id":"toolu_b"}]}}`
	}
	cases := []struct {
		name, res, row string
		want           bool
	}{
		// N1: a result that is not an error but starts "Exit code 1" with a FAIL line: onedroid reads exit 1, 1 failed
		{"non-error exit 1 with a FAIL line, onedroid's row", result("toolu_b", `Exit code 1`+failTail, false), rowB("1", "1", "true"), true},
		{"non-error exit 1 with a FAIL line, the failed test dropped", result("toolu_b", `Exit code 1`+failTail, false), rowB("1", "0", "false"), false},
		// P2 of round 2: an exit code other than 1 with a FAIL line
		{"exit 2 with a FAIL line, onedroid's row", result("toolu_b", `Exit code 2`+failTail, true), rowB("2", "1", "true"), true},
		{"exit 2 with a FAIL line, the failed test dropped", result("toolu_b", `Exit code 2`+failTail, true), rowB("2", "0", "false"), false},
		// N2: an exit number too big for an int: onedroid's Atoi gives the largest int
		{"exit number past int64, row has none", result("toolu_b", `Exit code 99999999999999999999`, true), rowB("null", "null", "null"), false},
		{"exit number past int64, onedroid's row", result("toolu_b", `Exit code 99999999999999999999`, true), rowB("9223372036854775807", "null", "null"), true},
		// N3: text blocks joined with a newline, as onedroid joins them
		{"two text blocks, onedroid's row", list("true", `Exit code 1`, `--- FAIL: TestReverse (0.00s)\nFAIL`), rowB("1", "1", "true"), true},
		{"two text blocks, the failed test dropped", list("true", `Exit code 1`, `--- FAIL: TestReverse (0.00s)\nFAIL`), rowB("1", "0", "false"), false},
		// N3: any "--- FAIL: " line counts, as onedroid counts it (a benchmark in a timed-out run)
		{"timed out with a Benchmark FAIL line, onedroid's row", result("toolu_b", `Command timed out after 2m 0s\n--- FAIL: BenchmarkReverse`, true), rowB("null", "1", "true"), true},
		{"timed out with a Benchmark FAIL line, the failed test dropped", result("toolu_b", `Command timed out after 2m 0s\n--- FAIL: BenchmarkReverse`, true), rowB("null", "0", "false"), false},
		// N4: a row whose tests were not counted says no failed test
		{"exit 1 with a FAIL line, a row not counted", result("toolu_b", `Exit code 1`+failTail, true), rowB("1", "1", "false"), false},
	}
	for _, tc := range cases {
		msg, ok := run(t, rowsRaw(rowA, tc.row),
			use("toolu_a", TestCommand), result("toolu_a", failOut, true),
			use("toolu_b", TestCommand), tc.res)
		if ok != tc.want {
			t.Errorf("%s: ok=%t, want %t (%q)", tc.name, ok, tc.want, msg)
		}
	}
}
