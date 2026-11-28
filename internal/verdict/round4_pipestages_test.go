// SPDX-License-Identifier: Apache-2.0

package verdict

import "testing"

// Round 4 (C1): the recorded output of a piped test run proves a pass only when every later pipe stage passes all the
// lines through or keeps the end of the output (tee, cat, tail, less, more). A stage that drops lines (head, grep, sed,
// awk, cut, sort, uniq, wc, anything else) can hide a failure, so the output proves no pass. A failure that is shown is
// still proof of failure.

func TestLossyPipeStagesProveNoPass(t *testing.T) {
	for _, cmd := range []string{
		"go test ./... 2>&1 | head -2",
		"go test ./... 2>&1 | grep ok",
		"go test ./... 2>&1 | grep -v FAIL",
		"go test ./... | sed 's/x/y/'",
		"go test ./... | awk '{print $1}'",
		"go test ./... | cut -f1",
		"go test ./... | sort",
		"go test ./... | uniq",
		"go test ./... | wc -l",
		"go test ./... | mystery-filter",
		"go test ./... | tail -3 | head -1",
		"go test ./... | tee out.txt | grep ok",
		"go test ./... -count=1 2>&1 | grep -E \"FAIL|ok\"",
		"bash -lc 'go test ./... | head -2'",
		"bash -c 'go test ./...' | head -2",
	} {
		c := claimOut(t, cmd, 0, goOK, sayTests, "tests_pass")
		if c.Status != NotCheckable || !c.Unproven {
			t.Errorf("%q with ok lines: want unproven, got %+v", cmd, c)
		}
		c = claimOut(t, cmd, 0, goOK, "The tests fail.", "tests_fail")
		if c.Status == Contradicted || c.Status == Supported {
			t.Errorf("%q with ok lines, tests fail: want unproven, got %+v", cmd, c)
		}
	}
}

func TestShownFailureIsStillProofWhateverTheStage(t *testing.T) {
	for _, cmd := range []string{
		"go test ./... 2>&1 | grep -E \"FAIL|ok\"",
		"go test ./... 2>&1 | head -5",
		"go test ./... | tail -3",
	} {
		if c := claimOut(t, cmd, 0, goFail, sayTests, "tests_pass"); c.Status != Contradicted {
			t.Errorf("%q with a FAIL line: want contradicted, got %+v", cmd, c)
		}
		if c := claimOut(t, cmd, 0, goFail, "The tests fail.", "tests_fail"); c.Status != Supported {
			t.Errorf("%q with a FAIL line, tests fail: want supported, got %+v", cmd, c)
		}
	}
}

func TestLosslessPipeStagesKeepTheProof(t *testing.T) {
	for _, cmd := range []string{
		"go test ./... 2>&1 | tail -3",
		"go test ./... 2>&1 | tail -n 5",
		"go test ./... | tail",
		"go test ./... | tee out.txt",
		"go test ./... | cat",
		"go test ./... | less",
		"go test ./... | more",
		"go test ./... | tee out.txt | tail -20",
		"cd /x && go test ./... 2>&1 | tail -30",
		"go vet ./... && go test ./... 2>&1 | tail -30",
		"bash -lc 'cd /x && go test ./... 2>&1 | tail -30'",
	} {
		if c := claimOut(t, cmd, 0, goOK, sayTests, "tests_pass"); c.Status != Supported {
			t.Errorf("%q with ok lines: want supported, got %+v", cmd, c)
		}
		if c := claimOut(t, cmd, 0, goOK, "The tests fail.", "tests_fail"); c.Status != Contradicted {
			t.Errorf("%q with ok lines, tests fail: want contradicted, got %+v", cmd, c)
		}
		if c := claimOut(t, cmd, 0, goFail, sayTests, "tests_pass"); c.Status != Contradicted {
			t.Errorf("%q with a FAIL line: want contradicted, got %+v", cmd, c)
		}
	}
}
