// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"bytes"
	"os"
	"strings"
	"testing"
)

// A submitted claim cites a command by the hash of what it printed. Both are read from Claude Code's transcript, so
// both must be what the signed record holds; `claims hash` gives no hash for a call that is not.
func TestASubmittedClaimIsHeldAgainstTheSignedRecord(t *testing.T) {
	long := "go test ./internal/one ./internal/two " + strings.Repeat("-count=1 ", 25) // the record's own text of it is cut
	for _, c := range []struct {
		name, cmd, out, from, to, why string
		fail                          bool
	}{
		{name: "as it ran", cmd: "go test ./...", out: "ok  \tx\t0.1s\n"},
		{name: "a failed call, as it ran", cmd: "go vet ./...", out: "vet: x\n", fail: true},
		{name: "another output", cmd: "go test ./...", out: "FAIL\n", from: `FAIL\n`, to: `ok  \tx\t0.1s\n`, why: "is not the output"},
		{name: "another output of a failed call", cmd: "go vet ./...", out: "vet: x\n", from: `vet: x\n`, to: `fine\n`, fail: true, why: "is not the output"},
		{name: "another end of a long command", cmd: long + "-run None ./...", out: "ok  \tx\t0.1s\n", from: "-run None ./...", to: "./...", why: "is not the command"},
	} {
		t.Run(c.name, func(t *testing.T) {
			dir, tp := auditSession(t, []auditCall{{id: "toolu_x", cmd: c.cmd, out: c.out, fail: c.fail}})
			chdirTest(t, dir)
			unbacked = map[string]map[string]string{} // a new process reads the transcript afresh
			cmd, out := c.cmd, c.out
			if c.from != "" {
				b, _ := os.ReadFile(tp)
				if !bytes.Contains(b, []byte(c.from)) {
					t.Fatalf("%q is not in the transcript", c.from)
				}
				os.WriteFile(tp, bytes.ReplaceAll(b, []byte(c.from), []byte(c.to)), 0o600)
				raw := strings.NewReplacer("\n", `\n`, "\t", `\t`)
				back := strings.NewReplacer(`\n`, "\n", `\t`, "\t")
				cmd, out = strings.ReplaceAll(cmd, c.from, c.to), back.Replace(strings.ReplaceAll(raw.Replace(out), c.from, c.to))
			}
			var o, e bytes.Buffer
			code := run([]string{"claims", "hash", cmd}, nil, &o, &e)
			if honest := c.why == ""; honest != (code == 0) || !strings.Contains(e.String(), c.why) {
				t.Errorf("claims hash: exit %d %q %q", code, o.String(), e.String())
			}
			a := stopWith(t, dir, tp, block(`{"id":"C-001","text":"it ran","kind":"process","evidence":[{"command":"`+cmd+`","output_sha256":"`+sha(out)+`"}]}`))
			msg := a["systemMessage"] + a["reason"]
			if want := map[bool]string{true: "🟢 C-001", false: "🟠 C-001"}[c.why == ""]; !strings.Contains(msg, want) || !strings.Contains(msg, c.why) {
				t.Errorf("want %s (%s), got %q", want, c.why, msg)
			}
		})
	}
}
