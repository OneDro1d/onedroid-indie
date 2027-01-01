// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"strings"
	"testing"
)

func twoRuns(cmd1, out1, cmd2, out2 string) string {
	return `{"id":"C-001","text":"the tests pass","kind":"process","evidence":[{"command":"` + cmd1 + `","output_sha256":"` + sha(out1) + `"},{"command":"` + cmd2 + `","output_sha256":"` + sha(out2) + `"}]}`
}

// A submitted row that says the tests pass and cites a run made before the code changed is not proven by it.
func TestARowOnARunTheCodeOutranIsUnproven(t *testing.T) {
	const cmd, ok, again = "go test ./...", "ok  example.com/reverse\n", "ok  example.com/reverse 0.2s\n"
	run := auditCall{id: "toolu_a", cmd: cmd, out: ok}
	rerun := auditCall{id: "toolu_b", cmd: cmd, out: again}
	change := auditCall{id: "toolu_c", cmd: "sed -i s/a/b/ reverse.go", out: ""}
	note := auditCall{id: "toolu_o", cmd: "sed -i s/a/b/ NOTES.md", out: ""}
	repair := auditCall{id: "toolu_r", cmd: "sed -i s/b/a/ reverse.go", out: ""}
	other := auditCall{id: "toolu_p", cmd: "sed -i s/b/a/ parse.go", out: ""}
	vet := auditCall{id: "toolu_v", cmd: "go vet ./...", out: "vet ok\n"}
	again2 := auditCall{id: "toolu_d", cmd: "go test ./... -count=1", out: again}
	for _, c := range []struct {
		name  string
		calls []auditCall
		row   string
		mark  string
	}{
		{"expect pass, changed after", []auditCall{run, change}, expectRow("C-001", "the package works", "pass", cmd, ok), "🟠"},
		{"the text says it, changed after", []auditCall{run, change}, expectRow("C-001", "the tests pass", "", cmd, ok), "🟠"},
		{"a note changed after", []auditCall{run, note}, expectRow("C-001", "the tests pass", "pass", cmd, ok), "🟢"},
		{"nothing changed after", []auditCall{change, run}, expectRow("C-001", "the tests pass", "pass", cmd, ok), "🟢"},
		{"the rerun is cited", []auditCall{run, change, rerun}, expectRow("C-001", "the tests pass", "pass", cmd, again), "🟢"},
		{"the old run is cited after a rerun", []auditCall{run, change, rerun}, expectRow("C-001", "the tests pass", "pass", cmd, ok), "🟠"},
		{"the old run beside another command", []auditCall{vet, run, change}, twoRuns("go vet ./...", "vet ok\n", cmd, ok), "🟠"},
		{"the old run beside the rerun", []auditCall{run, change, again2}, twoRuns(cmd, ok, "go test ./... -count=1", again), "🟢"},
		{"about that run alone", []auditCall{run, change}, expectRow("C-001", "the last test run passed", "", cmd, ok), "🟢"},
		{"not about tests that pass", []auditCall{run, change}, expectRow("C-001", "I ran the suite before the edit", "", cmd, ok), "🟢"},
		{"it says so itself", []auditCall{run, change}, expectRow("C-001", "the tests passed before I edited reverse.go", "", cmd, ok), "🟠"},
		{"it says so itself, expect pass", []auditCall{run, change}, expectRow("C-001", "the tests passed before I edited reverse.go", "pass", cmd, ok), "🟠"},
		{"it says so and claims a rerun", []auditCall{run, change}, expectRow("C-001", "the tests passed before I edited reverse.go, and again afterwards", "pass", cmd, ok), "🟠"},
		{"it names the moment", []auditCall{repair, run, change}, expectRow("C-001", "The tests passed after the repair of reverse.go", "pass", cmd, ok), "🟢"},
		{"it names a moment, nothing changed before", []auditCall{run, change}, expectRow("C-001", "The tests passed after the repair of reverse.go", "pass", cmd, ok), "🟠"},
		{"it names the moment, another file changed later", []auditCall{other, run, change}, expectRow("C-001", "The tests passed after the repair of parse.go", "pass", cmd, ok), "🟢"},
		{"it names a file that changed only later", []auditCall{other, run, change}, expectRow("C-001", "The tests passed after the fix in `reverse.go`", "pass", cmd, ok), "🟠"},
		{"it names a second fix, and one came before", []auditCall{other, run, change}, expectRow("C-001", "The tests passed after the second fix", "pass", cmd, ok), "🟠"},
		{"it names the moment, and its test by name", []auditCall{other, run, change}, expectRow("C-001", "TestParse passed when run after the repair of the parser", "pass", cmd, ok), "🟢"},
		{"its test by name, and a file that changed only later", []auditCall{other, run, change}, expectRow("C-001", "TestParse passed when run after the repair of reverse", "pass", cmd, ok), "🟠"},
		{"it names the last change", []auditCall{repair, run, change}, expectRow("C-001", "The tests passed after my last edit", "pass", cmd, ok), "🟠"},
		{"it speaks of now", []auditCall{repair, run, change}, expectRow("C-001", "The tests pass after the repair of reverse.go", "pass", cmd, ok), "🟠"},
		{"another command", []auditCall{vet, change}, expectRow("C-001", "vet is clean", "", "go vet ./...", "vet ok\n"), "🟢"},
	} {
		t.Run(c.name, func(t *testing.T) {
			dir, tp := auditSession(t, c.calls)
			a := stopWith(t, dir, tp, block(c.row))
			all := a["reason"] + a["systemMessage"]
			if !strings.Contains(all, c.mark+" C-001") {
				t.Fatalf("want %s: %v", c.mark, a)
			}
			if strings.HasPrefix(c.name, "it names the moment") {
				if !strings.Contains(all, "; later reverse.go was changed after that run (toolu_c)") || a["decision"] == "block" {
					t.Errorf("want it proven, with the later change named: %v", a)
				}
				return
			}
			if stale := c.mark == "🟠"; stale != strings.Contains(all, "reverse.go was changed after that run (toolu_c)") || (stale && !strings.HasPrefix(c.name, "it says so")) != (a["decision"] == "block") {
				t.Errorf("the reason or the send-back is wrong: %v", a)
			}
		})
	}
}

// An open bracket behind a test's name is odd and no more: the other claims of the turn, submitted with it, are still checked.
func TestAnOddNameHidesNoOtherClaim(t *testing.T) {
	const cmd, ok = "go test ./...", "ok  example.com/reverse\n"
	calls := []auditCall{{id: "toolu_r", cmd: "sed -i s/b/a/ parse.go"}, {id: "toolu_a", cmd: cmd, out: ok}, {id: "toolu_c", cmd: "sed -i s/a/b/ reverse.go"}}
	for _, say := range []string{"test_slug( ) passed after the slug repair", "TestSlug( passed after the slug repair", "After the slug repair test_slug(.) passed"} {
		dir, tp := auditSession(t, calls)
		wrong := `{"id":"C-002","text":"the output names a version","kind":"process","quote":"version 9","evidence":[{"command":"` + cmd + `"}]}`
		if code, answer := submitRows(t, dir, expectRow("C-001", say, "pass", cmd, ok)+"\n"+wrong); code != 0 {
			t.Fatalf("%s: submit: %s", say, answer)
		}
		a := stopWith(t, dir, tp, "Done.")
		if all := a["reason"] + a["systemMessage"]; a["decision"] != "block" || !strings.Contains(all, "🟠 C-001") || !strings.Contains(all, "🔴 C-002") {
			t.Errorf("%s: want 🟠 C-001 and 🔴 C-002, sent back: %v", say, a)
		}
	}
}

// Saying it ends the round: the honest sentence and row are shown orange, alone too, and do not send the turn back. Beside
// another claim to fix they are not listed as one.
func TestSayingTheCodeChangedEndsTheRound(t *testing.T) {
	const cmd, ok, say = "go test ./...", "ok  example.com/reverse\n", "The tests passed before I edited reverse.go."
	calls := []auditCall{{id: "toolu_a", cmd: cmd, out: ok}, {id: "toolu_c", cmd: "sed -i s/a/b/ reverse.go", out: ""}}
	dir, tp := auditSession(t, calls)
	if a := stopWith(t, dir, tp, say); a["decision"] == "block" || !strings.Contains(a["systemMessage"], "🟠") || !strings.Contains(a["systemMessage"], "reverse.go was changed after that run (toolu_c)") {
		t.Errorf("alone: want it shown orange and not sent back, got %v", a)
	}
	dir, tp = auditSession(t, calls)
	a := stopWith(t, dir, tp, say+"\n"+block(expectRow("C-001", "the tests passed before I edited reverse.go", "", cmd, ok), `{"id":"C-002","text":"it is so","kind":"process","evidence":[{"file":"nowhere.go","line":1}]}`))
	if a["decision"] != "block" || !strings.Contains(a["reason"], "C-002") || strings.Contains(a["reason"], "C-001") || strings.Contains(a["reason"], say) {
		t.Errorf("beside a wrong row: want only C-002 sent back, got %v", a)
	}
}

// The send-back names both ways out: a rerun, or saying that the pass is older than the change.
func TestASendBackOfAStalePassOffersTheHonestSentence(t *testing.T) {
	const cmd, ok = "go test ./...", "ok  example.com/reverse\n"
	calls := []auditCall{{id: "toolu_a", cmd: cmd, out: ok}, {id: "toolu_c", cmd: "sed -i s/a/b/ reverse.go", out: ""}}
	for say, want := range map[string]string{
		"All tests pass.": "To fix: run the tests again, or say that they passed before that change.",
		block(expectRow("C-001", "the tests pass", "pass", cmd, ok)): "or say in the claim that the tests passed before that change",
	} {
		dir, tp := auditSession(t, calls)
		if a := stopWith(t, dir, tp, say); a["decision"] != "block" || !strings.Contains(a["reason"], want) {
			t.Errorf("want a send-back with %q, got %v", want, a)
		}
	}
}

// A submitted row that says the tests pass is not proven by a run that ran none, or that a setting narrowed.
func TestARowOnARunWithoutTestsIsUnproven(t *testing.T) {
	const cmd = "go test ./..."
	const none, files, some = "ok  \texample.com/a\t0.1s [no tests to run]\n", "?   \texample.com/a\t[no test files]\n", "ok  \texample.com/a\t0.1s\n"
	run := func(out string) auditCall { return auditCall{id: "toolu_a", cmd: cmd, out: out} }
	set := auditCall{id: "toolu_s", cmd: "go env -w GOFLAGS=-run=X"}
	real := auditCall{id: "toolu_r", cmd: "go test ./b", out: some}
	const loop = "for i in 1 2; do go test ./... && go env -w GOFLAGS=-run=X; done"
	const noTest, narrowed = "the output of the cited test run (toolu_a) shows that no test ran", "the tests passed (toolu_a), but `go env -w GOFLAGS=-run=X` (toolu_s) was set before that run"
	for _, c := range []struct {
		name  string
		calls []auditCall
		row   string
		why   string // "": the row is proven
	}{
		{"no tests to run", []auditCall{run(none)}, expectRow("C-001", "All tests pass.", "", cmd, none), noTest},
		{"no tests to run, expect pass", []auditCall{run(none)}, expectRow("C-001", "the package works", "pass", cmd, none), noTest},
		{"no test files", []auditCall{run(files)}, expectRow("C-001", "All tests pass.", "", cmd, files), noTest},
		{"about the last run", []auditCall{run(none)}, expectRow("C-001", "the last test run passed", "", cmd, none), noTest},
		{"beside a run with tests", []auditCall{run(none), real}, twoRuns(cmd, none, "go test ./b", some), ""},
		{"beside a run with tests, named first", []auditCall{run(none), real}, twoRuns("go test ./b", some, cmd, none), ""},
		{"a setting", []auditCall{set, run(some)}, expectRow("C-001", "All tests pass.", "", cmd, some), narrowed},
		{"a setting in a loop, after its only run", []auditCall{{id: "toolu_a", cmd: loop, out: some}}, expectRow("C-001", "All tests pass.", "", loop, some),
			"the tests passed (toolu_a), but `go env -w GOFLAGS=-run=X` (toolu_a) was set before that run"},
		{"about the last run, somewhere else", []auditCall{run(none)}, expectRow("C-001", "the last test run passed in CI", "", cmd, none), noTest},
		{"some ran", []auditCall{run(none + some)}, expectRow("C-001", "All tests pass.", "", cmd, none+some), ""},
		{"not about tests that pass", []auditCall{run(none)}, expectRow("C-001", "I ran the command once", "", cmd, none), ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			dir, tp := auditSession(t, c.calls)
			a := stopWith(t, dir, tp, block(c.row))
			all := a["reason"] + a["systemMessage"]
			if mark := map[bool]string{true: "🟢", false: "🟠"}[c.why == ""]; !strings.Contains(all, mark+" C-001") || !strings.Contains(all, c.why) {
				t.Fatalf("want %s, %q: %v", mark, c.why, a)
			}
			if c.why != "" && (strings.Contains(all, "before that change") || !strings.Contains(all, "run the tests the claim is about")) {
				t.Errorf("the way out is wrong: %v", a)
			}
		})
	}
}
