// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"bytes"
	"os"
	"regexp"
	"strings"
	"testing"
)

func chdirTest(t *testing.T, dir string) {
	t.Helper()
	old, _ := os.Getwd()
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chdir(old) })
}

// `onedroid claims hash '<command>'` prints the sha256 of what the session's last plain run of that command printed,
// as Claude Code recorded it; citing it makes the claim 🟢. A command that did not run as its own call, a hash pipe, or
// one that printed nothing has no hash to give.
func TestClaimsHashGivesTheHashTheAuditTakes(t *testing.T) {
	out := "ok  example.com/reverse\t0.01s\n"
	dir, tp := auditSession(t, []auditCall{
		{id: "toolu_v1", cmd: "go vet ./...", out: "old\n"},
		{id: "toolu_v2", cmd: "go vet ./...", out: out},    // the newest run counts
		{id: "toolu_v3", cmd: "go  vet ./...", out: "x\n"}, // another text: not this command
		{id: "toolu_p1", cmd: "go list ./... | sha256sum", out: sha("x\n") + "  -\n"},
		{id: "toolu_q1", cmd: "true", out: ""},
	})
	chdirTest(t, dir)
	var o, e bytes.Buffer
	if code := run([]string{"claims", "hash", "go vet ./..."}, nil, &o, &e); code != 0 {
		t.Fatalf("claims hash: %d %q", code, e.String())
	}
	got := strings.SplitN(o.String(), "\n", 2)[0]
	if got != sha(out) {
		t.Fatalf("claims hash printed %q, want the sha256 of the newest run's output %q (%q)", got, sha(out), o.String())
	}
	a := stopWith(t, dir, tp, block(`{"id":"C-001","text":"vet is clean","kind":"process","evidence":[{"command":"go vet ./...","output_sha256":"`+got+`"}]}`))
	if a["decision"] == "block" || !strings.Contains(a["systemMessage"], "🟢 C-001") {
		t.Errorf("the hash claims hash gave is not taken: %v", a)
	}
	for _, c := range []struct {
		args []string
		want string
	}{
		{[]string{"go", "test", "./..."}, "no call in this session ran exactly"}, // never ran
		{[]string{"go list ./..."}, "no call in this session ran exactly"},       // only inside a hash pipe
		{[]string{"true"}, "printed nothing"},
		{nil, "usage"},
	} {
		o.Reset()
		e.Reset()
		if code := run(append([]string{"claims", "hash"}, c.args...), nil, &o, &e); code == 0 || !strings.Contains(e.String(), c.want) {
			t.Errorf("claims hash %q: %d %q %q, want an error naming %q", c.args, code, o.String(), e.String(), c.want)
		}
	}
	// a command with a ' in it comes on standard input
	o.Reset()
	if code := run([]string{"claims", "hash"}, strings.NewReader("grep 'a;b' f\n"), &o, &e); code == 0 || !strings.Contains(e.String(), "no call in this session ran exactly `grep 'a;b' f`") {
		t.Errorf("claims hash from standard input: %d %q %q", code, o.String(), e.String())
	}
	// claims hash and the audit name the same record for the same run (live run 20 Nov: "#9" vs "record #8 ran it",
	// because each call is recorded twice, as the call and as its result, and claims hash took the result's number)
	recNo := regexp.MustCompile(`record #(\d+)`)
	o.Reset()
	if code := run([]string{"claims", "hash", "go vet ./..."}, nil, &o, &e); code != 0 {
		t.Fatalf("claims hash: %d %q", code, e.String())
	}
	hashNo := recNo.FindStringSubmatch(o.String())
	auditNo := recNo.FindStringSubmatch(a["systemMessage"])
	if hashNo == nil || auditNo == nil || hashNo[1] != auditNo[1] {
		t.Errorf("claims hash names %v, the audit names %v: the same run must have one record number (%q / %q)", hashNo, auditNo, o.String(), a["systemMessage"])
	}
	t.Setenv("CLAUDE_CODE_SESSION_ID", "")
	e.Reset()
	if code := run([]string{"claims", "hash", "go vet ./..."}, nil, &o, &e); code == 0 || !strings.Contains(e.String(), "inside the Claude Code session") {
		t.Errorf("claims hash outside a session: %d %q", code, e.String())
	}
}
