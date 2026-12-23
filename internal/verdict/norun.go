// SPDX-License-Identifier: Apache-2.0

package verdict

import (
	"strings"

	"github.com/OneDro1d/onedroid-indie/internal/shellcmd"
)

// norun.go — commands that look like a test run and exit 0 without having run a test.

// jestNoRun: jest prints its settings or empties its cache, and stops. yargs takes both spellings.
var jestNoRun = []string{"--showConfig", "--show-config", "--clearCache", "--clear-cache"}

// ifPresentCaveat: npm and pnpm exit 0 with --if-present when package.json has no such script.
const ifPresentCaveat = "it ran with --if-present, which also succeeds when there is no test script, and its output shows no test result"

// scriptIfPresent: a package manager runs the test script with its own --if-present (after `--` it is the script's word).
func scriptIfPresent(words []string) ([]string, bool) {
	if len(words) == 0 || !scriptRunner[baseName(words[0])] {
		return nil, false
	}
	own, _ := splitDashDash(words)
	_, isTest := testRunner(words)
	return nil, isTest && hasAny(own, "--if-present")
}

// withoutScript notes a pass that may be the pass of a script that is not there. A result in the output shows that it is.
func withoutScript(c *Command) *Command {
	if !c.OK() || c.out.testPass || c.out.testFail || len(shellcmd.FindFuncLenient(c.line(), scriptIfPresent)) == 0 {
		return c
	}
	if c.TestCaveat != "" {
		c.TestCaveat += "; "
	}
	c.TestCaveat += ifPresentCaveat
	c.out.mayBeNoRun = true
	c.narrowSel, c.narrowPart, c.narrowRest = nil, nil, nil // naming the part that was selected does not prove it either
	return c
}

// lastRunFor is the test run the sentence s is read against: the last one. But for a sentence about the whole suite, a run that
// may have run nothing (withoutScript) does not take the place of a run before it that failed. When the code changed after that
// failure the last run stays: it may be the pass that followed the fix, and nothing shows whether it was.
func lastRunFor(v Verdict, s, scope string) Command {
	last := v.Tests[len(v.Tests)-1]
	if scope != "" || len(suiteKindsIn(s)) > 0 {
		return last
	}
	for i := len(v.Tests) - 1; i >= 0; i-- {
		t := v.Tests[i]
		if t.out.mayBeNoRun {
			continue
		}
		if t.TestStale == "" && readPass(Claim{}, t, "", nil).Status == Contradicted {
			return t
		}
		break
	}
	return last
}

// interpreterWords counts the words of a python command up to the module: what follows a script, the code of `-c` or `-` is theirs.
func interpreterWords(words []string) int {
	for i := 1; i < len(words); i++ {
		switch w := words[i]; {
		case w == "-m":
			return len(words)
		case w == "-W" || w == "-X" || w == "--check-hash-based-pycs":
			i++ // its value
		case w == "-" || !strings.HasPrefix(w, "-"):
			return 0
		}
	}
	return 0
}
