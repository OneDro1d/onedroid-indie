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

func TestAPassClaimBeforeAMakeChdirStageIsSupportedByTheOutput(t *testing.T) {
	for _, stage := range []string{"make -C sub vet", "make --directory=sub lint", "make -f other.mk build"} {
		cmd := "go test ./... && " + stage
		cs := kindsOf(claimsRun(t, cmd, 1, goOK, "All tests pass."), "tests_pass")
		if len(cs) != 1 || cs[0].Status != Supported {
			t.Errorf("%q exit 1 then %q: want supported by the output, got %s %v", cmd, "All tests pass.", kindStatus(cs), evidenceOf(cs))
		}
	}
}
