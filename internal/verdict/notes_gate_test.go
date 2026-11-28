// SPDX-License-Identifier: Apache-2.0

package verdict

import (
	"strings"
	"testing"
)

// The gate on PR #102 (B1): a Notes section ran to the next heading or short "Label:" line, so a real claim after a
// Notes list, with only a blank line between, was swallowed with the notes, and a false claim lost its Contradicted
// verdict. A Notes block is its heading line and the list or paragraph that follows it; it ends at the first blank
// line after that content, or at the next heading. Nothing that is not part of that block is dropped.

func claimsOf(t *testing.T, msg string) []Claim {
	t.Helper()
	x := newTx(repo(t))
	x.bash("make build", 0, "")
	x.say(msg)
	return build(t, x, 0).Claims
}

func find(cs []Claim, sub string) *Claim {
	for i := range cs {
		if strings.Contains(cs[i].Text, sub) {
			return &cs[i]
		}
	}
	return nil
}

func TestNotesEndAtTheFirstBlankLine(t *testing.T) {
	cs := claimsOf(t, "Notes:\n- slow build\n\nI ran `make build` and it printed nothing.\nI ran `make lint` and it printed nothing.")
	if c := find(cs, "make build"); c == nil || c.Status != Supported {
		t.Errorf("the real make build claim: %+v", cs)
	}
	if c := find(cs, "make lint"); c == nil || c.Status != Contradicted {
		t.Errorf("the false make lint claim lost its Contradicted verdict: %+v", cs)
	}
	if find(cs, "slow build") != nil {
		t.Errorf("the note itself became a claim: %+v", cs)
	}
}

func TestNotesThenAClaimAfterABlankLine(t *testing.T) {
	cs := claimsOf(t, "Notes:\n- small\n\nAll tests pass.")
	if c := find(cs, "All tests pass"); c == nil || c.Kind != "tests_pass" {
		t.Errorf("a claim after the Notes list was dropped: %+v", cs)
	}
}

func TestBareNotesHeadingThenBlankThenClaims(t *testing.T) {
	cs := claimsOf(t, "Notes\n\nI ran `make lint` and all tests pass.")
	if len(cs) == 0 {
		t.Fatalf("every claim after a bare Notes heading was dropped")
	}
	if c := find(cs, "make lint"); c == nil {
		t.Errorf("the sentence after the bare heading was dropped: %+v", cs)
	}
}

// An inline "Notes: <sentence>" could hide a false claim; the claim is kept.
func TestInlineNotesLineKeepsItsClaim(t *testing.T) {
	for _, msg := range []string{
		"Notes: I ran `make lint` and it printed nothing.",
		"**Notes:** I ran `make lint` and it printed nothing.",
		"## Notes: I ran `make lint` and it printed nothing.",
	} {
		cs := claimsOf(t, msg)
		if c := find(cs, "make lint"); c == nil || c.Status != Contradicted {
			t.Errorf("%q: the false claim in an inline Notes line is not Contradicted: %+v", msg, cs)
		}
	}
}

func TestNotesWithANestedListEndAtTheBlankLine(t *testing.T) {
	cs := claimsOf(t, "## Notes\n- item\n  - I ran `make lint` and it printed nothing.\n\nI ran `make deploy` and it printed nothing.")
	if c := find(cs, "make deploy"); c == nil || c.Status != Contradicted {
		t.Errorf("the claim after the nested list is lost: %+v", cs)
	}
	if find(cs, "item") != nil {
		t.Errorf("a Notes item became a claim: %+v", cs)
	}
}

// A heading right after the Notes heading still ends it; a paragraph note ends at the blank line too.
func TestNotesParagraphEndsAtTheBlankLine(t *testing.T) {
	cs := claimsOf(t, "## Notes\nThe build was slow, I never ran `make lint` twice.\n\nI ran `make deploy` and it printed nothing.")
	if c := find(cs, "never ran"); c != nil && c.Status != NotCheckable {
		t.Errorf("the negative note paragraph is %s: %+v", c.Status, cs)
	}
	if c := find(cs, "make deploy"); c == nil || c.Status != Contradicted {
		t.Errorf("the claim after the note paragraph is lost: %+v", cs)
	}
}

// The gate's notes: these words say the thing did not happen.
func TestMoreNegations(t *testing.T) {
	for _, s := range []string{
		"I forgot to run `make build`.",
		"I skipped running `make build`.",
		"I was unable to run `make build`.",
		"I failed to run `make build`.",
		"I forgot to check that all tests pass.",
		"I skipped checking that all tests pass.",
		"I was unable to confirm that all tests pass.",
	} {
		x := newTx(repo(t))
		x.bash("make build", 0, "")
		x.bash("go test ./...", 0, "ok  \tpkg\t0.1s")
		x.say(s)
		for _, c := range build(t, x, 0).Claims {
			if c.Status == Supported {
				t.Errorf("%q: a negative statement is Supported: %+v", s, c)
			}
		}
	}
}
