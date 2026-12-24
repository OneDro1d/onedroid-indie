// SPDX-License-Identifier: Apache-2.0

package verdict

import (
	"fmt"
	"regexp"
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
	c.out.noScript = ranNoScript(c)
	c.narrowSel, c.narrowPart, c.narrowRest = nil, nil, nil // naming the part that was selected does not prove it either
	return c
}

// noOutputText is what Claude Code records for a call that printed nothing.
const noOutputText = "(Bash completed with no output)"

// reBareIfPresent: npm or pnpm runs the test script, alone on the line or after a cd, with no word that could keep its header
// away (-s, --loglevel, --reporter), send it elsewhere (> file, a pipe) or that is not known here.
var reBareIfPresent = regexp.MustCompile(`^\s*(?:cd [\w./@-]+ && )?p?npm(?: (?:run|run-script|test|--if-present|2>&1))+\s*$`)

// ranNoScript: npm and pnpm print a header with the script's name when there is a script, also a quiet one. So a pass with
// --if-present that printed nothing at all had no script to run. An .npmrc with loglevel=silent hides the header too: not seen.
func ranNoScript(c *Command) bool {
	out := strings.TrimSpace(c.output)
	return (out == "" || out == noOutputText) && reBareIfPresent.MatchString(c.line())
}

// lastRunFor is the test run the sentence s is read against: the last one. But for a sentence about the whole suite, a run that
// ran no script does not take the place of a run before it that failed. When the code changed after that failure the last run
// stays. note, when not "", says why it is not the last one (see notLast).
func lastRunFor(v Verdict, s, scope string) (run Command, note string) {
	last := v.Tests[len(v.Tests)-1]
	if scope != "" || len(suiteKindsIn(s)) > 0 {
		return last, ""
	}
	for i := len(v.Tests) - 1; i >= 0; i-- {
		t := v.Tests[i]
		if t.out.noScript {
			continue
		}
		if i < len(v.Tests)-1 && t.TestStale == "" && readPass(Claim{}, t, "", nil).Status == Contradicted {
			return t, fmt.Sprintf("; no later run shows a test: the last one (%s) ran with --if-present, exited 0 and printed nothing, as when there is no test script", last.ToolUseID)
		}
		break
	}
	return last, ""
}

// passOfLast reads the run that lastRunFor gives as evidence that the tests passed.
func passOfLast(c Claim, v Verdict, scope string) Claim {
	run, note := lastRunFor(v, c.Text, scope)
	return notLast(passOfRun(c, run, scope), note)
}

// notLast words the reason of a claim that was read against an earlier run than the last one.
func notLast(c Claim, note string) Claim {
	if note != "" && len(c.Evidence) > 0 {
		c.Evidence[0] = strings.Replace(c.Evidence[0], "the last test run (", "the test run (", 1) + note
	}
	return c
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
