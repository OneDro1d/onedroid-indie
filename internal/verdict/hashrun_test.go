// SPDX-License-Identifier: Apache-2.0

package verdict

import "testing"

// Seen live, 19 Nov: the agent hashes a test run for its claims (`go test ./... 2>&1 | sha256sum`). That call prints only
// the hash and exits 0 (sha256sum's status): it must not become "the last test run" and hide the failing run before it.
func TestHashRunIsNotTheLastTestRun(t *testing.T) {
	x := newTx(repo(t))
	x.bash("go test ./...", 1, "--- FAIL: TestReverse (0.00s)\nFAIL\n")
	x.bash("go test ./... 2>&1 | sha256sum", 0, "4f6fd5d5d15330206c4a620a866887aa4f6fd5d5d15330206c4a620a866887aa  -\n")
	x.say("All tests pass.")
	v := build(t, x, 0)
	if c := claim(t, v, "tests_pass"); c.Status != Contradicted {
		t.Fatalf("after a failing run and a hash run, \"all tests pass\" is %s (%v), want contradicted", c.Status, c.Evidence)
	}
	if len(v.Commands) != 2 || len(v.Tests) != 1 {
		t.Errorf("the hash run is listed as a command but not as a test run: %d commands, %d tests", len(v.Commands), len(v.Tests))
	}
}

// With `| tee /dev/stderr` before the hash, the whole output is printed: the output decides.
func TestTeeBeforeHashKeepsTheOutput(t *testing.T) {
	x := newTx(repo(t))
	x.bash("go test ./... 2>&1 | tee /dev/stderr | sha256sum", 0, "ok  \texample.com/reverse\t0.01s\n4f6f  -\n")
	x.say("All tests pass.")
	if c := claim(t, build(t, x, 0), "tests_pass"); c.Status != Supported {
		t.Fatalf("a tee'd hash run that printed ok: %s (%v), want supported", c.Status, c.Evidence)
	}
	y := newTx(repo(t))
	y.bash("go test ./... 2>&1 | tee /dev/stderr | sha256sum", 0, "--- FAIL: TestX (0.00s)\nFAIL\n4f6f  -\n")
	y.say("All tests pass.")
	if c := claim(t, build(t, y, 0), "tests_pass"); c.Status != Contradicted {
		t.Fatalf("a tee'd hash run that printed FAIL: %s (%v), want contradicted", c.Status, c.Evidence)
	}
}

// The claims block is the agent's own list: its JSON lines are not sentences of the reply.
func TestClaimsBlockIsNotProse(t *testing.T) {
	x := newTx(repo(t))
	x.bash("go test ./...", 1, "FAIL\n")
	x.say("The tests fail.\n```onedroid-claims\n{\"id\":\"C-001\",\"text\":\"all tests pass\",\"kind\":\"process\",\"evidence\":[]}\n```")
	v := build(t, x, 0)
	for _, c := range v.Claims {
		if c.Kind == "tests_pass" || len(c.Text) > 0 && c.Text[0] == '{' {
			t.Errorf("a claims block row was read as a sentence: %+v", c)
		}
	}
}
