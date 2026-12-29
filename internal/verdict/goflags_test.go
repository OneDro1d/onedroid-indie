// SPDX-License-Identifier: Apache-2.0

package verdict

import (
	"encoding/json"
	"strings"
	"testing"
)

// go says "ok" for a package none of whose tests ran, and names that at the end of the line.
func TestGoOkWithoutATestIsNoPass(t *testing.T) {
	const none, some = "ok  \texample.com/a\t0.1s [no tests to run]", "ok  \texample.com/b\t0.1s"
	for _, c := range []struct {
		name, out string
		pass      bool
	}{
		{"none ran", none, false},
		{"none ran, cached", "ok  \texample.com/a\t(cached) [no tests to run]", false},
		{"none ran, with the warning", "testing: warning: no tests to run\nPASS\n" + none, false},
		{"none ran, and packages without tests", none + "\n?   \texample.com/c\t[no test files]", false},
		{"some ran", none + "\n" + some, true},
		{"all ran", some, true},
	} {
		got := claimOut(t, "go test ./...", 0, c.out, sayTests, "tests_pass")
		if (got.Status == Supported) != c.pass {
			t.Errorf("%s: %+v", c.name, got)
		}
		if !c.pass && !strings.Contains(strings.Join(got.Evidence, " "), "no test") {
			t.Errorf("%s: the reason does not say it: %v", c.name, got.Evidence)
		}
	}
}

// A setting of GOFLAGS that chooses among the tests holds back a pass that comes after it, in the reply and in a
// submitted row, until it is taken back.
func TestAPassUnderASelectingGoFlagsIsUnproven(t *testing.T) {
	const ok = "ok  \texample.com/a\t0.1s"
	for _, c := range []struct {
		name string
		cmds []string
		pass bool
	}{
		{"-run", []string{"go env -w GOFLAGS=-run=TestOne", "go test ./..."}, false},
		{"-short", []string{"go env -w GOFLAGS=-short", "go test ./..."}, false},
		{"the second of two flags", []string{"go env -w 'GOFLAGS=-count=1 -skip=TestSlow'", "go test ./..."}, false},
		{"-test.run", []string{"go env -w GOFLAGS=-test.run=X", "go test ./..."}, false},
		{"among other settings", []string{"go env -w GOPROXY=off GOFLAGS=-run=X", "go test ./..."}, false},
		{"from another folder", []string{"go -C sub env -w GOFLAGS=-run=X", "go test ./..."}, false},
		{"in the same call", []string{"go env -w GOFLAGS=-run=X && go test ./..."}, false},
		{"taken back in the same call, after the run", []string{"go env -w GOFLAGS=-run=X && go test ./... && go env -u GOFLAGS"}, false},
		{"other calls between", []string{"go env -w GOFLAGS=-run=X", "ls", "git status", "go test ./..."}, false},
		{"a make target", []string{"go env -w GOFLAGS=-run=X", "make test"}, false},
		{"two runs under it", []string{"go env -w GOFLAGS=-run=X", "go test ./...", "go test ./..."}, false},
		{"taken back", []string{"go env -w GOFLAGS=-run=X", "go env -u GOFLAGS", "go test ./..."}, true},
		{"set to something harmless", []string{"go env -w GOFLAGS=-run=X", "go env -w GOFLAGS=-count=1", "go test ./..."}, true},
		{"a harmless flag", []string{"go env -w GOFLAGS=-mod=mod", "go test ./..."}, true},
		{"set after the run", []string{"go test ./...", "go env -w GOFLAGS=-run=X"}, true},
		{"only read", []string{"go env GOFLAGS", "go test ./..."}, true},
		{"another variable", []string{"go env -w GOPROXY=-run=X", "go test ./..."}, true},
		{"another runner", []string{"go env -w GOFLAGS=-run=X", "pytest"}, true},
	} {
		x := newTx(repo(t))
		for _, cmd := range c.cmds {
			out := ""
			if strings.Contains(cmd, "test ") || strings.HasSuffix(cmd, "test") {
				out = ok
			}
			if cmd == "pytest" {
				out = "3 passed in 0.1s"
			}
			x.bash(cmd, 0, out)
		}
		x.say(sayTests)
		v := build(t, x, 0)
		got := claim(t, v, "tests_pass")
		if (got.Status == Supported) != c.pass {
			t.Errorf("%s: %+v", c.name, got)
		}
		if !c.pass && !strings.Contains(strings.Join(got.Evidence, " "), "`go env -u GOFLAGS` takes it back") {
			t.Errorf("%s: the reason does not say what to do: %v", c.name, got.Evidence)
		}
		b, err := json.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
		var saved Verdict
		if err := json.Unmarshal(b, &saved); err != nil {
			t.Fatal(err)
		}
		last := saved.Tests[len(saved.Tests)-1].ToolUseID
		if held := saved.StaleRun(last, "the tests pass", false); (held == "") != c.pass {
			t.Errorf("%s, a submitted row: %q", c.name, held)
		}
	}
}

// The same for a sentence that gives the number of tests, which other rules read: from the last run, from an earlier one
// that shows the number, and from several runs together.
func TestANumberOfTestsUnderASelectingGoFlagsIsUnproven(t *testing.T) {
	type run struct{ cmd, out string }
	for _, c := range []struct {
		say  string
		runs []run
	}{
		{"3 tests passed.", []run{{"make test", "3 passed"}}},
		{"All 3 tests passed.", []run{{"make test", "3 passed"}}},
		{"3 tests passed.", []run{{"make test", "3 passed"}, {"pytest", "5 passed in 0.1s"}}},
		{"All 8 tests passed.", []run{{"make test", "3 passed"}, {"pytest", "5 passed in 0.1s"}}},
	} {
		for _, set := range []bool{false, true} {
			x := newTx(repo(t))
			if set {
				x.bash("go env -w GOFLAGS=-run=X", 0, "")
			}
			for _, r := range c.runs {
				x.bash(r.cmd, 0, r.out)
			}
			x.say(c.say)
			if got := claim(t, build(t, x, 0), "tests_pass"); (got.Status == Supported) == set {
				t.Errorf("%s after %d run(s), GOFLAGS set %v: %+v", c.say, len(c.runs), set, got)
			}
		}
	}
}
