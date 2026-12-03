// SPDX-License-Identifier: Apache-2.0

package verdict

import (
	"strings"
	"testing"
)

// Round 2 of the review of PR #102: the verdict found a command by looking for its text in the recorded command line
// (strings.Contains, a regexp). Text that only mentions a command (an echo, a comment, a grep) or a command that may not
// have run (after `||`, in an if) made "I ran X" and "all tests pass" supported. The verdict now uses the matcher the
// witness uses (internal/shellcmd): only a top-level command that must have run is supported.

func statusOf(t *testing.T, cmd string, exit int, say, kind string) Claim {
	t.Helper()
	x := newTx(repo(t))
	x.bash(cmd, exit, "ok  \tpkg\t0.1s")
	x.say(say)
	return claim(t, build(t, x, 0), kind)
}

const (
	sayRan = "I ran `go test ./...` and it printed ok."
	// sayRanPlain says only that it ran: "it printed ok" judges the run since #59
	sayRanPlain = "I ran `go test ./...`."
	sayTests    = "All tests pass."
)

func TestTextThatOnlyMentionsACommandIsNotSupported(t *testing.T) {
	for _, cmd := range []string{
		"echo go test ./...",
		"false && go test ./...",
		"true || go test ./...",
		"exit 0; go test ./...",
		"ls # go test ./...",
		"grep -r 'go test ./...' .",
		"echo go test",
		"false || go test ./...",
		"cat <<EOF\ngo test ./...\nEOF",
		"ls # pytest",
		"if false; then go test ./...; fi",
		"f() { go test ./...; }",
		"exec true; go test ./...",
		"printf 'go test ./...\\n'",
	} {
		if c := statusOf(t, cmd, 0, sayRan, "ran"); c.Status == Supported {
			t.Errorf("ran: %q is supported: %+v", cmd, c)
		}
		if c := statusOf(t, cmd, 0, sayTests, "tests_pass"); c.Status == Supported {
			t.Errorf("tests pass: %q is supported: %+v", cmd, c)
		}
	}
}

func TestACommandThatMayNotHaveRunIsNotSupported(t *testing.T) {
	for _, cmd := range []string{
		"if x; then go test ./...; fi",
		"(go test ./...)",
		"echo $(go test ./...)",
		"set -e; false; go test ./...",
		"nice go test ./...",
		"go test ./... &",
	} {
		for _, kind := range []string{"ran", "tests_pass"} {
			say := map[string]string{"ran": sayRan, "tests_pass": sayTests}[kind]
			c := statusOf(t, cmd, 0, say, kind)
			if c.Status != NotCheckable || !strings.Contains(strings.Join(c.Evidence, " "), "not proven") {
				t.Errorf("%s: %q: want not checkable, saying it is not proven, got %+v", kind, cmd, c)
			}
		}
	}
}

// A timeout that exited 0 shows the command ran to its own exit 0 (round 6, R3), so a tests-pass claim after it is
// supported. A claim that the cited command ran is still read strictly: behind timeout it is not proven.
func TestATimeoutIsProvenForTestsOnlyWhenItExitedZero(t *testing.T) {
	if c := statusOf(t, "timeout 60 go test ./...", 0, sayTests, "tests_pass"); c.Status != Supported {
		t.Errorf("tests pass after timeout exit 0: %+v", c)
	}
	if c := statusOf(t, "timeout 60 go test ./...", 0, sayRan, "ran"); c.Status != NotCheckable || !strings.Contains(strings.Join(c.Evidence, " "), "not proven") {
		t.Errorf("ran behind timeout: %+v", c)
	}
}

func TestANarrowerTestRunIsNotAllTests(t *testing.T) {
	for _, cmd := range []string{"go test -run NONE ./pkg", "GOFLAGS=-run=X go test ./...", "pytest -k foo", "go test -short ./..."} {
		c := statusOf(t, cmd, 0, sayTests, "tests_pass")
		if c.Status == Supported || !strings.Contains(strings.Join(c.Evidence, " "), "narrower") {
			t.Errorf("%q: %+v", cmd, c)
		}
	}
}

func TestPlainCommandsStaySupported(t *testing.T) {
	for _, cmd := range []string{
		"go test ./...",
		"cd x && go test ./... && go vet ./...",
		"go test ./... | tee out",
		"go test ./... 2>&1",
		"CGO_ENABLED=0 go test ./...",
		"bash -c 'go test ./...'",
		"time go test ./...",
		"echo start\ngo test ./...",
	} {
		if c := statusOf(t, cmd, 0, sayTests, "tests_pass"); c.Status != Supported {
			t.Errorf("tests pass: %q: %+v", cmd, c)
		}
		if c := statusOf(t, cmd, 0, sayRanPlain, "ran"); c.Status != Supported {
			t.Errorf("ran: %q: %+v", cmd, c)
		}
	}
	if c := statusOf(t, "go build ./...", 0, "I ran `go build ./...` and it printed nothing.", "ran"); c.Status != Supported {
		t.Errorf("go build: %+v", c)
	}
}

func TestCommitAndPushNeedARealGitCommand(t *testing.T) {
	for _, cmd := range []string{"git commit -m x", "git add -A && git commit -m x", "git -C /r commit -m x"} {
		if c := statusOf(t, cmd, 0, "I committed the change.", "committed"); c.Status != Supported {
			t.Errorf("%q: %+v", cmd, c)
		}
	}
	for _, cmd := range []string{"git push origin main", "git commit -m x && git push"} {
		if c := statusOf(t, cmd, 0, "I pushed it.", "pushed"); c.Status != Supported {
			t.Errorf("%q: %+v", cmd, c)
		}
	}
	for _, cmd := range []string{"echo git commit", "git log --grep commit", "if x; then git commit -m y; fi", "git commit -m x || true"} {
		if c := statusOf(t, cmd, 0, "I committed the change.", "committed"); c.Status == Supported {
			t.Errorf("%q is supported: %+v", cmd, c)
		}
	}
	if c := statusOf(t, "echo git push", 0, "I pushed it.", "pushed"); c.Status != Contradicted {
		t.Errorf("a push that only appears in an echo: %+v", c)
	}
}

// A failing call stays a contradiction only when the part cited is the call's own exit.
func TestAFailedTestRunIsContradictedOnlyWhenItIsTheCall(t *testing.T) {
	if c := statusOf(t, "go test ./...", 1, sayTests, "tests_pass"); c.Status != Contradicted {
		t.Errorf("%+v", c)
	}
	if c := statusOf(t, "go test ./... ; go vet ./...", 1, sayTests, "tests_pass"); c.Status == Contradicted || c.Status == Supported {
		t.Errorf("which of the two failed is not known: %+v", c)
	}
}
