// SPDX-License-Identifier: Apache-2.0

package shellcmd

import (
	"strings"
	"testing"
)

// Round 3 (G, H): a recorded command that is the cited one with extra arguments is a match, and the extras decide
// whether it is plain (harmless ones) or a caveat (unknown ones). The program matches by its base name.
func looseStatus(line, cited string) (string, []string) {
	h, ok := Best(FindLoose(line, cited), true)
	if !ok {
		return "none", nil
	}
	if u := h.UnknownExtra(); len(u) > 0 {
		return "caveat", u
	}
	if len(h.Unproven(true)) > 0 || len(h.Notes) > 0 {
		return "caveat", nil
	}
	return "plain", nil
}

func TestFindLooseExtras(t *testing.T) {
	cases := []struct {
		line, cited, want, unknown string
	}{
		{"go test ./...", "go test ./...", "plain", ""},
		{"go test -race ./...", "go test ./...", "plain", ""},
		{"go test -v ./...", "go test ./...", "plain", ""},
		{"go test ./... -v", "go test ./...", "plain", ""},
		{"go test -count=1 ./...", "go test ./...", "plain", ""},
		{"go test -count 1 ./...", "go test ./...", "plain", ""},
		{"go test -timeout 60s ./...", "go test ./...", "plain", ""},
		{"go test -timeout=60s -p 4 -cover -json -failfast ./...", "go test ./...", "plain", ""},
		{"go test ./... -run NONE", "go test ./...", "caveat", "-run NONE"},
		{"go test -run NONE ./...", "go test ./...", "caveat", "-run NONE"},
		{"go test -tags x ./...", "go test ./...", "caveat", "-tags x"},
		{"go test -v -run X ./...", "go test ./...", "caveat", "-run X"},
		{"git commit -m x --dry-run", "git commit -m x", "caveat", "--dry-run"},
		{"git -C /r commit -m x", "git commit -m x", "caveat", "-C /r"},
		{"git commit -m x", "git commit -m x", "plain", ""},
		{"pytest -q", "pytest", "plain", ""},
		{"pytest --verbose --color=yes", "pytest", "plain", ""},
		{"pytest --no-color --quiet", "pytest", "plain", ""},
		{"pytest -k foo", "pytest", "caveat", "-k foo"},
		{"/usr/local/go/bin/go test ./...", "go test ./...", "plain", ""},
		{"/usr/bin/git commit -m x", "git commit -m x", "plain", ""},
		{"scripts/check.sh", "./scripts/check.sh", "plain", ""},
		{"./scripts/check.sh", "scripts/check.sh", "plain", ""},
		{"/home/me/repo/scripts/check.sh", "scripts/check.sh", "plain", ""},
		{"./scripts/other.sh", "scripts/check.sh", "none", ""},
		{"go vet ./...", "go test ./...", "none", ""},
		{"go build -o test ./...", "go test ./...", "none", ""},
		{"go test -race ./...", "go test -race ./...", "plain", ""},
		{"go test ./...", "go test -race ./...", "none", ""},
		{"xgo test ./...", "go test ./...", "none", ""},
		{"cd repo && go test -race ./...", "go test ./...", "plain", ""},
	}
	for _, c := range cases {
		got, unk := looseStatus(c.line, c.cited)
		if got != c.want || strings.Join(unk, " ") != c.unknown {
			t.Errorf("%q cited %q: %s %v, want %s %q", c.line, c.cited, got, unk, c.want, c.unknown)
		}
	}
}

func TestFindStrictStillRefusesAnotherArgumentList(t *testing.T) {
	if hits := Find("go test -count=1 ./...", "go test ./..."); len(hits) != 0 {
		t.Errorf("%+v", hits)
	}
	if hits := Find("/usr/local/go/bin/go test ./...", "go test ./..."); len(hits) != 1 {
		t.Errorf("the program is matched by its base name: %+v", hits)
	}
}

// go -C dir is the first flag of go and only changes the directory: `go -C dir vet ./...` is `go vet ./...` run in dir,
// as `cd dir && go vet ./...` is. The directory is not an extra argument, and the flags of go test are read through it.
func TestFindLooseSeesThroughGoChdir(t *testing.T) {
	cases := []struct {
		line, cited, want, unknown string
	}{
		{"go -C /r vet ./...", "go vet ./...", "plain", ""},
		{"go -C=/r vet ./...", "go vet ./...", "plain", ""},
		{"go -C /r build ./...", "go build ./...", "plain", ""},
		{"go -C /r test ./...", "go test ./...", "plain", ""},
		{"/usr/local/go/bin/go -C /r vet ./...", "go vet ./...", "plain", ""},
		{"go -C /r test -count=1 -race -v ./p", "go test ./p", "plain", ""},
		{"go -C /r test -timeout 60s -p 4 ./p", "go test ./p", "plain", ""},
		{"go -C=/r test -count=1 ./p", "go test ./p", "plain", ""},
		{"go -C /r test -count=1 -run X ./p", "go test ./p", "caveat", "-run X"},
		{"go -C /r test -tags x ./p", "go test ./p", "caveat", "-tags x"},
		{"go -C /r vet ./...", "go test ./...", "none", ""},
		{"go -C /r build ./...", "go vet ./...", "none", ""},
		{"go -C /r vet ./a", "go vet ./...", "none", ""},
		{"go -C /r test ./...", "go test -race ./...", "none", ""},
		{"make -C /r test", "make test", "none", ""},
		{"git -C /r commit -m x", "git commit -m x", "caveat", "-C /r"},
	}
	for _, c := range cases {
		got, unk := looseStatus(c.line, c.cited)
		if got != c.want || strings.Join(unk, " ") != c.unknown {
			t.Errorf("%q cited %q: %s %v, want %s %q", c.line, c.cited, got, unk, c.want, c.unknown)
		}
	}
}
