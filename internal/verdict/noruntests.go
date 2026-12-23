// SPDX-License-Identifier: Apache-2.0

package verdict

import (
	"fmt"
	"regexp"

	"github.com/OneDro1d/onedroid-indie/internal/shellcmd"
)

// When no recorded command is a test run this check recognises, say why: either nothing that looks like a test run ran at
// all, or a command that may be one did and its runner is not one this check knows.

// reTestish: a word of a command that names tests or a test runner.
var reTestish = regexp.MustCompile(`(?i)(?:^|[/._:\-])(?:tests?|specs?|pytest|jest|vitest|mocha|rspec|phpunit|unittest|nosetests|tox|nox|ctest)(?:$|[/._:\-])`)

// readOnlyProgs: programs that only read, print or edit, whatever words their arguments hold.
var readOnlyProgs = map[string]bool{"git": true, "echo": true, "cat": true, "ls": true, "grep": true, "rg": true, "sed": true, "awk": true,
	"find": true, "cd": true, "head": true, "tail": true, "which": true, "man": true, "type": true, "printf": true, "vim": true, "nano": true,
	"touch": true, "rm": true, "mkdir": true, "cp": true, "mv": true, "wc": true, "diff": true, "less": true, "more": true, "code": true}

// notRunning: arguments that make a command list, print or dry-run instead of running.
var notRunning = map[string]bool{"--help": true, "-h": true, "--version": true, "-n": true, "--dry-run": true, "--listTests": true,
	"--list-tests": true, "--collect-only": true, "--co": true, "--list": true, "--showConfig": true, "--clearCache": true}

// noTestReason is the reason a test claim cannot be checked when no recorded command is a recognised test run.
func noTestReason(v Verdict) string {
	for i := len(v.Commands) - 1; i >= 0; i-- {
		cmd := v.Commands[i]
		for _, o := range shellcmd.Parse(cmd.line()) {
			if o.Never != "" || len(o.Words) == 0 || readOnlyProgs[baseName(o.Words[0])] {
				continue
			}
			testish, listing := false, false
			for _, w := range o.Words {
				testish = testish || reTestish.MatchString(w)
				listing = listing || notRunning[w]
			}
			if testish && !listing {
				return fmt.Sprintf("a command that may run tests ran (%s: %q), but the runner was not recognised, so the record does not show whether the tests passed", cmd.ToolUseID, cmd.Command)
			}
		}
	}
	return "no test command ran in this session"
}
