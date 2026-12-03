// SPDX-License-Identifier: Apache-2.0

package verdict

import (
	"strings"
	"testing"
)

// Issue 72: make's valued options (-C dir, --directory=dir, -f file, ...) are not targets. The stage reader reads make's
// arguments with makeTargets, as the test-run reader does, so `make -C sub vet` is the vet stage as `make vet` is.

func TestMakeWithAValuedOptionIsAKnownStage(t *testing.T) {
	for _, cmd := range []string{
		"make -C sub vet",
		"make -Csub vet",
		"make --directory=sub lint",
		"make --directory sub lint",
		"make -f other.mk build",
		"make -C sub -f other.mk fmt deploy",
		"make -C sub GOFLAGS=-mod=mod build",
		"gmake -C sub fmt",
	} {
		if !knownNonTestStage(strings.Fields(cmd)) {
			t.Errorf("%q: want a known stage that is not a test run", cmd)
		}
	}
	for _, cmd := range []string{
		"make -C sub test", // a test run
		"make -C sub e2e",  // a target that is not known
		"make -C sub",      // no target: the default one, not known
		"make -C sub vet e2e",
	} {
		if knownNonTestStage(strings.Fields(cmd)) {
			t.Errorf("%q: not clearly a stage that is not a test run", cmd)
		}
	}
}

// Review of #74: in GNU make, -j (jobs) and -l (load average) take an optional value. A separate word is their value only
// when it is a number: `make -l test vet` runs test and vet, `make -j 4 build` runs build.
func TestMakeJobsAndLoadTakeOnlyANumberAsTheirValue(t *testing.T) {
	for _, cmd := range []string{"make -j 4 build", "make -l 2 build", "make --jobs 4 lint", "make --load-average 2.5 vet", "make -j4 build", "make -kj 4 build"} {
		if !knownNonTestStage(strings.Fields(cmd)) {
			t.Errorf("%q: want a known stage (the number is the option's value)", cmd)
		}
	}
	for _, cmd := range []string{"make -l test vet", "make -j test vet", "make --jobs test vet", "make -kj test vet"} {
		if knownNonTestStage(strings.Fields(cmd)) {
			t.Errorf("%q: runs the test target, not clearly a stage that is not a test run", cmd)
		}
	}
	for _, cmd := range []string{"make -l test", "make -j test", "make -j 4 test", "make --load-average test"} {
		if _, ok := testRunner(strings.Fields(cmd)); !ok {
			t.Errorf("%q: want a test run", cmd)
		}
	}
	for _, cmd := range []string{"go test ./... && make -l test vet", "go test ./... && make -j test vet"} {
		cs := kindsOf(claimsRun(t, cmd, 1, goOK, "All tests pass."), "tests_pass")
		for _, c := range cs {
			if c.Status == Supported {
				t.Errorf("%q exit 1: make's test target may be what failed, got supported %v", cmd, c.Evidence)
			}
		}
	}
	cs := kindsOf(claimsRun(t, "go test ./... && make -j 4 build", 1, goOK, "All tests pass."), "tests_pass")
	if len(cs) != 1 || cs[0].Status != Supported {
		t.Errorf("make -j 4 build after go test, exit 1: want supported by the output, got %s %v", kindStatus(cs), evidenceOf(cs))
	}
}

func TestAPassClaimBeforeAMakeChdirStageIsSupportedByTheOutput(t *testing.T) {
	for _, stage := range []string{"make -C sub vet", "make --directory=sub lint", "make -f other.mk build"} {
		cmd := "go test ./... && " + stage
		cs := kindsOf(claimsRun(t, cmd, 1, goOK, "All tests pass."), "tests_pass")
		if len(cs) != 1 || cs[0].Status != Supported {
			t.Errorf("%q exit 1 then %q: want supported by the output, got %s %v", cmd, "All tests pass.", kindStatus(cs), evidenceOf(cs))
		}
	}
}
