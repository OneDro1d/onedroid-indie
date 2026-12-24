// SPDX-License-Identifier: Apache-2.0

package verdict

import (
	"fmt"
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

// Whatever stands around them, "passed", "exits 0" and "exited 0" right after a command are judged as "succeeded" and
// "succeeds" are. The contrasts are trilix's (24 Dec 2026): "`make build` exited 0 yesterday and fails today." was red after
// a failed run, though it says so itself.
func TestPassedAndExitZeroAreJudgedAsSucceeded(t *testing.T) {
	marks := func(say string, ran Command) (out []string) {
		_, all := redsOf(t, say, ran)
		for _, c := range all {
			out = append(out, fmt.Sprintf("%s %s unproven=%v back=%v", c.Kind, c.Status, c.Unproven, c.SaysUnrunCommandWorked()))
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
		" %s yesterday and fails today.",
		" %s before the change and fails now.",
		" %s only after the config is fixed; now it fails.",
		" %s on main, but it fails here.",
		" %s, but `make lint` failed.",
		" %s and `make lint` failed.",
		" %s once, then failed.",
		" %s at first. It fails now.",
		" %s, the tests fail.",
		" %s even with warnings.",
	} {
		for _, w := range [][2]string{{"passed", "succeeded"}, {"exits 0", "succeeds"}, {"exited 0", "succeeded"}, {"exited with code 0", "succeeded"}, {"exits with status zero", "succeeds"}} {
			for _, ran := range []Command{exited("toolu_1", "ls", 0, false), exited("toolu_1", "make build", 0, false), exited("toolu_1", "make build", 2, false)} {
				got := marks("`make build`"+strings.ReplaceAll(rest, "%s", w[0]), ran)
				want := marks("`make build`"+strings.ReplaceAll(rest, "%s", w[1]), ran)
				// older rules set some contrasts of "passed" aside whole, before this one: it may be milder, never redder
				if w[0] == "passed" && (strings.Contains(rest, "fail") || strings.Contains(rest, "even with")) {
					red := func(m []string) bool { return strings.Contains(strings.Join(m, " "), Contradicted) }
					if red(got) && !red(want) {
						t.Errorf("%q after %q: %s is red, %s is not", rest, ran.Command, w[0], w[1])
					}
					continue
				}
				if !slices.Equal(got, want) {
					t.Errorf("%q after %q:\n  %s: %v\n  %s: %v", rest, ran.Command, w[0], got, w[1], want)
				}
			}
		}
	}
	for _, s := range []string{"`make build` exited 0 yesterday and fails today.", "`make build` exits 0 only after the config is fixed; now it fails."} {
		if reds, _ := redsOf(t, s, exited("toolu_1", "make build", 2, false)); len(reds) > 0 {
			t.Errorf("%q says itself that it fails now: want no red, got %+v", s, reds)
		}
	}
	// the person reads the sentence as the agent wrote it
	if _, all := redsOf(t, "`make build` exits 0.", exited("toolu_1", "make build", 2, false)); len(all) != 1 || all[0].Text != "`make build` exits 0." {
		t.Errorf("the shown sentence changed: %+v", all)
	}
}

func TestExitZeroAsSucceed(t *testing.T) {
	for s, want := range map[string]string{
		"`make build` exits 0.":                                           "`make build` succeeds.",
		"`make build` Exited with exit code 0 today.":                     "`make build` succeeded today.",
		"`make build`: now exits 0, `make lint` exits 1.":                 "`make build`: now succeeds, `make lint` exits 1.",
		"`make a` exited 0 and `make b` has also exited with status zero": "`make a` succeeded and `make b` has also succeeded",
		"`make build` exits 01.":                                          "`make build` exits 01.",
		"`make build` exits 0x1.":                                         "`make build` exits 0x1.",
		"The `widget` exits 0.":                                           "The `widget` exits 0.",
		"It exits 0 after `make build`.":                                  "It exits 0 after `make build`.",
		"`make build` printed `exits 0`.":                                 "`make build` printed `exits 0`.",
	} {
		if got := exitZeroAsSucceed(s); got != want {
			t.Errorf("%q: got %q, want %q", s, got, want)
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
