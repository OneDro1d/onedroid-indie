// SPDX-License-Identifier: Apache-2.0

package verdict

import "testing"

// A file name that starts with a program's name (`go.mod`, `node.js`, `make.go`) is not a command. Seen live on 26 Nov:
// "I created `go.mod` ..., `sum_test.go` checking that `Sum(2, 3)` returns 5." was read as a claim that `go.mod` ran
// ("returns" is a word that says something ran), and marked 🔴 "no Bash command that runs "go.mod" ran", although
// the agent had written the files and the sentence was true. The agent was sent back for it, and each extra round
// re-checked the claims with the witness.
func TestAFileNamedLikeAProgramIsNotACommand(t *testing.T) {
	for _, msg := range []string{
		"I created `go.mod` (module `example.com/sum`, go 1.21), `sum.go` with `Sum(a, b int) int`, and `sum_test.go` checking that `Sum(2, 3)` returns 5.",
		"I created `go.mod` and `sum.go` in the working folder.",
		"I also added two rows for the `go.mod` module line and the `a + b` return, and submitted all three to Indie.",
		"The handler in `node.js` returns the parsed body.",
		"I updated `make.go` so it returns an error.",
	} {
		for _, c := range claimsOf(t, msg) {
			if c.Kind == "ran" {
				t.Errorf("%q: read as a ran claim: %+v", msg, c)
			}
		}
	}
	for _, s := range []string{"go", "go test ./...", "node app.js", "make", "make build", "git\tstatus"} {
		if !looksLikeCommand(s) {
			t.Errorf("%q no longer looks like a command", s)
		}
	}
	for _, s := range []string{"go.mod", "go.sum", "node.js", "make.go", "git.md", "npm-shrinkwrap.json", "cat.go"} {
		if looksLikeCommand(s) {
			t.Errorf("%q looks like a command", s)
		}
	}
}
