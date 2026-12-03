// SPDX-License-Identifier: Apache-2.0

package shellcmd

import (
	"strings"
	"testing"
)

func status(line, cited string, succeeded bool) string {
	h, ok := Best(Find(line, cited), succeeded)
	switch {
	case !ok:
		return "none"
	case len(h.Unproven(succeeded)) > 0 || len(h.Notes) > 0:
		return "caveat"
	}
	return "plain"
}

func TestFindWithLineBreaks(t *testing.T) {
	cases := []struct{ line, want string }{
		{"echo a\ngo test ./...", "plain"},
		{"cd x\ngo test ./...\ngo vet ./...", "plain"},
		{"cat <<EOF\ngo test ./...\nEOF", "none"},
		{"cat <<'EOF'\ndon't go test ./...\nEOF\ngo test ./...", "plain"},
		{"ls # go test ./...\necho x", "none"},
		{"ls # a\ngo test ./...", "plain"},
		{"go build ./... &&\n  go test ./...", "caveat"},
		{"set -e\nfalse\ngo test ./...", "caveat"},
		{"exit 0\ngo test ./...", "none"},
		{"if true\nthen\n  go test ./...\nfi", "caveat"},
		{"go test ./... \\\n  | tee out", "caveat"},
	}
	for _, c := range cases {
		if got := status(c.line, "go test ./...", false); got != c.want {
			t.Errorf("%q: %s, want %s", c.line, got, c.want)
		}
	}
}

func TestChainedCitation(t *testing.T) {
	if got := status("cd /a/b && go test ./... && go vet ./...", "cd /a/b && go test ./...", true); got != "plain" {
		t.Errorf("chain with success: %s", got)
	}
	if got := status("echo x && go test ./...", "cd /a/b && go test ./...", true); got != "none" {
		t.Errorf("a different first part: %s", got)
	}
	if got := status("cd /a/b; go test ./...", "cd /a/b && go test ./...", true); got != "none" {
		t.Errorf("a different operator: %s", got)
	}
}

func TestExitIsCall(t *testing.T) {
	for line, want := range map[string]bool{
		"go test ./...":                  true,
		"go test ./... && go vet ./...":  true,
		"go test ./... | tee out":        true,
		"go test ./... ; go vet ./...":   false,
		"go test ./... || true":          false,
		"go test ./... &&\ngo vet ./...": true,
	} {
		h, ok := Best(Find(line, "go test ./..."), true)
		if !ok || h.ExitIsCall != want {
			t.Errorf("%q: ExitIsCall %v, want %v", line, h.ExitIsCall, want)
		}
	}
}

func TestTokens(t *testing.T) {
	got := strings.Join(Tokens("a\nb # c\n`x y` $(f\n g) 'p\nq'"), "|")
	want := "a|\n|b|\n|`x y`|$(f\n g)|'p\nq'"
	if got != want {
		t.Errorf("got  %q\nwant %q", got, want)
	}
}

// The strict match reads `go -C dir vet ./...` as it reads `cd dir && go vet ./...`: the cited `go vet ./...` is run.
func TestFindSeesThroughGoChdir(t *testing.T) {
	cases := []struct{ line, cited, want string }{
		{"cd /r && go vet ./...", "go vet ./...", "plain"},
		{"go -C /r vet ./...", "go vet ./...", "plain"},
		{"go -C=/r vet ./...", "go vet ./...", "plain"},
		{"go -C /r build ./...", "go build ./...", "plain"},
		{"go -C /r vet ./... && go build ./...", "go vet ./... && go build ./...", "plain"},
		{"go -C /r vet ./...", "go build ./...", "none"},
		{"go -C /r vet ./a", "go vet ./...", "none"},
		{"make -C /r test", "make test", "none"},
	}
	for _, c := range cases {
		if got := status(c.line, c.cited, true); got != c.want {
			t.Errorf("%q cited %q: %s, want %s", c.line, c.cited, got, c.want)
		}
	}
}
