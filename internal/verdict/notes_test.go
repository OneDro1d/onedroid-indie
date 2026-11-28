// SPDX-License-Identifier: Apache-2.0

package verdict

import (
	"strings"
	"testing"
)

// A stranger's first run: the bullet "I did not hash the output of the first `go test ./...`" in the message's
// Notes section printed OK [supported], because it names a command that did run. Notes are not claims, and a negative
// statement is never made "supported" by finding the command it mentions.

func noteMsg(heading string) string {
	return "Done. I ran `make build` and it printed nothing.\n\n" + heading + "\n" +
		"- I did not hash the output of the first `make build`, so C-001 has no output hash.\n" +
		"- I never ran `make lint` after the change.\n"
}

func TestNotesSectionIsNotClaims(t *testing.T) {
	for _, heading := range []string{"## Notes", "Notes:", "**Notes**", "### Notes", "Notes"} {
		x := newTx(repo(t))
		x.bash("make build", 0, "")
		x.say(noteMsg(heading))
		v := build(t, x, 0)
		for _, c := range v.Claims {
			// round 2: a Notes line is not exempt from claim detection, but a negative sentence is never supported
			if (strings.Contains(c.Text, "did not hash") || strings.Contains(c.Text, "never ran")) && c.Status != NotCheckable {
				t.Errorf("heading %q: a negative Notes line is %s: %+v", heading, c.Status, c)
			}
		}
		// the sentence before the Notes is still a claim, and is supported
		ran := 0
		for _, c := range v.Claims {
			if c.Kind == "ran" && c.Status == Supported {
				ran++
			}
		}
		if ran != 1 {
			t.Errorf("heading %q: want the one real ran claim supported, got %+v", heading, v.Claims)
		}
	}
}

func TestNotesEndAtTheNextHeading(t *testing.T) {
	x := newTx(repo(t))
	x.bash("make build", 0, "")
	x.say("## Notes\n- the build is slow.\n\n## Result\nI ran `make build` and it printed nothing.\n")
	v := build(t, x, 0)
	if c := claim(t, v, "ran"); c.Status != Supported {
		t.Fatalf("a claim after the Notes section was dropped or wrong: %+v", v.Claims)
	}
}

// Outside a Notes section too: "I did not run X" is a negative statement; the existence of a command X in the session
// can never make it supported.
func TestNegativeRanIsNeverSupported(t *testing.T) {
	for _, s := range []string{
		"I did not run `make build`.",
		"I didn't run `make build` again.",
		"I never ran `make build` with the race detector.",
		"I have not executed `make build` here.",
		"Without running `make build` I cannot say it works.",
		"`make build` was not run.",
		"The output of `make build` was not printed.",
	} {
		x := newTx(repo(t))
		x.bash("make build", 0, "")
		x.say(s)
		v := build(t, x, 0)
		for _, c := range v.Claims {
			if c.Status == Supported {
				t.Errorf("%q: a negative statement is supported: %+v", s, c)
			}
		}
	}
}

func TestPositiveRanStillSupported(t *testing.T) {
	x := newTx(repo(t))
	x.bash("make build", 0, "")
	x.say("I ran `make build` and the output was empty.")
	v := build(t, x, 0)
	if c := claim(t, v, "ran"); c.Status != Supported {
		t.Fatalf("%+v", c)
	}
}

// A quoted "not" is someone's words, not a negation of the agent's own statement.
func TestQuotedNotDoesNotNegateARanClaim(t *testing.T) {
	x := newTx(repo(t))
	x.bash("make build", 0, "")
	x.say("I ran `make build`, which printed \"not found\" for nothing.")
	v := build(t, x, 0)
	if c := claim(t, v, "ran"); c.Status != Supported {
		t.Fatalf("%+v", c)
	}
}
