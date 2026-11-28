// SPDX-License-Identifier: Apache-2.0

package cli

import "testing"

// Claude Code records a command that exits non-zero as a failed tool call: its toolUseResult is a string, not an object
// with stdout, and the result's text starts with its own line "Exit code N" before what the command printed. That text
// is the output Indie keeps and the agent cites. Seen live on the dev witness (26 Nov, scenario IE-02): a failing
// `go test -json ./...` run went to judge.supports for 11 credits instead of tests.pass, because the witness's go test
// -json reader refuses a log with any line that is not JSON. A failing test run is where tests.pass matters most.
// Indie drops exactly that first line before reading the log, and sends what the runner printed.
func TestRemoteAFailedRunsExitLineIsNotPartOfTheTestLog(t *testing.T) {
	log := goJSON(map[string]bool{"TestEmpty": true}, "TestReverse", "TestEmpty")
	shown := "Exit code 1\n" + log // the result's text, as Claude Code writes it for a failed call
	f := &rcFake{reply: func(c rcCall) rcReply {
		return rcTestsAnswer("NOT_SUPPORTED", "tests-failed", "tests-failed", []string{"example.com/rev.TestEmpty"})
	}}
	call := auditCall{id: "toolu_x1", cmd: rcGoCmd, out: log, fail: true, result: "Error: Exit code 1\n" + log}
	dir, tp, _ := rcStart(t, f, []auditCall{call}, "show")
	stopWith(t, dir, tp, block(expectRow("C-001", "the test suite passes", "pass", rcGoCmd, shown)))
	calls := f.claimCalls()
	if len(calls) != 1 || calls[0].Method != "tests.pass" {
		t.Fatalf("calls: %+v, want one tests.pass", calls)
	}
	if len(calls[0].Evidence) != 1 || string(calls[0].Evidence[0].Bytes) != log {
		t.Fatalf("sent %q, want the runner's output without Claude Code's exit line", calls[0].Evidence[0].Bytes)
	}
}

// Only Claude Code's own first line goes: an "Exit code" line anywhere else, or a first line that only looks like it,
// stays, and such a log is not one tests.pass reads, so the row falls back to judge.supports.
func TestRemoteOnlyTheLeadingExitLineIsDropped(t *testing.T) {
	log := goJSON(nil, "TestReverse")
	for _, shown := range []string{
		log + "Exit code 1\n",
		"Exit code one\n" + log,
		"exit code 1\n" + log,
		"Exit code 1 and more\n" + log,
	} {
		f := &rcFake{reply: rcSupported}
		call := auditCall{id: "toolu_x2", cmd: rcGoCmd, out: shown, fail: true, content: shown, result: "Error: " + shown}
		dir, tp, _ := rcStart(t, f, []auditCall{call}, "show")
		stopWith(t, dir, tp, block(expectRow("C-001", "the test suite passes", "pass", rcGoCmd, shown)))
		if calls := f.claimCalls(); len(calls) != 1 || calls[0].Method != "judge.supports" {
			t.Errorf("%q: calls %+v, want one judge.supports", shown[:20], calls)
		}
	}
}
