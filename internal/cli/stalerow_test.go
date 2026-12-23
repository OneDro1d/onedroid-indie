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
		{"another command", []auditCall{vet, change}, expectRow("C-001", "vet is clean", "", "go vet ./...", "vet ok\n"), "🟢"},
	} {
		t.Run(c.name, func(t *testing.T) {
			dir, tp := auditSession(t, c.calls)
			a := stopWith(t, dir, tp, block(c.row))
			all := a["reason"] + a["systemMessage"]
			if !strings.Contains(all, c.mark+" C-001") {
				t.Fatalf("want %s: %v", c.mark, a)
			}
			if stale := c.mark == "🟠"; stale != strings.Contains(all, "reverse.go was changed after that run (toolu_c)") || stale != (a["decision"] == "block") {
				t.Errorf("the reason or the send-back is wrong: %v", a)
			}
		})
	}
}
