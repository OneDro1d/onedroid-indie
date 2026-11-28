// SPDX-License-Identifier: Apache-2.0

package cli

import "testing"

// Round 3 (A) in the witness: a recorded line the tokenizer does not fully understand is never a plain match.
func TestWitnessLexerConstructsAreNeverPlain(t *testing.T) {
	for _, ran := range []string{
		"echo $'a\\' ; go test ./... ; true \\''",
		"echo ${x:-; go test ./... ; }",
		"go() { echo fake; }; go test ./...",
		"shopt -s expand_aliases\nalias go=true\ngo test ./...",
		"bash -n -c 'go test ./...'",
		"sh -nc 'go test ./...'",
		"export PATH=/tmp/fake:$PATH; go test ./...",
		"export GOFLAGS=-run=XXX; go test ./...",
		"GOFLAGS=-run=X; go test ./...",
	} {
		m := matchCommandDetail("Bash: "+foldCommand(ran), "go test ./...", true)
		if classify(m) == plain {
			t.Errorf("%q: plain (%+v)", ran, m)
		}
	}
}
