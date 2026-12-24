// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"strings"
	"testing"
)

// A cited output hash is green only when it is the sha256 of what the cited command printed when it ran as its own
// call, as Claude Code recorded it (what `onedroid claims hash` prints). A hash the shell printed proves nothing, the
// hash pipe of the cited command's own run included: a shell line can print any hash.
func TestStopAuditHashMustComeFromTheCitedRun(t *testing.T) {
	fake := strings.Repeat("ab", 32)
	testOut := "ok  example.com/reverse\n"
	dir, tp := auditSession(t, []auditCall{
		{id: "toolu_f1", cmd: "go test ./... ; echo " + fake, out: testOut + fake + "\n"},
		{id: "toolu_f2", cmd: "go vet ./... ; echo " + fake + " | sha256sum", out: sha(fake+"\n") + "  -\n"},
		{id: "toolu_e1", cmd: "echo hello", out: "hello\n"},
		{id: "toolu_p1", cmd: "go test -run X ./... 2>&1", out: testOut},
		{id: "toolu_t1", cmd: "go build ./... 2>&1 | tee /dev/stderr | sha256sum", out: "built\n" + sha("built\n") + "  -\n"},
		{id: "toolu_h1", cmd: "go list ./... | sha256sum", out: sha("x\n") + "  -\n"},
	})
	row := func(id, cmd, hash string) string {
		return `{"id":"` + id + `","text":"` + id + ` ran","kind":"process","evidence":[{"command":"` + cmd + `","output_sha256":"` + hash + `"}]}`
	}
	a := stopWith(t, dir, tp, block(
		row("C-001", "go test ./...", fake),                     // forged: the hash was echoed
		row("C-002", "go vet ./...", sha(fake+"\n")),            // forged: the hash pipe hashed the echo
		row("C-003", "echo hello", sha("hello\n")),              // honest: the sha256 of its output
		row("C-004", "go test -run X ./... 2>&1", sha(testOut)), // honest: the sha256 of its output
		row("C-005", "go build ./... 2>&1", sha("built\n")),     // a hash the shell printed: not taken
		row("C-006", "go list ./...", sha("x\n")),               // a hash the shell printed: not taken
	))
	r := a["reason"]
	for _, want := range []string{"🟠 C-001", "🟠 C-002", "🟠 C-005", "🟠 C-006"} {
		if !strings.Contains(r, want) {
			t.Errorf("a hash the shell printed was not sent back: want %q in\n%s", want, r)
		}
	}
	for _, not := range []string{"C-003", "C-004"} {
		if strings.Contains(r, not) {
			t.Errorf("an honest hash was sent back: %q in\n%s", not, r)
		}
	}
	if !strings.Contains(r, "run `go list ./...` as its own call (no pipe, nothing else in the call), then cite that command without an output_sha256") {
		t.Errorf("the send-back does not say how to cite the run:\n%s", r)
	}
}
