// SPDX-License-Identifier: Apache-2.0

package verdict

// lasttest.go — what the Stop needs to know of the last test run and of a sentence, to decide whether an orange sentence
// may be shown instead of sent back (internal/cli/prosesendback.go).

// readTestOutput reads what a test run printed: its counts, and whether it shows a failure. That is kept in the saved
// verdict, because the Stop reads the verdict back from disk, where the parsed output (Command.out) is not.
func readTestOutput(c *Command, out string) {
	countTests(c, out)
	c.TestFailSeen = c.out.testFail
}

// LastTestFailed says whether the last test run in the record failed: its call exited non-zero, whether or not that proves
// the tests are what failed, or its output counted or showed a failure.
func (v Verdict) LastTestFailed() bool {
	if len(v.Tests) == 0 {
		return false
	}
	last := v.Tests[len(v.Tests)-1]
	return runFailed(last) || last.TestFailSeen
}

// SaysTestsPass says whether the sentence says tests pass: judged as such, or set aside for its form (shapes.go) and
// naming tests and a pass ("the new tests failed before the fix and pass now").
func (c Claim) SaysTestsPass() bool {
	if c.Kind == "tests_pass" {
		return true
	}
	pass, _ := outcomeWords(c.Text)
	return pass && mentionsTests(c.Text)
}
