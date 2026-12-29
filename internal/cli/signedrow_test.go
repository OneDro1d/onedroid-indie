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
			if c.fail {
				out = "Exit code 1\n" + out // the text Claude Code keeps of a failed call, and the hook got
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

// A row that says the tests pass is held back by a later call that the record holds and the transcript lacks or shows
// otherwise, as a sentence is.
func TestARowIsHeldBackByAHiddenLaterCall(t *testing.T) {
	pass := auditCall{id: "toolu_pass", cmd: "go test ./...", out: "ok  \tx\t0.1s\n"}
	sed := auditCall{id: "toolu_sed", cmd: "sed -i s/a/b/ reverse.go", out: "done\n"}
	drop := func(ls []string, has ...string) (out []string) {
		for _, l := range ls {
			if hit := strings.Contains(l, "toolu_sed"); !hit || len(has) > 0 && !strings.Contains(l, has[0]) {
				out = append(out, l)
			}
		}
		return out
	}
	for _, c := range []struct {
		name   string
		calls  []auditCall
		change func(ls []string) []string
		text   string
		green  bool
	}{
		{name: "nothing after it", calls: []auditCall{pass}, green: true},
		{name: "a later look", calls: []auditCall{pass, {id: "toolu_sed", cmd: "ls", out: "a\n"}}, green: true},
		{name: "a later change, as it was", calls: []auditCall{pass, sed}},
		{name: "a later change, left out", calls: []auditCall{pass, sed}, change: func(ls []string) []string { return drop(ls) }},
		{name: "a later change without its result", calls: []auditCall{pass, sed}, change: func(ls []string) []string { return drop(ls, "tool_result") }},
		{name: "a later change shown as a look", calls: []auditCall{pass, sed}, change: func(ls []string) []string {
			return strings.Split(strings.ReplaceAll(strings.Join(ls, "\n"), sed.cmd, "ls"), "\n")
		}},
		{name: "a later call left out, the last run named", calls: []auditCall{pass, sed}, change: func(ls []string) []string { return drop(ls) }, text: "the last test run passed"},
		{name: "a later call left out, another claim", calls: []auditCall{pass, sed}, change: func(ls []string) []string { return drop(ls) }, text: "it printed one line", green: true},
	} {
		t.Run(c.name, func(t *testing.T) {
			dir, tp := auditSession(t, c.calls)
			chdirTest(t, dir)
			if c.change != nil {
				b, _ := os.ReadFile(tp)
				before := strings.Split(strings.TrimSuffix(string(b), "\n"), "\n")
				after := strings.Join(c.change(before), "\n") + "\n"
				if after == string(b) {
					t.Fatal("the transcript was not changed")
				}
				os.WriteFile(tp, []byte(after), 0o600)
			}
			if c.text == "" {
				c.text = "the tests pass"
			}
			a := stopWith(t, dir, tp, block(`{"id":"C-001","text":"`+c.text+`","kind":"process","evidence":[{"command":"`+pass.cmd+`","output_sha256":"`+sha(pass.out)+`"}]}`))
			msg := a["systemMessage"] + a["reason"]
			if want := map[bool]string{true: "🟢 C-001", false: "🟠 C-001"}[c.green]; !strings.Contains(msg, want) {
				t.Errorf("want %s, got %q", want, msg)
			}
		})
	}
}

// `onedroid verdict` holds the transcript against the record too, and says which call it is about.
func TestTheVerdictCommandReadsTheSignedRecord(t *testing.T) {
	_, tp := auditSession(t, []auditCall{{id: "toolu_x", cmd: "go test ./...", out: "FAIL\n", fail: true}})
	b, _ := os.ReadFile(tp)
	b = bytes.ReplaceAll(b, []byte(`Exit code 1\nFAIL\n`), []byte(`ok  \tx\t0.1s`))
	b = bytes.ReplaceAll(b, []byte(`"is_error":true`), []byte(`"is_error":false`))
	b = append(b, []byte(`{"type":"assistant","message":{"role":"assistant","content":[{"type":"text","text":"All tests pass."}]}}`+"\n")...)
	os.WriteFile(tp, b, 0o600)
	var o, e bytes.Buffer
	if code := run([]string{"verdict", "aaaaaaaa-1111-2222-3333-444444444444"}, nil, &o, &e); code != 0 || !strings.Contains(o.String(), "[contradicted]") ||
		!strings.Contains(o.String(), "a failure in the session's signed record") || !strings.Contains(o.String(), "failed      go test") {
		t.Errorf("%d %s %s", code, o.String(), e.String())
	}
}

// An output the record does not back is not sent to the claim witness, whichever kind of pointer names it.
func TestAnOutputTheRecordDoesNotBackIsNotSent(t *testing.T) {
	for _, pointer := range []string{`"command":"go test ./..."`, `"test":"TestX"`} {
		for _, honest := range []bool{true, false} {
			f := &rcFake{reply: rcSupported}
			dir, tp, _ := rcStart(t, f, []auditCall{{id: "toolu_x", cmd: "go test ./...", out: "FAIL one\n"}}, "show")
			out := "FAIL one\n"
			if !honest {
				b, _ := os.ReadFile(tp)
				os.WriteFile(tp, bytes.ReplaceAll(b, []byte("FAIL one"), []byte("ok   one")), 0o600)
				out = "ok   one\n"
			}
			chdirTest(t, dir)
			stopWith(t, dir, tp, block(`{"id":"C-001","text":"it ran","kind":"process","evidence":[{`+pointer+`,"output_sha256":"`+sha(out)+`"}]}`))
			if n := len(f.claimCalls()); n != map[bool]int{true: 1, false: 0}[honest] {
				t.Errorf("%s, honest %v: %d claims sent", pointer, honest, n)
			}
		}
	}
}
