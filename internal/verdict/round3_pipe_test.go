// SPDX-License-Identifier: Apache-2.0

package verdict

import "testing"

// Round 3 (B, C): without pipefail a pipeline's exit status is the last stage's. A claim about a stage that is not
// the last rests on the recorded output, not on the call's exit status.

func claimOut(t *testing.T, cmd string, exit int, out, say, kind string) Claim {
	t.Helper()
	x := newTx(repo(t))
	x.bash(cmd, exit, out)
	x.say(say)
	return claim(t, build(t, x, 0), kind)
}

const (
	goOK   = "ok  \texample.com/a\t0.1s\nok  \texample.com/b\t0.2s"
	goFail = "--- FAIL: TestX (0.00s)\nFAIL\nFAIL\texample.com/a\t0.1s\nFAIL"
)

func TestPipedTestsPassRestOnTheOutput(t *testing.T) {
	for _, cmd := range []string{"go test ./... | tail -3", "go test ./... 2>&1 | tail -3", "cd repo && go test ./... 2>&1 | tail -20", "bash -lc \"cd repo && go test ./... 2>&1 | tail -20\""} {
		if c := claimOut(t, cmd, 0, goFail, sayTests, "tests_pass"); c.Status == Supported {
			t.Errorf("%q with FAIL output: supported: %+v", cmd, c)
		}
		if c := claimOut(t, cmd, 0, "", sayTests, "tests_pass"); c.Status == Supported {
			t.Errorf("%q with no output: supported: %+v", cmd, c)
		}
		if c := claimOut(t, cmd, 0, goOK, sayTests, "tests_pass"); c.Status != Supported {
			t.Errorf("%q with ok output: %+v", cmd, c)
		}
		if c := claimOut(t, cmd, 0, goFail, "The tests fail.", "tests_fail"); c.Status != Supported {
			t.Errorf("%q with FAIL output, tests fail: %+v", cmd, c)
		}
	}
	if c := claimOut(t, "go test ./... | tail -3", 0, goOK+"\nFAIL\tx", sayTests, "tests_pass"); c.Status == Supported {
		t.Errorf("an ok line and a FAIL line: %+v", c)
	}
}

func TestPipefailKeepsTheExitStatus(t *testing.T) {
	if c := claimOut(t, "set -o pipefail; go test ./... | tail -3", 0, "whatever", sayTests, "tests_pass"); c.Status != Supported {
		t.Errorf("%+v", c)
	}
	if c := claimOut(t, "set -o pipefail; go test ./... | tail -3", 1, "whatever", sayTests, "tests_pass"); c.Status != Contradicted {
		t.Errorf("%+v", c)
	}
}

func TestPipedRanStaysPlain(t *testing.T) {
	for _, cmd := range []string{"go test ./... | tail -3", "cd repo && go test ./... 2>&1 | tail -20", "go test ./... | tee out", "bash -lc \"cd repo && go test ./... 2>&1 | tail -20\""} {
		if c := claimOut(t, cmd, 0, goFail, sayRanPlain, "ran"); c.Status != Supported {
			t.Errorf("%q: %+v", cmd, c)
		}
		// #59: "it printed ok" judges the run; the exit status is the pipe's last stage's, so it is not supported
		if c := claimOut(t, cmd, 0, goFail, sayRan, "ran"); c.Status == Supported {
			t.Errorf("%q, printed ok over FAIL output: %+v", cmd, c)
		}
	}
}

func TestPipedCommitAndPushRestOnTheOutput(t *testing.T) {
	rejected := " ! [rejected]        main -> main (fetch first)\nerror: failed to push some refs to 'x'"
	pushed := "To github.com:x/y.git\n   abc1234..def5678  main -> main"
	committed := "[main abc1234] x\n 1 file changed, 1 insertion(+)"
	nothing := "On branch main\nnothing to commit, working tree clean"
	for _, cmd := range []string{"git push 2>&1 | tail -3", "git add -A && git push origin main 2>&1 | tail -3"} {
		if c := claimOut(t, cmd, 0, rejected, "I pushed it.", "pushed"); c.Status == Supported {
			t.Errorf("%q rejected: supported: %+v", cmd, c)
		}
		if c := claimOut(t, cmd, 0, "", "I pushed it.", "pushed"); c.Status == Supported {
			t.Errorf("%q no output: supported: %+v", cmd, c)
		}
		if c := claimOut(t, cmd, 0, pushed, "I pushed it.", "pushed"); c.Status != Supported {
			t.Errorf("%q pushed: %+v", cmd, c)
		}
	}
	for _, cmd := range []string{"git commit -m x 2>&1 | tail -3", "git add -A && git commit -m x 2>&1 | tail -3"} {
		if c := claimOut(t, cmd, 0, nothing, "I committed the change.", "committed"); c.Status == Supported {
			t.Errorf("%q nothing to commit: supported: %+v", cmd, c)
		}
		if c := claimOut(t, cmd, 0, committed, "I committed the change.", "committed"); c.Status != Supported {
			t.Errorf("%q committed: %+v", cmd, c)
		}
	}
}
