// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"strings"
	"testing"
)

// The witness's model reads only each evidence item's text, never its name (claim_witness/methods/prompts/
// judge.supports-1.0.0.txt: "Judge only from the EVIDENCE texts"), and calls anything not shown in it judged-silent. A
// command's output alone ("ok  example.com/rev 0.001s") does not show which command printed it, so a true claim
// ("go test ./... passes") came back CANNOT_WITNESS judged-silent in the live run of 26 Nov, and in fix mode the agent
// withdrew it. The item now starts with the command line, as a terminal shows it.
func TestRemoteCommandEvidenceShowsTheCommand(t *testing.T) {
	out := "ok  \texample.com/rev\t0.001s\n"
	var got []rcEv
	f := &rcFake{reply: func(c rcCall) rcReply { got = append(got, c.Evidence...); return rcSupported(c) }}
	dir, tp, _ := rcStart(t, f, []auditCall{{id: "toolu_g1", cmd: "go test ./...", out: out}}, "show")
	stopWith(t, dir, tp, block(`{"id":"C-001","text":"go test ./... passes","kind":"process","evidence":[{"command":"go test ./...","output_sha256":"`+sha(out)+`"}]}`))
	if len(got) != 1 {
		t.Fatalf("%d evidence items sent, want 1", len(got))
	}
	if want := "$ go test ./...\n" + out; string(got[0].Bytes) != want {
		t.Fatalf("command evidence %q, want %q", got[0].Bytes, want)
	}
	if !strings.Contains(got[0].Name, "go test") {
		t.Errorf("named %q", got[0].Name)
	}
}
