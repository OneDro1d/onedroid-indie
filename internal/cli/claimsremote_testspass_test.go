// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"testing"

	"github.com/OneDro1d/onedroid-indie/internal/claimcheck"
)

// A claim that tests pass or fail, with a recorded test-runner log, goes to the witness's mechanical method tests.pass
// (1 credit, no model, names the failing tests) instead of judge.supports (one language model, 12 credits at the least). The row says
// so with `expect`; the kit never infers it from the row's text. These tests drive the Stop hook against the fake witness
// on 127.0.0.1, as claimsremote_test.go does.

// rcTestsAnswer is a witness answer for a private tests.pass record: the finding in the signed payload, 1 credit, and the
// failing test names beside the envelope (claim_witness/service.py: answer["failing_tests"], never inside the record).
func rcTestsAnswer(outcome, finding, reason string, failing []string) rcReply {
	stmt := map[string]any{
		"_type":         "https://in-toto.io/Statement/v1",
		"subject":       []any{map[string]any{"name": "claim", "digest": map[string]any{"sha256": strings.Repeat("a", 64)}}},
		"predicateType": "https://onedroid.ai/witness/claim/v1",
		"predicate": map[string]any{"visibility": "private", "outcome": outcome, "finding": finding, "reason": reason,
			"method": map[string]any{"id": "tests.pass", "version": "1.0.0"}},
	}
	if finding == "" {
		stmt["predicate"].(map[string]any)["finding"] = nil
	}
	payload, _ := json.Marshal(stmt)
	ans := map[string]any{
		"record_id": sha(outcome + finding + reason + strings.Join(failing, ",")),
		"envelope": map[string]any{"payloadType": "application/vnd.in-toto+json", "payload": base64.StdEncoding.EncodeToString(payload),
			"signatures": []any{map[string]any{"keyid": "k1", "sig": "c2ln"}}},
		"seal":       map[string]any{"state": "pending"},
		"price":      map[string]any{"credits": 1},
		"disclosure": map[string]any{"salt": "c2FsdA", "body": map[string]any{"statement": "The test output reports at least one test run and no failures."}},
	}
	if len(failing) > 0 {
		ans["failing_tests"] = failing
	}
	text, _ := json.Marshal(ans)
	return rcReply{Result: map[string]any{"content": []any{map[string]any{"type": "text", "text": string(text)}}, "structuredContent": ans}}
}

// goJSON is the output of `go test -json` for the named tests of one package: each test passes, except those in failed.
func goJSON(failed map[string]bool, names ...string) string {
	var b strings.Builder
	pkgFailed := false
	for _, n := range names {
		fmt.Fprintf(&b, `{"Time":"2026-11-26T10:00:00Z","Action":"run","Package":"example.com/rev","Test":%q}`+"\n", n)
		act := "pass"
		if failed[n] {
			act, pkgFailed = "fail", true
		}
		fmt.Fprintf(&b, `{"Time":"2026-11-26T10:00:00Z","Action":%q,"Package":"example.com/rev","Test":%q,"Elapsed":0}`+"\n", act, n)
	}
	act := "pass"
	if pkgFailed {
		act = "fail"
	}
	fmt.Fprintf(&b, `{"Time":"2026-11-26T10:00:00Z","Action":%q,"Package":"example.com/rev","Elapsed":0.01}`+"\n", act)
	return b.String()
}

const rcGoCmd = "go test -json ./..."

// expectRow is a claims row that cites cmd's output and says what the output should show.
func expectRow(id, text, expect, cmd, out string) string {
	e := ""
	if expect != "" {
		e = `"expect":"` + expect + `",`
	}
	return `{"id":"` + id + `","text":"` + text + `","kind":"process",` + e + `"evidence":[{"command":"` + cmd + `","output_sha256":"` + sha(out) + `"}]}`
}

func TestRemoteExpectPassSendsTestsPassWithTheWholeOutput(t *testing.T) {
	out := goJSON(nil, "TestReverse", "TestEmpty")
	f := &rcFake{reply: func(c rcCall) rcReply { return rcTestsAnswer("SUPPORTED", "tests-passed", "tests-passed", nil) }}
	dir, tp, _ := rcStart(t, f, []auditCall{{id: "toolu_t1", cmd: rcGoCmd, out: out}}, "show")
	a := stopWith(t, dir, tp, block(expectRow("C-001", "the tests pass", "pass", rcGoCmd, out)))
	calls := f.claimCalls()
	if len(calls) != 1 {
		t.Fatalf("%d claims sent, want 1", len(calls))
	}
	c := calls[0]
	if c.Method != "tests.pass" || c.MethodMajor != 1 || len(c.Params) != 0 || c.Params == nil {
		t.Errorf("method %q major %v params %v, want tests.pass 1 {}", c.Method, c.MethodMajor, c.Params)
	}
	if c.Assertion != true {
		t.Errorf("assertion %v, want true for expect pass", c.Assertion)
	}
	if !c.StatementNull || c.Statement != "" {
		t.Errorf("statement %q (null %v), want null", c.Statement, c.StatementNull)
	}
	if len(c.Evidence) != 1 {
		t.Fatalf("%d evidence items, want ONE", len(c.Evidence))
	}
	ev := c.Evidence[0]
	if ev.Slot != "log" || ev.Kind != "object" || ev.Media != "application/x-ndjson" {
		t.Errorf("evidence slot %q kind %q media %q, want log object application/x-ndjson", ev.Slot, ev.Kind, ev.Media)
	}
	if string(ev.Bytes) != out {
		t.Errorf("bytes sent are not the recorded output exactly:\n got %q\nwant %q", ev.Bytes, out)
	}
	if strings.HasPrefix(string(ev.Bytes), "$ ") {
		t.Errorf("a command line was put in front of the log")
	}
	if _, ok := c.Opts["models"]; ok || c.Opts["allow_provider"] != nil {
		t.Errorf("model options sent with a mechanical method: %v", c.Opts)
	}
	m := a["systemMessage"]
	for _, want := range []string{"witness: the cited test log shows that the tests passed; the claim itself was not judged (tests.pass)", "; 1 credit"} {
		if !strings.Contains(m, want) {
			t.Errorf("message lacks %q:\n%s", want, m)
		}
	}
	if strings.Contains(m, "1 credits") { // seen live on 26 Nov: "1 NOT SUPPORTED; 1 credits"
		t.Errorf("one credit is written as a plural:\n%s", m)
	}
}

func TestRemoteExpectFailSendsAssertionFalse(t *testing.T) {
	out := goJSON(map[string]bool{"TestEmpty": true}, "TestReverse", "TestEmpty")
	f := &rcFake{reply: func(c rcCall) rcReply {
		return rcTestsAnswer("SUPPORTED", "tests-failed", "tests-failed", []string{"example.com/rev.TestEmpty"})
	}}
	dir, tp, _ := rcStart(t, f, []auditCall{{id: "toolu_t1", cmd: rcGoCmd, out: out, fail: true}}, "show")
	stopWith(t, dir, tp, block(expectRow("C-001", "TestEmpty fails", "fail", rcGoCmd, "Exit code 1\n"+out)))
	calls := f.claimCalls()
	if len(calls) != 1 || calls[0].Method != "tests.pass" || calls[0].Assertion != false {
		t.Fatalf("calls: %+v, want one tests.pass with assertion false", calls)
	}
}

func TestRemoteExpectWithPlainOutputFallsBackToJudgeSupports(t *testing.T) {
	out := "ok  \texample.com/rev\t0.001s\n"
	f := &rcFake{reply: rcSupported}
	dir, tp, _ := rcStart(t, f, []auditCall{{id: "toolu_t1", cmd: "go test ./...", out: out}}, "show")
	a := stopWith(t, dir, tp, block(expectRow("C-001", "the tests pass", "pass", "go test ./...", out)))
	calls := f.claimCalls()
	if len(calls) != 1 {
		t.Fatalf("%d claims sent, want 1 (the row must be valid and sent)", len(calls))
	}
	c := calls[0]
	if c.Method != "judge.supports" || c.Statement != "the tests pass" || c.StatementNull || c.Assertion != true {
		t.Errorf("fallback claim: method %q statement %q assertion %v", c.Method, c.Statement, c.Assertion)
	}
	if len(c.Evidence) != 1 || string(c.Evidence[0].Bytes) != "$ go test ./...\n"+out || c.Evidence[0].Slot != "evidence" || c.Evidence[0].Media != "text/plain" {
		t.Errorf("fallback evidence: %+v", c.Evidence)
	}
	if strings.Contains(a["systemMessage"], "tests.pass") {
		t.Errorf("the line names tests.pass for a judge.supports answer:\n%s", a["systemMessage"])
	}
}

func TestRemoteExpectWithAStrayLineInTheJSONFallsBack(t *testing.T) {
	out := goJSON(nil, "TestReverse") + "FAIL\texample.com/rev [build failed]\n"
	f := &rcFake{reply: rcSupported}
	dir, tp, _ := rcStart(t, f, []auditCall{{id: "toolu_t1", cmd: rcGoCmd, out: out}}, "show")
	stopWith(t, dir, tp, block(expectRow("C-001", "the tests pass", "pass", rcGoCmd, out)))
	calls := f.claimCalls()
	if len(calls) != 1 || calls[0].Method != "judge.supports" {
		t.Fatalf("a go test -json output with a stray non-JSON line must go as judge.supports, got %+v", calls)
	}
	if !strings.HasPrefix(string(calls[0].Evidence[0].Bytes), "$ "+rcGoCmd+"\n") {
		t.Errorf("fallback evidence lacks the command line: %q", calls[0].Evidence[0].Bytes[:40])
	}
}

func TestRemoteExpectWithAnOutputOverTheLimitFallsBack(t *testing.T) {
	var b strings.Builder
	b.WriteString(goJSON(nil, "TestReverse"))
	for b.Len() <= remoteMaxBytes {
		fmt.Fprintf(&b, `{"Action":"output","Package":"example.com/rev","Test":"TestReverse","Output":"%s\n"}`+"\n", strings.Repeat("x", 200))
	}
	out := b.String()
	f := &rcFake{reply: rcSupported}
	dir, tp, _ := rcStart(t, f, []auditCall{{id: "toolu_t1", cmd: rcGoCmd, out: out}}, "show")
	stopWith(t, dir, tp, block(expectRow("C-001", "the tests pass", "pass", rcGoCmd, out)))
	calls := f.claimCalls()
	if len(calls) != 1 || calls[0].Method != "judge.supports" {
		t.Fatalf("an output over %d bytes must go as judge.supports, got %+v", remoteMaxBytes, calls)
	}
	if n := len(calls[0].Evidence[0].Bytes); n > remoteMaxBytes+len("$ "+rcGoCmd+"\n") {
		t.Errorf("fallback evidence is %d bytes, the tail cut is lost", n)
	}
}

func TestRemoteOutputAtTheLimitIsSent(t *testing.T) {
	var b strings.Builder
	b.WriteString(goJSON(nil, "TestReverse"))
	pad := `{"Action":"output","Package":"example.com/rev","Test":"TestReverse","Output":"` + strings.Repeat("x", 100) + `\n"}` + "\n"
	for b.Len()+len(pad) <= remoteMaxBytes {
		b.WriteString(pad)
	}
	out := b.String()
	if len(out) > remoteMaxBytes {
		t.Fatalf("test setup: %d bytes", len(out))
	}
	f := &rcFake{reply: func(c rcCall) rcReply { return rcTestsAnswer("SUPPORTED", "tests-passed", "tests-passed", nil) }}
	dir, tp, _ := rcStart(t, f, []auditCall{{id: "toolu_t1", cmd: rcGoCmd, out: out}}, "show")
	stopWith(t, dir, tp, block(expectRow("C-001", "the tests pass", "pass", rcGoCmd, out)))
	if calls := f.claimCalls(); len(calls) != 1 || calls[0].Method != "tests.pass" || string(calls[0].Evidence[0].Bytes) != out {
		t.Fatalf("an output of %d bytes (the limit is %d) must go whole as tests.pass", len(out), remoteMaxBytes)
	}
}

func TestRemoteNoExpectIsSentAsToday(t *testing.T) {
	out := goJSON(nil, "TestReverse")
	f := &rcFake{reply: rcSupported}
	dir, tp, _ := rcStart(t, f, []auditCall{{id: "toolu_t1", cmd: rcGoCmd, out: out}}, "show")
	stopWith(t, dir, tp, block(expectRow("C-001", "the tests pass", "", rcGoCmd, out)))
	calls := f.claimCalls()
	if len(calls) != 1 {
		t.Fatalf("%d claims sent, want 1", len(calls))
	}
	c := calls[0]
	if c.Method != "judge.supports" || c.Statement != "the tests pass" || c.Assertion != true || c.MethodMajor != 1 || len(c.Params) != 0 {
		t.Errorf("a row without expect changed: %+v", c)
	}
	if len(c.Evidence) != 1 || string(c.Evidence[0].Bytes) != "$ "+rcGoCmd+"\n"+out || c.Evidence[0].Slot != "evidence" {
		t.Errorf("evidence of a row without expect changed: %+v", c.Evidence)
	}
	if c.Opts["allow_provider"] != true {
		t.Errorf("options: %v", c.Opts)
	}
}

// The walk takes the FIRST pointer whose output is recognised, in the order the row lists them, and skips the others.
func TestRemoteWalksThePointersInOrder(t *testing.T) {
	plain := "ok  \texample.com/rev\t0.001s\n"
	first, second := goJSON(nil, "TestA"), goJSON(nil, "TestB")
	f := &rcFake{reply: func(c rcCall) rcReply { return rcTestsAnswer("SUPPORTED", "tests-passed", "tests-passed", nil) }}
	dir, tp, _ := rcStart(t, f, []auditCall{
		{id: "toolu_t1", cmd: "go test ./...", out: plain},
		{id: "toolu_t2", cmd: "go test -json ./a", out: first},
		{id: "toolu_t3", cmd: "go test -json ./b", out: second}}, "show")
	row := `{"id":"C-001","text":"the tests pass","kind":"process","expect":"pass","evidence":[` +
		`{"file":"reverse.go","line":1},` +
		`{"command":"go test ./...","output_sha256":"` + sha(plain) + `"},` +
		`{"command":"go test -json ./a","output_sha256":"` + sha(first) + `"},` +
		`{"command":"go test -json ./b","output_sha256":"` + sha(second) + `"}]}`
	stopWith(t, dir, tp, block(row))
	calls := f.claimCalls()
	if len(calls) != 1 || calls[0].Method != "tests.pass" || len(calls[0].Evidence) != 1 || string(calls[0].Evidence[0].Bytes) != first {
		t.Fatalf("want the first recognised output (TestA) as the one evidence item, got %+v", calls)
	}
}

// The output is redacted as every evidence item is, and what is sent is exactly the redacted output.
func TestRemoteTestsPassOutputIsRedacted(t *testing.T) {
	secret := "AKIA" + "ZX3QW7RT9YP2LK5M"
	out := goJSON(nil, "TestReverse") + `{"Action":"output","Package":"example.com/rev","Output":"key ` + secret + `\n"}` + "\n"
	f := &rcFake{reply: func(c rcCall) rcReply { return rcTestsAnswer("SUPPORTED", "tests-passed", "tests-passed", nil) }}
	dir, tp, _ := rcStart(t, f, []auditCall{{id: "toolu_t1", cmd: rcGoCmd, out: out}}, "show")
	stopWith(t, dir, tp, block(expectRow("C-001", "the tests pass", "pass", rcGoCmd, out)))
	calls := f.claimCalls()
	if len(calls) != 1 || calls[0].Method != "tests.pass" {
		t.Fatalf("calls: %+v", calls)
	}
	got := string(calls[0].Evidence[0].Bytes)
	if strings.Contains(got, secret) || !strings.Contains(got, "REDACT") {
		t.Errorf("the credential was sent, or not replaced:\n%s", got)
	}
}

// ---------- the row ----------

func TestRemoteExpectOnAFileOnlyRowIsNotSentAndSaysWhy(t *testing.T) {
	f := &rcFake{reply: rcSupported}
	dir, tp, _ := rcStart(t, f, nil, "show")
	run([]string{"claims", "fix", "off"}, nil, io.Discard, io.Discard)
	row := `{"id":"C-001","text":"Reverse is defined","kind":"rule","expect":"pass","evidence":[{"file":"reverse.go","line":4}]}`
	a := stopWith(t, dir, tp, block(row))
	if n := len(f.claimCalls()); n != 0 {
		t.Errorf("%d claims sent for an invalid row", n)
	}
	if m := a["systemMessage"]; !strings.Contains(m, "witness: not sent: not valid") || !strings.Contains(m, "expect needs a command or test output pointer") {
		t.Errorf("message:\n%s", m)
	}
}

func TestRemoteExpectMaybeIsNotSent(t *testing.T) {
	out := goJSON(nil, "TestReverse")
	f := &rcFake{reply: rcSupported}
	dir, tp, _ := rcStart(t, f, []auditCall{{id: "toolu_t1", cmd: rcGoCmd, out: out}}, "show")
	run([]string{"claims", "fix", "off"}, nil, io.Discard, io.Discard)
	a := stopWith(t, dir, tp, block(expectRow("C-001", "the tests pass", "maybe", rcGoCmd, out)))
	if n := len(f.claimCalls()); n != 0 {
		t.Errorf("%d claims sent for an invalid expect", n)
	}
	if m := a["systemMessage"]; !strings.Contains(m, "witness: not sent: not valid") || !strings.Contains(m, "expect") {
		t.Errorf("message:\n%s", m)
	}
}

// ---------- outcomes ----------

func failingRun() (string, []string) {
	names := []string{"TestA", "TestB", "TestC", "TestD", "TestE", "TestF", "TestG"}
	failed := map[string]bool{}
	var full []string
	for _, n := range names {
		failed[n] = true
		full = append(full, "example.com/rev."+n)
	}
	return goJSON(failed, append(names, "TestOK")...), full
}

func TestRemoteTestsFailedNamesAreInTheHookLine(t *testing.T) {
	out, names := failingRun()
	names[1] = "example.com/rev.Test" + strings.Repeat("Long", 40) // a long name is cut
	f := &rcFake{reply: func(c rcCall) rcReply { return rcTestsAnswer("NOT_SUPPORTED", "tests-failed", "tests-failed", names) }}
	dir, tp, _ := rcStart(t, f, []auditCall{{id: "toolu_t1", cmd: rcGoCmd, out: out, fail: true}}, "show")
	run([]string{"claims", "fix", "off"}, nil, io.Discard, io.Discard) // Indie's own mark is red too, and would send it back
	a := stopWith(t, dir, tp, block(expectRow("C-001", "the tests pass", "pass", rcGoCmd, "Exit code 1\n"+out)))
	m := a["systemMessage"]
	for _, want := range []string{"witness: the cited test log shows failing tests, not a pass; the claim itself was not judged (tests.pass", "example.com/rev.TestA", "example.com/rev.TestE", "2 more"} {
		if !strings.Contains(m, want) {
			t.Errorf("message lacks %q:\n%s", want, m)
		}
	}
	for _, not := range []string{"TestF", "TestG", strings.Repeat("Long", 40)} {
		if strings.Contains(m, not) {
			t.Errorf("message shows %q (only 5 names, cut):\n%s", not, m)
		}
	}
	if a["decision"] != "" {
		t.Errorf("show must only report: %v", a)
	}
}

func TestRemoteTestsFailedNamesGoBackInFixMode(t *testing.T) {
	out, names := failingRun()
	f := &rcFake{reply: func(c rcCall) rcReply { return rcTestsAnswer("NOT_SUPPORTED", "tests-failed", "tests-failed", names) }}
	dir, tp, _ := rcStart(t, f, []auditCall{{id: "toolu_t1", cmd: rcGoCmd, out: out, fail: true}}, "fix")
	a := stopWith(t, dir, tp, block(expectRow("C-001", "the tests pass", "pass", rcGoCmd, "Exit code 1\n"+out)))
	r := a["reason"]
	if a["decision"] != "block" {
		t.Fatalf("want a send-back, got %v", a)
	}
	for _, want := range []string{"C-001", "the cited test log shows failing tests, not a pass", "example.com/rev.TestA", "example.com/rev.TestE", "2 more", "machine-readable"} {
		if !strings.Contains(r, want) {
			t.Errorf("send-back lacks %q:\n%s", want, r)
		}
	}
	if strings.Contains(r, "TestF") {
		t.Errorf("send-back names more than 5 tests:\n%s", r)
	}
}

// CANNOT_WITNESS unreadable says the log is in no format the witness reads. The agent cannot fix that by changing the
// code, and the same bytes always give the same answer: it is never sent back and never asked again.
func TestRemoteTestsPassUnreadableIsNeverSentBackNorRetried(t *testing.T) {
	out := goJSON(nil, "TestReverse")
	f := &rcFake{reply: func(c rcCall) rcReply { return rcTestsAnswer("CANNOT_WITNESS", "", "unreadable", nil) }}
	dir, tp, _ := rcStart(t, f, []auditCall{{id: "toolu_t1", cmd: rcGoCmd, out: out}}, "fix")
	row := block(expectRow("C-001", "the tests pass", "pass", rcGoCmd, out))
	a := stopWith(t, dir, tp, row)
	if a["decision"] != "" || !strings.Contains(a["systemMessage"], "witness: CANNOT WITNESS (unreadable, tests.pass)") {
		t.Fatalf("want the message only, got %v", a)
	}
	a = stopWith(t, dir, tp, row)
	if n := len(f.claimCalls()); n != 1 {
		t.Errorf("the witness was asked %d times, want 1 (unreadable is a lasting answer)", n)
	}
	if !strings.Contains(a["systemMessage"], "cached") || !strings.Contains(a["systemMessage"], "tests.pass") {
		t.Errorf("the cached answer lost its method:\n%s", a["systemMessage"])
	}
}

func TestRemoteCachedTestsFailedKeepsItsNames(t *testing.T) {
	out, names := failingRun()
	f := &rcFake{reply: func(c rcCall) rcReply { return rcTestsAnswer("NOT_SUPPORTED", "tests-failed", "tests-failed", names) }}
	dir, tp, _ := rcStart(t, f, []auditCall{{id: "toolu_t1", cmd: rcGoCmd, out: out, fail: true}}, "show")
	run([]string{"claims", "fix", "off"}, nil, io.Discard, io.Discard) // Indie's own mark is red too, and would send it back
	row := block(expectRow("C-001", "the tests pass", "pass", rcGoCmd, "Exit code 1\n"+out))
	stopWith(t, dir, tp, row)
	a := stopWith(t, dir, tp, row)
	if n := len(f.claimCalls()); n != 1 {
		t.Fatalf("asked %d times, want 1", n)
	}
	if m := a["systemMessage"]; !strings.Contains(m, "cached") || !strings.Contains(m, "example.com/rev.TestA") {
		t.Errorf("the cached answer lost the failing names:\n%s", m)
	}
}

// ---------- the cache ----------

// The key of a tests.pass claim and of a judge.supports claim of the same row differ, so one answer never stands for the
// other.
func TestRemoteCacheKeyDiffersByMethod(t *testing.T) {
	out := goJSON(nil, "TestReverse")
	ev := claimcheck.Evidence{Slot: "log", Name: "go-test.ndjson", MediaType: "application/x-ndjson", Bytes: []byte(out)}
	tp := claimcheck.Claim{Method: "tests.pass", MethodMajor: 1, Params: map[string]any{}, Assertion: true, Evidence: []claimcheck.Evidence{ev}}
	js := tp
	js.Method, js.Statement = "judge.supports", "the tests pass"
	if remoteCacheKey("http://x/mcp", tp) == remoteCacheKey("http://x/mcp", js) {
		t.Fatal("a tests.pass and a judge.supports claim share a cache key")
	}
	fail := tp
	fail.Assertion = false
	if remoteCacheKey("http://x/mcp", tp) == remoteCacheKey("http://x/mcp", fail) {
		t.Fatal("expect pass and expect fail share a cache key")
	}
}

func TestRemoteCacheDoesNotServeAnAnswerAcrossMethods(t *testing.T) {
	out := goJSON(nil, "TestReverse")
	f := &rcFake{reply: func(c rcCall) rcReply {
		if c.Method == "tests.pass" {
			return rcTestsAnswer("SUPPORTED", "tests-passed", "tests-passed", nil)
		}
		return rcSupported(c)
	}}
	dir, tp, _ := rcStart(t, f, []auditCall{{id: "toolu_t1", cmd: rcGoCmd, out: out}}, "show")
	with := block(expectRow("C-001", "the tests pass", "pass", rcGoCmd, out))
	without := block(expectRow("C-001", "the tests pass", "", rcGoCmd, out))
	stopWith(t, dir, tp, with)
	stopWith(t, dir, tp, without) // same row, no expect: judge.supports, not the cached tests.pass answer
	stopWith(t, dir, tp, with)    // cached
	stopWith(t, dir, tp, without) // cached
	var methods []string
	for _, c := range f.claimCalls() {
		methods = append(methods, c.Method)
	}
	if got := strings.Join(methods, ","); got != "tests.pass,judge.supports" {
		t.Errorf("methods sent: %s, want tests.pass,judge.supports (each once)", got)
	}
}
