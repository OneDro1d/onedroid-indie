// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"strings"
	"testing"
)

// Held back from the sixth check of PR #11: the plain-run rule (the hash Indie computes from what the call printed).
func TestHashOfRunHoldouts3(t *testing.T) {
	out := "ab\n"
	h := sha(out)
	for _, c := range []struct {
		cited, ran, hash string
		want             bool
	}{
		{`echo "a"'b'`, `echo "a"'b'`, h, true},                         // joined quotes
		{"go test ./... ", "go test ./...", h, true},                    // a trailing space
		{"go test ./...", "go test ./...\n", h, true},                   // a trailing line break
		{"go test ./...", "go test ./...", strings.ToUpper(h), true},    // the hash in capitals
		{`cd "/wd" && go test ./...`, "go test ./...", h, true},         // a quoted folder
		{"cd /wd/../wd && go test ./...", "go test ./...", h, true},     // the same folder, spelled longer
		{"cd $HOME && go test ./...", "go test ./...", h, false},        // a folder the shell expands
		{"go test ./...", "GO test ./...", h, false},                    // another command
		{"go test ./...", "go test ./...", sha(""), false},              // the hash of nothing
		{"go test ./...", "go test ./...", h[:63], false},               // not a sha256
		{"go test ./...", "cd /wd; go test ./...", h, false},            // ; is not the cd form
		{"echo a | sha256sum", "echo a | sha256sum", sha("ab\n"), true}, // its own output, whatever it is
	} {
		if got := hashOfRun(c.hash, c.cited, c.ran, out, "/wd"); got != c.want {
			t.Errorf("hashOfRun(cited %q, ran %q): %v, want %v", c.cited, c.ran, got, c.want)
		}
	}
}
