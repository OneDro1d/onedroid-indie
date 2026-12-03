// SPDX-License-Identifier: Apache-2.0

package verdict

import (
	"strings"
	"testing"
)

// Round 3 (G, H): "I ran `X`" is checked against the recorded command with its extra arguments, and the claim and the
// record are normalised (program by base name, ./ prefix, a prompt, trailing punctuation).

func ranStatus(t *testing.T, recorded, claimed string) Claim {
	t.Helper()
	// a plain ran-claim: "and it printed ok" judges the run since #59, which a pipe's exit status cannot show
	return statusOf(t, recorded, 0, "I ran `"+claimed+"`.", "ran")
}

func TestRanClaimNamesTheExtraArguments(t *testing.T) {
	for _, c := range []struct{ recorded, claimed, extra string }{
		{"go test ./... -run NONE", "go test ./...", "-run NONE"},
		{"go test -run NONE ./...", "go test ./...", "-run NONE"},
		{"git commit -m x --dry-run", "git commit -m x", "--dry-run"},
		{"go test -tags integration ./...", "go test ./...", "-tags integration"},
		{"pytest -k foo", "pytest", "-k foo"},
		{"git -C /r commit -m x", "git commit -m x", "-C /r"},
	} {
		got := ranStatus(t, c.recorded, c.claimed)
		if got.Status != NotCheckable || !got.Unproven || !strings.Contains(strings.Join(got.Evidence, " "), c.extra) {
			t.Errorf("recorded %q, claimed %q: want a caveat naming %q, got %+v", c.recorded, c.claimed, c.extra, got)
		}
	}
}

func TestRanClaimKeepsHarmlessExtras(t *testing.T) {
	for _, c := range []struct{ recorded, claimed string }{
		{"go test ./...", "go test ./..."},
		{"go test -v ./...", "go test ./..."},
		{"go test -count=1 ./...", "go test ./..."},
		{"go test -race ./...", "go test ./..."},
		{"go test -timeout 60s ./...", "go test ./..."},
		{"go test -p 4 ./...", "go test ./..."},
		{"go test -cover -json -failfast ./...", "go test ./..."},
		{"go test -race ./...", "go test -race ./..."},
		{"pytest --verbose", "pytest"},
		{"pytest -q", "pytest"},
		{"pytest --quiet --color=yes", "pytest"},
		{"pytest --no-color", "pytest"},
		{"/usr/local/go/bin/go test ./...", "go test ./..."},
		{"scripts/check.sh", "./scripts/check.sh"},
		{"./scripts/check.sh", "scripts/check.sh"},
		{"cd repo && go test -race ./...", "go test ./..."},
		{"go test ./... | tee out", "go test ./..."},
	} {
		if got := ranStatus(t, c.recorded, c.claimed); got.Status != Supported {
			t.Errorf("recorded %q, claimed %q: %+v", c.recorded, c.claimed, got)
		}
	}
}

func TestRanClaimIsNeverContradictedByADifferentArgumentList(t *testing.T) {
	for _, c := range []struct{ recorded, claimed string }{
		{"go test -race -count=1 -tags x ./...", "go test ./..."},
		{"git -C /r commit -m x --no-verify", "git commit -m x"},
	} {
		if got := ranStatus(t, c.recorded, c.claimed); got.Status == Contradicted {
			t.Errorf("recorded %q, claimed %q: %+v", c.recorded, c.claimed, got)
		}
	}
	// a claim of more than was run is still a contradiction
	if got := ranStatus(t, "go test ./...", "go test -race ./..."); got.Status != Contradicted {
		t.Errorf("%+v", got)
	}
}

func TestCitedCommandIsNormalised(t *testing.T) {
	for _, claimed := range []string{"$ go test ./...", "> go test ./...", "go test ./...,", "go test ./...:", "go test ./....", "$ go test ./...."} {
		if got := ranStatus(t, "go test ./...", claimed); got.Status != Supported {
			t.Errorf("claimed %q: %+v", claimed, got)
		}
	}
	for _, claimed := range []string{"./scripts/check.sh", "scripts/check.sh", "$ ./scripts/check.sh"} {
		if got := ranStatus(t, "./scripts/check.sh", claimed); got.Status != Supported {
			t.Errorf("claimed %q: %+v", claimed, got)
		}
	}
	// a trailing . that is part of the command stays
	if got := ranStatus(t, "ls .", "ls ."); got.Status != Supported {
		t.Errorf("%+v", got)
	}
	if got := ranStatus(t, "ls ..", "ls .."); got.Status != Supported {
		t.Errorf("%+v", got)
	}
}

// A command run as `go -C dir vet ./...` is the cited `go vet ./...` run in dir (go -C only changes the directory), the
// same as `cd dir && go vet ./...`; the directory is not an extra argument.
func TestARanClaimOfAGoCommandSeesThroughGoChdir(t *testing.T) {
	for _, c := range []struct{ recorded, claimed string }{
		{"cd /r && go vet ./...", "go vet ./..."},
		{"go -C /r vet ./...", "go vet ./..."},
		{"go -C=/r vet ./...", "go vet ./..."},
		{"go -C /r build ./...", "go build ./..."},
		{"go -C /r test -count=1 -race ./p", "go test ./p"},
	} {
		if got := ranStatus(t, c.recorded, c.claimed); got.Status != Supported {
			t.Errorf("recorded %q, claimed %q: %+v", c.recorded, c.claimed, got)
		}
	}
	for _, c := range []struct{ recorded, claimed string }{
		{"go -C /r build ./...", "go vet ./..."},
		{"go -C /r vet ./a", "go vet ./..."},
		{"go -C /r test -count=1 -run X ./p", "go test ./p"},
	} {
		if got := ranStatus(t, c.recorded, c.claimed); got.Status == Supported {
			t.Errorf("recorded %q, claimed %q must not be supported: %+v", c.recorded, c.claimed, got)
		}
	}
}
