// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"strings"
	"testing"

	"github.com/OneDro1d/onedroid-indie/internal/claimcheck"
	"github.com/OneDro1d/onedroid-indie/internal/claims"
	"github.com/OneDro1d/onedroid-indie/internal/verdict"
)

// A row with `quote` whose cited command output holds that text goes to the witness's mechanical method quote.in-source
// (1 credit, no model) instead of judge.supports. These tests drive the Stop hook against the fake witness on 127.0.0.1.

func TestRemoteQuoteSendsQuoteInSource(t *testing.T) {
	out := "Header\ncommit 47923d2f0a\n  the tip\n"
	f := &rcFake{reply: func(c rcCall) rcReply { return rcTestsAnswer("SUPPORTED", "quote-found", "quote-found", nil) }}
	dir, tp, _ := rcStart(t, f, []auditCall{{id: "toolu_q1", cmd: quoteCmd, out: out}}, "show")
	a := stopWith(t, dir, tp, block(quoteRowText("C-001", `"commit 47923d2f0a the tip"`, quoteCmd, sha(out))))
	calls := f.claimCalls()
	if len(calls) != 1 {
		t.Fatalf("%d claims sent, want 1", len(calls))
	}
	c := calls[0]
	if c.Method != "quote.in-source" || c.MethodMajor != 1 {
		t.Errorf("method %q major %v, want quote.in-source 1", c.Method, c.MethodMajor)
	}
	if len(c.Params) != 1 || c.Params["quote"] != "commit 47923d2f0a the tip" {
		t.Errorf("params %v, want exactly {quote: the quote}", c.Params)
	}
	if c.Assertion != true {
		t.Errorf("assertion %v, want true", c.Assertion)
	}
	if !c.StatementNull || c.Statement != "" {
		t.Errorf("statement %q (null %v), want null", c.Statement, c.StatementNull)
	}
	if len(c.Evidence) != 1 {
		t.Fatalf("%d evidence items, want ONE", len(c.Evidence))
	}
	ev := c.Evidence[0]
	if ev.Slot != "source" || ev.Kind != "object" || ev.Media != "text/plain" {
		t.Errorf("evidence slot %q kind %q media %q, want source object text/plain", ev.Slot, ev.Kind, ev.Media)
	}
	if string(ev.Bytes) != out {
		t.Errorf("bytes sent %q, want the recorded output %q", ev.Bytes, out)
	}
	if _, ok := c.Opts["models"]; ok || c.Opts["allow_provider"] != nil {
		t.Errorf("model options sent with a mechanical method: %v", c.Opts)
	}
	m := a["systemMessage"]
	for _, want := range []string{`witness: the cited output contains "commit 47923d2f0a the tip"; the claim itself was not judged (quote.in-source)`, "; 1 credit"} {
		if !strings.Contains(m, want) {
			t.Errorf("message lacks %q:\n%s", want, m)
		}
	}
}

func TestRemoteQuoteOutputIsRedactedBeforeItGoes(t *testing.T) {
	secret := "ghp_" + strings.Repeat("a1B2c3", 6)
	out := "token " + secret + "\nversion 1.2.3 ready\n"
	f := &rcFake{reply: func(c rcCall) rcReply { return rcTestsAnswer("SUPPORTED", "quote-found", "quote-found", nil) }}
	dir, tp, _ := rcStart(t, f, []auditCall{{id: "toolu_q1", cmd: quoteCmd, out: out}}, "show")
	stopWith(t, dir, tp, block(quoteRowText("C-001", `"version 1.2.3 ready"`, quoteCmd, sha(out))))
	calls := f.claimCalls()
	if len(calls) != 1 || calls[0].Method != "quote.in-source" {
		t.Fatalf("calls %+v", calls)
	}
	if strings.Contains(string(calls[0].Evidence[0].Bytes), secret) {
		t.Errorf("the secret went out: %q", calls[0].Evidence[0].Bytes)
	}
}

// The quoted text sits only in what redaction removes: the quote is never sent alone, and never beside bytes that do not
// hold it. The row is judged from its text as before. (A credential in the block itself is refused earlier, so this drives
// remoteClaim with a redactor of its own.)
func TestRemoteQuoteRemovedByRedactionFallsBackToJudgeSupports(t *testing.T) {
	out := "build id SECRET-VALUE-1 done\n"
	row := `{"id":"C-001","text":"the build id is printed","kind":"figure","quote":"SECRET-VALUE-1","evidence":[{"test":"TestBuild","output_sha256":"` + sha(out) + `"}]}`
	rows := claims.CheckedRows(row)
	if len(rows) != 1 || len(rows[0].Problems) != 0 {
		t.Fatalf("rows %+v", rows)
	}
	red := func(s string) string { return strings.ReplaceAll(s, "SECRET-VALUE-1", "[redacted]") }
	c, _ := remoteClaim(rows[0], nil, 0, t.TempDir(), map[string]verdict.CallOutput{"call": {Text: out}}, red)
	if c == nil || c.Method != "judge.supports" || len(c.Params) != 0 || c.Statement != "the build id is printed" {
		t.Fatalf("claim %+v, want judge.supports with the row's text and no params", c)
	}
	for _, e := range c.Evidence {
		if strings.Contains(string(e.Bytes), "SECRET-VALUE-1") {
			t.Errorf("the redacted text went out: %q", e.Bytes)
		}
	}
	// without redaction the same row goes to quote.in-source
	c, _ = remoteClaim(rows[0], nil, 0, t.TempDir(), map[string]verdict.CallOutput{"call": {Text: out}}, func(s string) string { return s })
	if c == nil || c.Method != "quote.in-source" || c.Params["quote"] != "SECRET-VALUE-1" {
		t.Fatalf("claim %+v, want quote.in-source", c)
	}
}

func TestRemoteQuoteNotInAnyCitedOutputFallsBackToJudgeSupports(t *testing.T) {
	out := "something else entirely\n"
	f := &rcFake{reply: func(c rcCall) rcReply { return rcSupported(c) }}
	dir, tp, _ := rcStart(t, f, []auditCall{{id: "toolu_q1", cmd: quoteCmd, out: out}}, "show")
	stopWith(t, dir, tp, block(quoteRowText("C-001", `"not printed"`, quoteCmd, sha(out))))
	calls := f.claimCalls()
	if len(calls) != 1 || calls[0].Method != "judge.supports" || calls[0].Statement != "HEAD is the commit" {
		t.Fatalf("calls %+v, want one judge.supports with the row's text", calls)
	}
}

func TestRemoteQuoteOutputOverTheLimitFallsBack(t *testing.T) {
	out := "needle\n" + strings.Repeat("x", remoteMaxBytes) + "\n"
	f := &rcFake{reply: func(c rcCall) rcReply { return rcSupported(c) }}
	dir, tp, _ := rcStart(t, f, []auditCall{{id: "toolu_q1", cmd: quoteCmd, out: out}}, "show")
	stopWith(t, dir, tp, block(quoteRowText("C-001", `"needle"`, quoteCmd, sha(out))))
	calls := f.claimCalls()
	if len(calls) != 1 || calls[0].Method != "judge.supports" {
		t.Fatalf("calls %+v, want one judge.supports", calls)
	}
}

func TestRemoteQuoteWalksThePointersInOrder(t *testing.T) {
	a1, b1 := "first output\n", "second output with the-key\n"
	f := &rcFake{reply: func(c rcCall) rcReply { return rcTestsAnswer("SUPPORTED", "quote-found", "quote-found", nil) }}
	dir, tp, _ := rcStart(t, f, []auditCall{{id: "toolu_a", cmd: "echo a", out: a1}, {id: "toolu_b", cmd: "echo b", out: b1}}, "show")
	row := `{"id":"C-001","text":"x","kind":"figure","quote":"the-key","evidence":[{"command":"echo a","output_sha256":"` + sha(a1) + `"},{"command":"echo b","output_sha256":"` + sha(b1) + `"}]}`
	stopWith(t, dir, tp, block(row))
	calls := f.claimCalls()
	if len(calls) != 1 || calls[0].Method != "quote.in-source" || string(calls[0].Evidence[0].Bytes) != b1 {
		t.Fatalf("calls %+v, want quote.in-source with the second output", calls)
	}
}

// Display and cache: two quotes over the same output are two claims, and a quote claim never stands for the same row's
// judge.supports claim.
func TestRemoteQuoteCacheKeyDiffersByQuote(t *testing.T) {
	ev := claimcheck.Evidence{Slot: "source", Name: "n", MediaType: "text/plain", Bytes: []byte("alpha beta")}
	mk := func(q string) claimcheck.Claim {
		return claimcheck.Claim{Method: "quote.in-source", MethodMajor: 1, Params: map[string]any{"quote": q}, Assertion: true, Evidence: []claimcheck.Evidence{ev}}
	}
	if remoteCacheKey("http://x/mcp", mk("alpha")) == remoteCacheKey("http://x/mcp", mk("beta")) {
		t.Fatal("two quotes over the same output share a cache key")
	}
	if remoteCacheKey("http://x/mcp", mk("alpha")) != remoteCacheKey("http://x/mcp", mk("alpha")) {
		t.Fatal("the same quote gives two keys")
	}
}

func TestRemoteTwoQuotesOverOneOutputAreTwoChecks(t *testing.T) {
	out := "alpha beta\n"
	f := &rcFake{reply: func(c rcCall) rcReply { return rcTestsAnswer("SUPPORTED", "quote-found", "quote-found", nil) }}
	dir, tp, _ := rcStart(t, f, []auditCall{{id: "toolu_q1", cmd: quoteCmd, out: out}}, "show")
	stopWith(t, dir, tp, block(quoteRowText("C-001", `"alpha"`, quoteCmd, sha(out)), quoteRowText("C-002", `"beta"`, quoteCmd, sha(out))))
	if n := len(f.claimCalls()); n != 2 {
		t.Fatalf("%d claims sent, want 2 (one per quote)", n)
	}
}

func TestRemoteQuoteAbsentIsSentBackWithItsOwnAsk(t *testing.T) {
	out := "the real output\n"
	f := &rcFake{reply: func(c rcCall) rcReply { return rcTestsAnswer("NOT_SUPPORTED", "quote-absent", "quote-absent", nil) }}
	// the local audit finds the quote in the output, so the row is green; the witness disagrees (it reads the redacted text)
	dir, tp, _ := rcStart(t, f, []auditCall{{id: "toolu_q1", cmd: quoteCmd, out: out}}, "fix")
	a := stopWith(t, dir, tp, block(quoteRowText("C-001", `"real output"`, quoteCmd, sha(out))))
	r := a["reason"]
	if a["decision"] != "block" || !strings.Contains(r, "quote.in-source") || !strings.Contains(r, "exact text") {
		t.Errorf("want a send-back that names the method and asks for the exact text:\n%v", a)
	}
}
