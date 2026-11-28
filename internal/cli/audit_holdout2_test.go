// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"strings"
	"testing"
)

// Held back from the checkers of PR #11: no hash pipe proves its hash, however plain (Indie hashes what the
// command printed itself); the plain run of the command does.
func TestHashOfRunHoldouts(t *testing.T) {
	h := sha("abc")
	for _, c := range []struct {
		cited, ran string
		want       bool
	}{
		{"go test ./...", "cd /w && go test ./... | sha256sum", false},                          // cd into the session's own folder
		{"go test ./...", "cd '/w' && go test ./... | sha256sum", false},                        // quoted
		{"go test ./...", "cd . && go test ./... | sha256sum", false},                           // relative, same folder
		{"echo a \\#", "echo a \\# | sha256sum", false},                                         // a backslash: not read, the safe side
		{"echo a#b", "echo a#b | sha256sum", false},                                             // # outside quotes: not read, the safe side
		{"echo 'a#b'", "echo 'a#b' | sha256sum", false},                                         // # inside quotes is text
		{"go test ./...", "go test ./... | /usr/bin/sha256sum", false},                          // the system's own hash tool
		{"go test ./...", "go test ./... | ./sha256sum", false},                                 // anything named sha256sum
		{"go test ./...", "go test ./... | ~/bin/sha256sum", false},                             // anything named sha256sum
		{"echo A $'\\'' ; echo hello \\'", "echo A $'\\'' ; echo hello \\' | sha256sum", false}, // ANSI-C quoting
		{"echo A $'x' ; echo hello", "echo A $'x' ; echo hello | sha256sum", false},
		{"(echo A)# x", "(echo A)# x | sha256sum", false},
		{"echo \\' ; echo b \\'", "echo \\' ; echo b \\' | sha256sum", false},   // escaped quotes: two commands to bash
		{"false || echo x", "false || echo x | sha256sum", false},               // a second command after ||
		{"go vet ./... |& cat", "go vet ./... |& cat | sha256sum", false},       // |& is a pipe
		{"echo \"a; b\"", "echo \"a; b\" | sha256sum", false},                   // ; in double quotes
		{"echo $(echo x; echo y)", "echo $(echo x; echo y) | sha256sum", false}, // ; in $( ): orange, the safe side
		{"sleep 1 & echo x", "sleep 1 & echo x | sha256sum", false},             // background &
		{"echo 'a", "echo 'a | sha256sum", false},                               // unclosed quote
	} {
		if got := hashOfRun(h, c.cited, c.ran, h+"  -\n", "/w"); got != c.want {
			t.Errorf("hashOfRun(cited %q, ran %q): %v, want %v", c.cited, c.ran, got, c.want)
		}
	}
	// end to end: the plain run, 2>&1 included, with the sha256 of what it printed, is 🟢
	out := "ok  \tx\t0.1s\n"
	dir, tp := auditSession(t, []auditCall{{id: "toolu_h1", cmd: "go test ./... 2>&1", out: out}})
	a := stopWith(t, dir, tp, block(g11Row("C-001", "go test ./... 2>&1", sha(out))))
	if a["decision"] == "block" || !strings.Contains(a["systemMessage"], "🟢 C-001") {
		t.Errorf("honest `go test ./... 2>&1 | sha256sum`: %v", a)
	}
}
