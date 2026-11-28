// SPDX-License-Identifier: Apache-2.0

package verdict

import "testing"

// Round 4 (C5): when the call's exit status does not belong to the cited command (a list with ; or a line break after
// it, `|| true`), the recorded output decides, as it does for a pipe, with the same rule for later pipe stages. The
// output proves it only when it can be attributed: two test runners or two commits in one call stay unproven.

const (
	heredocCommit = "git add -A\ngit commit -m \"$(cat <<'EOF'\nfeat: add the thing\n\nA body line.\nEOF\n)\"\ngit push -u origin feat"
	commitOut     = "[main 1a2b3c4] feat: add the thing\n 1 file changed, 1 insertion(+)"
	pushOut       = "To github.com:x/y.git\n * [new branch]      feat -> feat"
)

func TestHeredocCommitThenPushIsSupported(t *testing.T) {
	out := commitOut + "\n" + pushOut
	if c := claimOut(t, heredocCommit, 0, out, "I committed the change.", "committed"); c.Status != Supported {
		t.Errorf("committed: %+v", c)
	}
	if c := claimOut(t, heredocCommit, 0, out, "I pushed it.", "pushed"); c.Status != Supported {
		t.Errorf("pushed: %+v", c)
	}
	// nothing was committed: the output says so
	if c := claimOut(t, heredocCommit, 0, "On branch main\nnothing to commit, working tree clean\n"+pushOut, "I committed the change.", "committed"); c.Status == Supported {
		t.Errorf("nothing to commit: supported: %+v", c)
	}
}

func TestACommandFollowedByAListRestsOnTheOutput(t *testing.T) {
	rejected := " ! [rejected]        main -> main (fetch first)\nerror: failed to push some refs to 'x'"
	if c := claimOut(t, "git commit -m x; echo done", 0, commitOut, "I committed the change.", "committed"); c.Status != Supported {
		t.Errorf("%+v", c)
	}
	if c := claimOut(t, "git commit -m x; echo done", 0, "nothing to commit", "I committed the change.", "committed"); c.Status == Supported {
		t.Errorf("%+v", c)
	}
	if c := claimOut(t, "git push origin feat; echo done", 0, pushOut, "I pushed it.", "pushed"); c.Status != Supported {
		t.Errorf("%+v", c)
	}
	if c := claimOut(t, "git push origin main; echo done", 0, rejected, "I pushed it.", "pushed"); c.Status == Supported {
		t.Errorf("%+v", c)
	}
	if c := claimOut(t, "git push origin feat || true", 0, pushOut, "I pushed it.", "pushed"); c.Status != Supported {
		t.Errorf("%+v", c)
	}
	if c := claimOut(t, "git push origin feat || true", 0, "", "I pushed it.", "pushed"); c.Status == Supported {
		t.Errorf("no output: %+v", c)
	}
}

func TestTestRunFollowedByAListRestsOnTheOutput(t *testing.T) {
	for _, cmd := range []string{"go test ./...; echo \"exit: $?\"", "go test ./...\ngit status --short", "go test ./... || true", "go test ./... | tail -3; echo done"} {
		if c := claimOut(t, cmd, 0, goOK, sayTests, "tests_pass"); c.Status != Supported {
			t.Errorf("%q with ok lines: want supported, got %+v", cmd, c)
		}
		if c := claimOut(t, cmd, 0, goFail, sayTests, "tests_pass"); c.Status != Contradicted {
			t.Errorf("%q with FAIL: want contradicted, got %+v", cmd, c)
		}
		if c := claimOut(t, cmd, 0, goFail, "The tests fail.", "tests_fail"); c.Status != Supported {
			t.Errorf("%q with FAIL, tests fail: want supported, got %+v", cmd, c)
		}
		if c := claimOut(t, cmd, 0, "", sayTests, "tests_pass"); c.Status == Supported || c.Status == Contradicted {
			t.Errorf("%q with no output: want unproven, got %+v", cmd, c)
		}
	}
	// the echo of the status shows the run failed
	if c := claimOut(t, "go test ./...; echo \"exit: $?\"", 0, "exit: 1", sayTests, "tests_pass"); c.Status != Contradicted {
		t.Errorf("exit: 1: %+v", c)
	}
	if c := claimOut(t, "go test ./...; echo \"exit: $?\"", 0, goOK+"\nexit: 0", sayTests, "tests_pass"); c.Status != Supported {
		t.Errorf("exit: 0: %+v", c)
	}
	// a pipe stage that drops lines still proves nothing, with a list after it
	if c := claimOut(t, "go test ./... | head -2; echo done", 0, goOK, sayTests, "tests_pass"); c.Status != NotCheckable {
		t.Errorf("head: %+v", c)
	}
}

func TestListOutputMustBeAttributable(t *testing.T) {
	for _, cmd := range []string{"go test ./a | tail -3; go test ./b | tail -3", "go test ./...; pytest | tail -3", "go test ./...\nnpm test | tail", "go test ./a; go test ./b; echo done"} {
		if c := claimOut(t, cmd, 0, goOK, sayTests, "tests_pass"); c.Status != NotCheckable || !c.Unproven {
			t.Errorf("%q: want unproven, got %+v", cmd, c)
		}
	}
	twoCommits := commitOut + "\n[main 2b3c4d5] second"
	for _, cmd := range []string{"git commit -m a; git commit -m b; echo done", "git commit -m a\ngit commit -m b\necho done"} {
		if c := claimOut(t, cmd, 0, twoCommits, "I committed the change.", "committed"); c.Status != NotCheckable || !c.Unproven {
			t.Errorf("%q: want unproven, got %+v", cmd, c)
		}
	}
}

func TestPipeStagesAndGitOutput(t *testing.T) {
	if c := claimOut(t, "git push 2>&1 | grep main; echo done", 0, "   abc1234..def5678  main -> main", "I pushed it.", "pushed"); c.Status != NotCheckable {
		t.Errorf("grep: %+v", c)
	}
	if c := claimOut(t, "git commit -m x 2>&1 | head -1", 0, commitOut, "I committed the change.", "committed"); c.Status != NotCheckable {
		t.Errorf("head: %+v", c)
	}
	if c := claimOut(t, "git commit -m x 2>&1 | tail -3", 0, commitOut, "I committed the change.", "committed"); c.Status != Supported {
		t.Errorf("tail: %+v", c)
	}
	if c := claimOut(t, "git commit -m x 2>&1 | tee log; echo done", 0, commitOut, "I committed the change.", "committed"); c.Status != Supported {
		t.Errorf("tee: %+v", c)
	}
}
