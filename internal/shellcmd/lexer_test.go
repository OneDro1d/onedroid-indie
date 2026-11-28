// SPDX-License-Identifier: Apache-2.0

package shellcmd

import "testing"

// Round 3 of the review of PR #102: the matcher is an allowlist, and the allowlist must reach the tokenizer too.
// Anything the tokenizer does not fully understand (ANSI-C quotes, parameter expansion, functions and aliases that
// rename a command, assignments that change what runs, `bash -n`, invisible characters, a backslash-newline) makes the
// whole call unproven, never plain.

func TestLexerNeverPlainForWhatTheTokenizerDoesNotUnderstand(t *testing.T) {
	cases := []string{
		"echo $'a\\' ; go test ./... ; true \\''",
		"echo $\"a\" ; go test ./...",
		"echo ${x:-; go test ./... ; }",
		"echo \"${x}\"; go test ./...",
		"go() { echo fake; }; go test ./...",
		"function go { echo fake; }\ngo test ./...",
		"go () { echo fake; }\ngo test ./...",
		"shopt -s expand_aliases\nalias go=true\ngo test ./...",
		"alias go=true; go test ./...",
		"unalias go; go test ./...",
		"enable -n test; go test ./...",
		"bash -n -c 'go test ./...'",
		"sh -nc 'go test ./...'",
		"zsh -ne 'go test ./...'",
		"export PATH=/tmp/fake:$PATH; go test ./...",
		"export GOFLAGS=-run=XXX; go test ./...",
		"GOFLAGS=-run=X; go test ./...",
		"GOFLAGS=-run=X\ngo test ./...",
		"declare -x A=1; go test ./...",
		"readonly A=1; go test ./...",
		"set -- a b; go test ./...",
		"go\\\ntest ./...",
		"go test ./... \\\n  | tee out",
		"echo a ; go test ./...",
		"echo a　; go test ./...",
		"go test ./... ",
		"echo a​; go test ./...",
		"echo a\x0b; go test ./...",
		"echo a\x01; go test ./...",
	}
	for _, line := range cases {
		for _, ok := range []bool{false, true} {
			if got := status(line, "go test ./...", ok); got == "plain" {
				t.Errorf("%q (succeeded %v): plain", line, ok)
			}
		}
	}
	// the same for a cited git command
	for _, line := range []string{"git() { echo fake; }; git push", "export PATH=/tmp/fake:$PATH\ngit push"} {
		if got := status(line, "git push", true); got == "plain" {
			t.Errorf("%q: plain", line)
		}
	}
}

// What the tokenizer does understand stays plain.
func TestLexerStillPlainForOrdinaryLines(t *testing.T) {
	cases := []string{
		"go test ./...",
		"cd x; go test ./...",
		"CGO_ENABLED=0 go test ./...",
		"echo 'a $x ${y}' ; go test ./...",
		"echo hi\ngo test ./...",
		"echo \"$HOME\"; go test ./...",
		"bash -c 'go test ./...'",
		"bash -lc 'go test ./...'",
		"echo café \U0001F600; go test ./...",
	}
	for _, line := range cases {
		if got := status(line, "go test ./...", false); got != "plain" {
			t.Errorf("%q: %s, want plain", line, got)
		}
	}
}
