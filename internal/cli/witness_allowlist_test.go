// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"strings"
	"testing"
)

// Round 2 of the review of PR #102: the matcher kept missing shell constructs one at a time. A recorded command is a
// plain match only when the cited command is a top-level simple command that must have run. Everything else that
// textually holds the command is either not a match, or a match whose note says that whether it ran is not proven by
// the record.

const (
	plain  = "plain"  // found, no note
	caveat = "caveat" // found, with a note
	none   = "none"   // not found
)

func classify(m cmdMatch) string {
	switch {
	case !m.Found:
		return none
	case len(m.Notes) == 0:
		return plain
	}
	return caveat
}

const notProven = "not proven"

func TestAllowlistNeverPlainForWhatMayNotHaveRun(t *testing.T) {
	cases := []struct {
		ran  string
		want string
		note string // a substring every note set must hold (caveat)
	}{
		// the inputs the reviewer found: found, with no note
		{"if false; then echo hi; go test ./...; fi", none, ""},
		{"while false; do true; go test ./...; done", none, ""},
		{"f() { true; go test ./...; }", none, ""},
		{"set -e; false; go test ./...", caveat, notProven},
		{"exec true; go test ./...", none, ""},
		{"GOFLAGS=-run=X go test ./...", caveat, "extra settings"},
		{"timeout 1 go test ./...", caveat, notProven},
		// compound commands
		{"if go test ./...; then echo ok; fi", caveat, notProven},
		{"if true; then go test ./...; fi", caveat, notProven},
		{"if true; then echo a; else go test ./...; fi", none, ""},
		{"if x; then echo a; else go test ./...; fi", caveat, notProven},
		{"until true; do go test ./...; done", none, ""},
		{"while x; do go test ./...; done", caveat, notProven},
		{"for i in 1 2; do go test ./...; done", caveat, notProven},
		{"for t in go test ./...; do echo $t; done", none, ""},
		{"case $x in a) go test ./... ;; esac", caveat, notProven},
		{"f() { go test ./...; }", none, ""},
		{"f() { go test ./...; }; f", caveat, notProven},
		{"function f { go test ./...; }", none, ""},
		{"{ go test ./...; }", caveat, notProven},
		{"(go test ./...)", caveat, notProven},
		{"(cd sub && go test ./...)", caveat, notProven},
		{"echo $(go test ./...)", caveat, notProven},
		{"x=$(go test ./...)", caveat, notProven},
		{"echo `go test ./...`", caveat, notProven},
		{"echo \"$(go test ./...)\"", caveat, notProven},
		// wrappers
		{"nice go test ./...", caveat, notProven},
		{"nice -n 5 go test ./...", caveat, notProven},
		{"env go test ./...", caveat, notProven},
		{"env FOO=1 go test ./...", caveat, notProven},
		{"xargs go test ./...", caveat, notProven},
		{"echo a | xargs -n1 go test ./...", caveat, notProven},
		{"! go test ./...", caveat, notProven},
		{"sudo go test ./...", caveat, notProven},
		{"nohup go test ./...", caveat, notProven},
		{"PATH=/tmp go test ./...", caveat, notProven},
		{"GOFLAGS=-count=1 CGO_ENABLED=0 go test ./...", caveat, "extra settings"},
		{"MYFLAGS=x go test ./...", caveat, "extra settings"},
		{"go test ./... &", caveat, notProven},
		// after something that stops or skips
		{"false && go test ./...", none, ""},
		{"true || go test ./...", none, ""},
		{"exit 0; go test ./...", none, ""},
		{"exit 1 && go test ./...", none, ""},
		{"go build ./... || exit 1; go test ./...", caveat, notProven},
		{"set -euo pipefail; go build ./...; go test ./...", caveat, notProven},
		{"cd x || return; go test ./...", caveat, notProven},
		// only text
		{"echo go test ./...", none, ""},
		{"ls # go test ./...", none, ""},
		{"grep -r 'go test ./...' .", none, ""},
		{"printf 'go test ./...\\n'", none, ""},
		{"cat <<EOF\ngo test ./...\nEOF", none, ""},
		{"cat <<'EOF'\nit's go test ./...\nEOF", none, ""},
		{"echo hi && cat <<EOF\ngo test ./...\nEOF\ngo vet ./...", none, ""},
		{"echo \"go test ./...\"", none, ""},
		{"git commit -m 'run go test ./...'", none, ""},
		// the correct matches stay plain
		{"go test ./...", plain, ""},
		{"go test ./... | tee out", plain, ""},
		{"go test ./... 2>&1", plain, ""},
		{"CGO_ENABLED=0 go test ./...", plain, ""},
		{"GOOS=windows go test ./...", plain, ""},
		{"bash -c 'go test ./...'", plain, ""},
		{"go test ./... > out.txt 2>&1", plain, ""},
		{"time go test ./...", plain, ""},
		{"echo a; go test ./...", plain, ""},
		{"go test ./... || echo failed", plain, ""},
		{"go test ./... ; echo done", plain, ""},
	}
	for _, c := range cases {
		// as the record keeps it: white space folded to one space; a heredoc or a comment is read as the record shows it
		m := matchCommandDetail("Bash: "+foldCommand(c.ran), "go test ./...", false)
		if got := classify(m); got != c.want {
			t.Errorf("ran %q: %s, want %s (%+v)", c.ran, got, c.want, m)
			continue
		}
		if c.want == caveat && !strings.Contains(strings.Join(m.Notes, "; "), c.note) {
			t.Errorf("ran %q: want %q in the notes, got %q", c.ran, c.note, m.Notes)
		}
	}
}

// A call that exited 0 shows that every part of a line joined by && ran; it shows nothing for a part inside a
// condition, a group, a substitution or behind a wrapper.
func TestAllowlistASucceededCallProvesOnlyTheAndChain(t *testing.T) {
	for _, ran := range []string{"go test ./...", "cd x && go test ./... && go vet ./...", "cd x && go build ./... && go test ./..."} {
		if m := matchCommandDetail("Bash: "+ran, "go test ./...", true); classify(m) != plain {
			t.Errorf("%q with exit 0: %+v", ran, m)
		}
	}
	for _, ran := range []string{"if x; then go test ./...; fi", "(go test ./...)", "timeout 5 go test ./...", "echo $(go test ./...)", "set -e; go test ./...", "{ go test ./...; }"} {
		if m := matchCommandDetail("Bash: "+ran, "go test ./...", true); classify(m) == plain {
			t.Errorf("%q with exit 0 is a plain match: %+v", ran, m)
		}
	}
}
