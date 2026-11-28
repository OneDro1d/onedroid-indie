package valorline

import (
	"strings"
	"testing"
)

// An editor buffer of `git commit -v`: comments, git's scissors, then the diff.
const verboseBuffer = "fix the parser\n\n" +
	"# Please enter the commit message for your changes.\n" +
	"# ------------------------ >8 ------------------------\n" +
	"# Do not modify or remove the line above.\n" +
	"# Everything below it will be ignored.\n" +
	"diff --git a/x.go b/x.go\n" +
	"+package x\n"

// The lines go above the scissors: git drops everything below them (review 26 Oct, bug 5).
func TestInsertAboveScissors(t *testing.T) {
	out := Insert(verboseBuffer, []Line{{ID: "A", Model: "m", Tokens: tk(1, 0, 0, 0, 0)}}, "#")
	at, cut := strings.Index(out, "Valor: id=A"), strings.Index(out, ">8")
	if at < 0 || cut < 0 || at > cut {
		t.Fatalf("the line is not above the scissors:\n%s", out)
	}
	if !strings.HasSuffix(out, "+package x\n") {
		t.Errorf("the diff below the scissors changed:\n%s", out)
	}
	// What git keeps (the message above the scissors) still has the line.
	kept := out[:strings.Index(out, "# ------------------------ >8")]
	if len(Parse(kept)) != 1 {
		t.Errorf("git would keep no line:\n%s", kept)
	}
}

// A message empty above the scissors is empty: the diff below is not text, so Valor must not
// make the message non-empty (git aborts an empty one).
func TestHasTextIgnoresTheDiff(t *testing.T) {
	empty := "\n# Please enter the commit message for your changes.\n" +
		"# ------------------------ >8 ------------------------\n" +
		"# Do not modify or remove the line above.\n" +
		"diff --git a/x.go b/x.go\n+package x\n"
	if HasText(empty, "#", false) {
		t.Error("the diff below the scissors was read as message text")
	}
	if !HasText(verboseBuffer, "#", false) {
		t.Error("the subject above the scissors is text")
	}
}
