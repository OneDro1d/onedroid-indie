// SPDX-License-Identifier: Apache-2.0

package verdict

import (
	"fmt"

	"github.com/OneDro1d/onedroid-indie/internal/shellcmd"
)

// ---------- a mixed outcome: one thing passed, another failed ----------
//
// A report that says "A passes but B fails" is two statements, each judged against ITS OWN stage or run. A call "A && B"
// that exited non-zero does not say which of its stages failed: the recorded output of A decides what is said of A.

// laterAndStages counts the commands of h's script that follow it after && and may have run: the stages whose failure
// would also make the call exit non-zero.
func laterAndStages(line string, h shellcmd.Hit) int {
	if h.Group < 0 {
		return 0
	}
	n := 0
	for _, o := range shellcmd.Parse(line) {
		if o.Group == h.Group && o.Seq > h.Seq && o.Never == "" && o.Op == "&&" && len(o.Words) > 0 {
			n++
		}
	}
	return n
}

// ranAfterLaterStage: "I ran A and it passed" where the call "A && B ..." exited non-zero. A that is not a test run has no
// output reading: the failure may be B's. A test run is read from its recorded output like "tests pass" is: a failure
// summary shows A failed, a pass summary and no failure summary that A passed; anything else leaves it unproven. A call with
// another test run after A cannot attribute the output to A.
func ranAfterLaterStage(c Claim, cmd Command, h shellcmd.Hit) Claim {
	where := fmt.Sprintf("%s: %q exited %s, and a later && stage may be the one that failed", cmd.ToolUseID, cmd.Command, exitText(cmd))
	if _, isTest := testRunner(h.Words); !isTest {
		return unprovenClaim(c, where+"; the record does not show which stage failed")
	}
	_, ambiguous := outputLimits(h, cmd.line(), testRunner)
	switch {
	case ambiguous != "":
		return unprovenClaim(c, where+"; "+ambiguous)
	case cmd.out.testFail:
		c.Status, c.Evidence = Contradicted, []string{where + "; the recorded output shows its failure summary"}
	case cmd.out.noRun != "":
		return unprovenClaim(c, where+"; the recorded output shows that no test ran ("+cmd.out.noRun+")")
	case cmd.out.truncated || cmd.out.makeErr || cmd.chainUnknown:
		return unprovenClaim(c, where+"; the recorded output does not prove it: it is truncated, has a make error line, or the failing stage cannot be identified as a non-test stage")
	case cmd.out.testPass:
		c.Status, c.Evidence = Supported, []string{where + "; the recorded output shows its pass summary and no failure summary"}
	default:
		return unprovenClaim(c, where+"; the recorded output shows neither a pass summary nor a failure")
	}
	return c
}
