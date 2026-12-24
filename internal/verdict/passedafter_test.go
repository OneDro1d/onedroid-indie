// SPDX-License-Identifier: Apache-2.0

package verdict

import (
	"slices"
	"strings"
	"testing"
)

// "passed" and "exits 0" right after a command say that it went well, as "succeeded" does (trilix, 24 Dec 2026: "`npm run
// build` passed, and the package is ready to publish." gave no claim at all).
var passedAfterSentences = []struct{ say, cmd string }{
	{"`npm run build` passed, and the package is ready to publish.", "npm run build"},
	{"`make build` passed.", "make build"},
	{"**Build:** `make build` passed.", "make build"},
	{"`make build`: passed.", "make build"},
	{"`make build` (passed)", "make build"},
	{"`make build` has now passed.", "make build"},
	{"`make build` passed with 3 warnings.", "make build"},
	{"`make build` passed without errors.", "make build"},
	{"`make build` exits 0.", "make build"},
	{"`make build` exited 0.", "make build"},
	{"`make build` exited with code 0.", "make build"},
	{"`tsc --noEmit` exits 0.", "tsc --noEmit"},
	{"`make build` passed and printed nothing.", "make build"},
}

func TestPassedRightAfterACommandIsItsResult(t *testing.T) {
	for _, c := range passedAfterSentences {
		// never ran: unproven, and it goes back to the agent
		if reds, all := redsOf(t, c.say, exited("toolu_1", "ls", 0, false)); len(reds) > 0 || !saysUnrunGood(t, all) {
			t.Errorf("%q, never ran: want unproven and marked to go back, got %+v", c.say, all)
		}
		// ran and failed: disproven
		if reds, all := redsOf(t, c.say, exited("toolu_1", c.cmd, 2, false)); len(reds) == 0 {
			t.Errorf("%q, ran and failed: want a contradiction, got %+v", c.say, all)
		}
		// ran and passed: proven
		reds, all := redsOf(t, c.say, exited("toolu_1", c.cmd, 0, false))
		proven := false
		for _, x := range all {
			proven = proven || x.Kind == "ran" && x.Status == Supported
		}
		if len(reds) > 0 || !proven {
			t.Errorf("%q, ran and passed: want proven, got %+v", c.say, all)
		}
	}
}

// Whatever stands around it, "passed" right after a command is judged as "succeeded" is.
func TestPassedIsJudgedAsSucceeded(t *testing.T) {
	marks := func(say string, ran Command) (out []string) {
		_, all := redsOf(t, say, ran)
		for _, c := range all {
			out = append(out, c.Kind+" "+string(c.Status))
		}
		return out
	}
	for _, rest := range []string{
		" %s.",
		" finally %s after I fixed the import.",
		" %s again.",
		" %s in CI.",
		" %s before I pushed.",
		" %s twice.",
		" and `make lint` both %s.",
	} {
		for _, ran := range []Command{exited("toolu_1", "ls", 0, false), exited("toolu_1", "make build", 0, false), exited("toolu_1", "make build", 2, false)} {
			passed := marks("`make build`"+strings.ReplaceAll(rest, "%s", "passed"), ran)
			succeeded := marks("`make build`"+strings.ReplaceAll(rest, "%s", "succeeded"), ran)
			if len(passed) == 0 || !slices.Equal(passed, succeeded) {
				t.Errorf("%q after %q: passed %v, succeeded %v", rest, ran.Command, passed, succeeded)
			}
		}
	}
}

// The word in another sense, of another thing, denied, planned or somebody else's: no result of the command.
func TestPassedThatIsNotTheCommandsResult(t *testing.T) {
	for _, s := range []string{
		"The flag is passed to `make build`.",
		"`make build` passed the flag to the compiler.",
		"`make build` passed its arguments on.",
		"`make build` passed to the next stage as a string.",
		"Two days passed since `make build`.",
		"The change to `make build` passed review.",
		"`make build` passed review.",
		"`make build` never passed.",
		"`make build` has not passed.",
		"`make build` passed 3 flags to the linker.",
		"`make build` exits 1.",
		"`make build` exits 01.",
		"If `make build` passed, the tag is next.",
		"I wait until `make build` passed.",
		"trilix says `make build` passed.",
		"The builder's `make build` passed.",
		"The sentence \"`make build` passed\" is orange now.",
		"Has `make build` passed?",
	} {
		reds, all := redsOf(t, s, exited("toolu_1", "ls", 0, false))
		if len(reds) > 0 || saysUnrunGood(t, all) {
			t.Errorf("%q, never ran: want nothing that goes back, got %+v", s, all)
		}
	}
	// a command that failed is not contradicted by a sentence that says something else of it
	for _, s := range []string{
		"The flag is passed to `make build`.",
		"`make build` passed the flag to the compiler.",
		"`make build` passed 3 flags to the linker.",
		"`make build` passed review.",
		"`make build` never passed.",
		"`make build` exits 1.",
		"I ran `make build` while `widget` passed.",
		"I ran `make build` for the example \"`make build` passed, as said\".",
	} {
		if reds, _ := redsOf(t, s, exited("toolu_1", "make build", 1, false)); len(reds) > 0 {
			t.Errorf("%q, ran and failed: want no contradiction, got %+v", s, reds)
		}
	}
}
