// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"strings"
	"testing"
)

func TestMatchCommandTable(t *testing.T) {
	cases := []struct {
		ran, claimed string
		want         bool
	}{
		{"go test ./... && go vet ./...", "go vet ./...", true},
		{"go test ./... && go vet ./...", "go test ./...", true},
		{"go test ./... && go vet ./...", "go test ./... && go vet ./...", true},
		{"go test ./... ; go vet ./...", "go vet ./...", true},
		{"go test ./...;go vet ./...", "go vet ./...", true},
		{"go test ./... || go vet ./...", "go vet ./...", false}, // runs only if the first failed: not a match (witness_gate_test.go)
		{"go test ./... | tee out.txt", "go test ./...", true},
		{"go test ./... 2>&1 | tail -3", "go test ./... 2>&1", true},
		{"cd /a/b && go test ./...", "go test ./...", true},
		{"cd /a/b && go test ./...", "cd /a/b && go test ./...", true},
		{"cd /a/b && go build ./... && go vet ./...", "go vet ./...", true},
		{"(cd sub && go test ./...)", "go test ./...", true},
		{"GOOS=windows go vet ./...", "go vet ./...", true},
		{"GOOS=windows go vet ./...", "GOOS=windows go vet ./...", true},
		{"time go test ./...", "go test ./...", true},
		{"timeout 60 go test ./...", "go test ./...", true},
		{"bash -c 'cd x && go test ./...'", "go test ./...", true},
		{"go test ./... &", "go test ./...", true},
		{"go test   ./...\n&&   go vet ./...", "go vet ./...", true},
		{"go test -count=1 ./... && go vet ./...", "go test -count=1 ./...", true},
		// a different command, or a different argument list
		{"go test ./... && go vet ./...", "go build ./...", false},
		{"go test -count=1 ./...", "go test ./...", false},
		{"go vet ./...", "go test ./...", false},
		// only mentioned
		{`echo "go vet ./..." > n.txt`, "go vet ./...", false},
		{`echo go vet ./...`, "go vet ./...", false},
		{`git commit -m "fix && go vet ./..."`, "go vet ./...", false},
		{`grep 'go test ./...' README.md`, "go test ./...", false},
		{`echo $(go vet ./...)`, "go vet ./...", true}, // a command substitution ran, shown with a note (witness_allowlist_test.go)
		{`sh -c "echo go vet ./..."`, "go vet ./...", false},
		{`xgo vet ./...`, "go vet ./...", false},
	}
	for _, c := range cases {
		got, _, _ := matchCommand("Bash: "+foldCommand(c.ran), c.claimed)
		if got != c.want {
			t.Errorf("ran %q, claimed %q: got %v, want %v", c.ran, c.claimed, got, c.want)
		}
	}
}

func TestMatchCommandRefusedAndOtherTools(t *testing.T) {
	if f, _, _ := matchCommand("refused: Bash: go test ./... && go vet ./...", "go vet ./..."); !f {
		t.Error("a refused call is still shown, marked by its summary")
	}
	if f, _, _ := matchCommand("Edit: go vet ./...", "go vet ./..."); f {
		t.Error("an Edit of a file is not a command")
	}
	if f, _, _ := matchCommand("Bash (command)", "go vet ./..."); f {
		t.Error("a summary with no command text")
	}
}

func TestMatchCommandOnACutSummary(t *testing.T) {
	long := "cd /" + strings.Repeat("d/", 90) + " && go test ./... && go vet ./..."
	s := "Bash: " + string([]rune(foldCommand(long))[:200]) + "…"
	// a part inside the kept text matches
	if f, _, after := matchCommand(s, "cd /"+strings.Repeat("d/", 5)); f || !after {
		t.Errorf("cd of another path: found %v after %v", f, after)
	}
	// a part after the cut is not matched, and says it may be after the cut
	f, _, after := matchCommand(s, "go vet ./...")
	if f || !after {
		t.Errorf("after the cut: found %v, afterCut %v", f, after)
	}
	// the claim is the whole kept start and more: the legacy prefix rule
	if f, cut, _ := matchCommand(s, foldCommand(long)); !f || !cut {
		t.Errorf("the whole command: found %v cut %v", f, cut)
	}
	// the last kept word may be cut in the middle: never matched on its own
	short := "Bash: go test ./... && go vet ./.…"
	if f, _, _ := matchCommand(short, "go vet ./..."); f {
		t.Error("a word cut in the middle matched")
	}
}

func TestShellTokens(t *testing.T) {
	got := strings.Join(shellTokens(`a&&b;c||d|e 2>&1 'x && y' "p;q" $(f && g) h&`), " ")
	want := `a && b ; c || d | e 2>&1 'x && y' "p;q" $(f && g) h &`
	if got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
}
