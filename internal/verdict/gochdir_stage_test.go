// SPDX-License-Identifier: Apache-2.0

package verdict

import (
	"strings"
	"testing"
)

// Issue 69: go takes `-C dir` (also `--C dir`, `-C=dir`, `--C=dir`) as its first flag and only changes the folder, so
// `go -C dir vet ./...` is the vet stage as `go vet ./...` is. The stage reader, the test-run reader and the command
// matcher take it off the same way.

var goChdirSpellings = []string{"-C /w", "-C=/w", "--C /w", "--C=/w"}

func TestAGoCommandAfterTheChdirFlagIsTheSameStage(t *testing.T) {
	for _, chdir := range goChdirSpellings {
		for _, sub := range []string{"vet ./...", "build ./...", "fmt ./...", "generate ./...", "mod tidy"} {
			cmd := "go " + chdir + " " + sub
			if !knownNonTestStage(strings.Fields(cmd)) {
				t.Errorf("%q: want a known stage that is not a test run, as %q is", cmd, "go "+sub)
			}
		}
		for _, sub := range []string{"test ./...", "run .", ""} {
			cmd := strings.TrimSpace("go " + chdir + " " + sub)
			if knownNonTestStage(strings.Fields(cmd)) {
				t.Errorf("%q: not clearly a stage that is not a test run", cmd)
			}
		}
	}
}

func TestGoTestAfterEveryChdirSpellingIsATestRun(t *testing.T) {
	for _, chdir := range goChdirSpellings {
		cmd := "go " + chdir + " test ./..."
		if _, ok := testRunner(strings.Fields(cmd)); !ok {
			t.Errorf("%q: want a test run", cmd)
		}
		if _, ok := testRunner(strings.Fields("go " + chdir + " vet ./...")); ok {
			t.Errorf("go %s vet: not a test run", chdir)
		}
	}
}

// `go test ./... && go -C dir vet ./...` that exited 1 with the tests' pass summary: the later stage is clearly not a test
// run, so the output supports "All tests pass.", as it does for `go test ./... && go vet ./...`.
func TestAPassClaimBeforeAGoChdirStageIsSupportedByTheOutput(t *testing.T) {
	for _, chdir := range goChdirSpellings {
		for _, stage := range []string{"vet ./...", "build ./..."} {
			cmd := "go test ./... && go " + chdir + " " + stage
			cs := kindsOf(claimsRun(t, cmd, 1, goOK, "All tests pass."), "tests_pass")
			if len(cs) != 1 || cs[0].Status != Supported {
				t.Errorf("%q exit 1 then %q: want supported by the output, got %s %v", cmd, "All tests pass.", kindStatus(cs), evidenceOf(cs))
			}
		}
	}
}

// A cited `go vet ./...` that failed is the recorded `go -C dir vet ./...` stage.
func TestACitedGoStageIsTheRecordedGoChdirStage(t *testing.T) {
	for _, chdir := range goChdirSpellings {
		cmd := "go test ./... && go " + chdir + " vet ./..."
		say := "Tests pass. `go vet ./...` failed."
		cs := claimsRun(t, cmd, 1, goOK, say)
		if st := stageClaims(cs); len(st) != 1 || st[0].Status != Supported {
			t.Errorf("%q exit 1 then %q: want one supported stage claim, got %s", cmd, say, kindStatus(cs))
		}
		if tp := kindsOf(cs, "tests_pass"); len(tp) != 1 || tp[0].Status != Supported {
			t.Errorf("%q exit 1 then %q: want the pass supported, got %s", cmd, say, kindStatus(cs))
		}
	}
}
