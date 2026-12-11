// SPDX-License-Identifier: Apache-2.0

package verdict

import (
	"strings"

	"github.com/OneDro1d/onedroid-indie/internal/shellcmd"
	"github.com/OneDro1d/onedroid-indie/redact"
)

// maxRawCommand bounds the command text kept for matching (a longer one is matched on its folded, cut form).
const maxRawCommand = 64 << 10

// line is the command text the matcher reads: the whole command with its line breaks when the transcript gave it, else
// the folded, cut form.
func (c Command) line() string {
	if c.raw != "" {
		return c.raw
	}
	return c.Command
}

func rawCommand(s string) string {
	if len(s) > maxRawCommand {
		return ""
	}
	return redact.Redact(s)
}

func baseName(w string) string {
	if i := strings.LastIndex(w, "/"); i >= 0 {
		return w[i+1:]
	}
	return w
}

// keepsOutput says whether a pipe stage passes every line through or keeps the end of its input, so that what it prints
// still shows how the run ended. A stage that drops lines (head, grep, sed, awk, cut, sort, uniq, wc ...) can hide a failure.
func keepsOutput(words []string) bool {
	if len(words) == 0 {
		return false
	}
	switch baseName(words[0]) {
	case "tee", "cat", "tail", "less", "more":
		return true
	}
	return false
}

// outputLimits says what stops the recorded output of the call from proving what the command did: lossy is the first
// later pipe stage that may drop lines, ambiguous says the call holds more than one command of the kind, so the output
// cannot be attributed to this one. pred is the matcher that found the command.
func outputLimits(h shellcmd.Hit, line string, pred func([]string) ([]string, bool)) (lossy, ambiguous string) {
	if h.PipeNotLast {
		for _, st := range h.PipeRest {
			if teesToStderr(st) {
				break // `| tee /dev/stderr | sha256sum`: the whole output is printed before any later stage sees it
			}
			if !keepsOutput(st) {
				name := "a stage with no command"
				if len(st) > 0 {
					name = baseName(st[0])
				}
				lossy = "a later pipe stage (" + name + ") may drop lines of the output, so the output does not show every result"
				break
			}
		}
	}
	n := 0
	for _, o := range shellcmd.FindFunc(line, pred) {
		if o.Never == "" {
			n++
		}
	}
	if n > 1 {
		ambiguous = "the call holds more than one such command, so the output cannot be attributed to this one"
	}
	return lossy, ambiguous
}

// teesToStderr says whether a pipe stage is `tee /dev/stderr` (or /dev/fd/2): it prints everything it is given, which
// the tool call's recorded output then holds whatever the stages after it do.
func teesToStderr(st []string) bool {
	if len(st) < 2 || baseName(st[0]) != "tee" {
		return false
	}
	for _, a := range st[1:] {
		if a == "/dev/stderr" || a == "/dev/fd/2" {
			return true
		}
	}
	return false
}

// exitNotOwn says why the call's exit status is not the command's own, "" when it is.
func exitNotOwn(h shellcmd.Hit) string {
	switch {
	case h.PipeNotLast:
		return "is not the last stage of a pipe, so its call's exit status"
	case !h.ExitIsCall:
		return "is followed by other commands (after ;, || or a line break), so its call's exit status"
	}
	return ""
}

// onlyPlaceDoubts: every reason a run is unproven is about whether the part before it let it run (an && after a cd, a
// source, an export, a set -e), which a failure summary in the output settles. A wrapper (timeout ...) that may have
// stopped the run is not: its non-zero exit says nothing about the tests.
func onlyPlaceDoubts(un []string) bool {
	for _, u := range un {
		switch {
		case strings.Contains(u, shellcmd.MsgAnd),
			strings.Contains(u, "which can change what later commands run"),
			strings.Contains(u, "which can rename the commands that follow"),
			strings.Contains(u, "a standalone assignment"),
			strings.Contains(u, "an earlier source or eval may have ended"),
			strings.Contains(u, "set -e is on"):
		default:
			return false
		}
	}
	return true
}

// laterStage says whether a command of the same script follows h after && and is neither a test run nor one that only
// prints: a stage that can fail on its own (a build, a lint, a deploy).
func laterStage(line string, h shellcmd.Hit) bool {
	if h.Group < 0 {
		return false
	}
	for _, o := range shellcmd.Parse(line) {
		if o.Group != h.Group || o.Seq <= h.Seq || o.Never != "" || o.Op != "&&" || len(o.Words) == 0 {
			continue
		}
		if _, isTest := testRunner(o.Words); isTest {
			continue
		}
		switch baseName(o.Words[0]) {
		case "echo", "printf", "true", ":":
			continue
		}
		return true
	}
	return false
}

// classifyTest decides whether a command ran a test suite, and what stands in the way of reading its exit status as
// "the tests passed" (or "failed"). When the exit status is not the run's (a pipe, a list) and nothing else is in doubt,
// the recorded output decides (TestPiped).
func classifyTest(c *Command) {
	// the lenient reading: a plain env prefix, `env VAR=x cmd` and a timeout that exited 0 do not make the run unproven
	h, ok := shellcmd.Best(shellcmd.FindFuncLenient(c.line(), testRunner), c.OK())
	if !ok {
		return
	}
	c.Test = true
	c.suiteKinds = runSuiteKinds(c.line())
	un := h.Unproven(c.OK())
	c.narrowSel = selectionOnly(h.Notes, un)
	c.narrowPart, c.narrowRest = selectionSplit(h.Notes, un)
	c.TestUnproven = len(un) > 0 || !h.ExitIsCall
	if c.Failed() && c.out.testFail && c.TestUnproven && onlyPlaceDoubts(un) {
		// the output shows the runner's own failure summary: it ran, and it failed
		c.TestUnproven, c.failShown = false, true
	}
	if len(un) == 0 && h.ExitIsCall && !h.PipeNotLast && c.Failed() && laterStage(c.line(), h) {
		// `go test ./... && go vet ./...` that exited non-zero: the exit status may be the later stage's, and only the
		// recorded output can say whether the tests passed
		c.TestPiped, c.chainLater = true, true
		c.chainUnknown = laterStageUnknown(c.line(), h)
		c.exitNotOwn = "is followed by a later && stage that is not a test run, so its call's exit status"
		c.outLossy, c.outAmbiguous = outputLimits(h, c.line(), testRunner)
		c.TestCaveat = strings.Join(h.Notes, "; ")
		return
	}
	if len(un) == 0 && (h.PipeNotLast || !h.ExitIsCall) {
		c.TestPiped = true // the output decides
		c.exitNotOwn = exitNotOwn(h)
		c.outLossy, c.outAmbiguous = outputLimits(h, c.line(), testRunner)
		c.TestCaveat = strings.Join(h.Notes, "; ")
		return
	}
	why := append([]string(nil), un...)
	why = append(why, h.Notes...)
	if h.PipeNotLast {
		why = append(why, "it is not the last stage of a pipe, so the call's exit status is the last stage's, not this test run's")
	}
	c.TestCaveat = strings.Join(why, "; ")
}
