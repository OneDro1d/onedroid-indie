// SPDX-License-Identifier: Apache-2.0

package claimcheck

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/OneDro1d/onedroid-indie/internal/claimcheck/claimtest"
	"github.com/OneDro1d/onedroid-indie/internal/egress"
)

const testKey = "odk_test_0000000000000000000000000000"

// fakeWitness is a stand-in for the claim witness MCP endpoint: initialize, notifications/initialized,
// tools/call claim_check. It answers claim_check with whatever reply returns, framed as SSE when sse is set.
type fakeWitness struct {
	t       *testing.T
	sse     bool
	reply   func(args map[string]any) map[string]any // the tools/call result object
	mu      sync.Mutex
	calls   []string         // JSON-RPC methods in order
	args    []map[string]any // claim_check arguments in order
	tools   []string         // tools/call names in order
	authBad bool
	anyTool bool // also answer claim_job (through reply)

	claim    map[string]any // the arguments of the last claim_check
	unsigned bool           // send the answer as reply made it, not signed for the claim
}

func (f *fakeWitness) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("Authorization") != "Bearer "+testKey {
		f.mu.Lock()
		f.authBad = true
		f.mu.Unlock()
		http.Error(w, `{"error":"unauthorized"}`, http.StatusUnauthorized)
		return
	}
	body, _ := io.ReadAll(r.Body)
	var req struct {
		ID     any    `json:"id"`
		Method string `json:"method"`
		Params struct {
			Name      string         `json:"name"`
			Arguments map[string]any `json:"arguments"`
		} `json:"params"`
	}
	if err := json.Unmarshal(body, &req); err != nil {
		f.t.Errorf("fake witness: bad JSON-RPC body %q: %v", body, err)
		http.Error(w, "bad", 400)
		return
	}
	f.mu.Lock()
	f.calls = append(f.calls, req.Method)
	f.mu.Unlock()
	if req.Method != "initialize" && r.Header.Get("Mcp-Session-Id") != "sess-1" {
		f.t.Errorf("fake witness: %s without the session id (got %q)", req.Method, r.Header.Get("Mcp-Session-Id"))
	}
	var result any
	switch req.Method {
	case "initialize":
		w.Header().Set("Mcp-Session-Id", "sess-1")
		result = map[string]any{"protocolVersion": "2025-06-18", "capabilities": map[string]any{}, "serverInfo": map[string]any{"name": "fake"}}
	case "notifications/initialized":
		w.WriteHeader(http.StatusAccepted)
		return
	case "tools/call":
		if req.Params.Name != "claim_check" && !(f.anyTool && (req.Params.Name == "claim_job" || req.Params.Name == "claim_agent_keys" ||
			req.Params.Name == "claim_keep" || req.Params.Name == "claim_share_create")) {
			f.t.Errorf("fake witness: tool %q", req.Params.Name)
		}
		f.mu.Lock()
		f.tools = append(f.tools, req.Params.Name)
		f.args = append(f.args, req.Params.Arguments)
		f.mu.Unlock()
		result = f.reply(req.Params.Arguments)
		if req.Params.Name == "claim_check" {
			f.mu.Lock()
			f.claim = req.Params.Arguments
			f.mu.Unlock()
		}
		if m, ok := result.(map[string]any); ok && !f.unsigned {
			claimtest.Sign(m, f.claim)
		}
	default:
		f.t.Errorf("fake witness: method %q", req.Method)
	}
	out, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": req.ID, "result": result})
	if f.sse {
		w.Header().Set("Content-Type", "text/event-stream")
		io.WriteString(w, "event: message\ndata: "+string(out)+"\n\n")
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.Write(out)
}

// signedAnswer builds a witness answer (claim_witness/service.py: record_id, envelope, seal, price, disclosure) for a
// private record whose payload carries the given outcome, finding and reason.
func signedAnswer(outcome, finding, reason, statement string) map[string]any {
	stmt := map[string]any{
		"_type":         "https://in-toto.io/Statement/v1",
		"subject":       []any{map[string]any{"name": "claim", "digest": map[string]any{"sha256": strings.Repeat("a", 64)}}},
		"predicateType": "https://onedroid.ai/claim/v1",
		"predicate": map[string]any{"visibility": "private", "outcome": outcome, "finding": finding, "reason": reason,
			"method": map[string]any{"id": "tests.pass", "version": "1.0.0"}, "body_commitment": strings.Repeat("b", 64)},
	}
	payload, _ := json.Marshal(stmt)
	return map[string]any{
		"record_id": strings.Repeat("c", 64),
		"envelope": map[string]any{"payloadType": "application/vnd.in-toto+json", "payload": base64.StdEncoding.EncodeToString(payload),
			"signatures": []any{map[string]any{"keyid": "k1", "sig": "c2ln"}}},
		"seal":       map[string]any{"state": "pending"},
		"price":      map[string]any{"credits": 1, "lines": []any{map[string]any{"item": "check", "credits": 1}}},
		"disclosure": map[string]any{"salt": "c2FsdA", "body": map[string]any{"statement": statement}},
	}
}

func okResult(answer map[string]any) map[string]any {
	text, _ := json.Marshal(answer)
	return map[string]any{"content": []any{map[string]any{"type": "text", "text": string(text)}}, "structuredContent": answer}
}

func newClient(t *testing.T, srv *httptest.Server, home string) *Client {
	t.Helper()
	c, err := New(Options{URL: srv.URL + "/mcp", Key: testKey, Home: home, Cmd: "hook stop", Version: "test", HTTP: srv.Client(), Keys: testKeys(t)})
	if err != nil {
		t.Fatal(err)
	}
	return c
}

// testKeys is the stand-in's key list.
func testKeys(t *testing.T) *KeyList {
	t.Helper()
	l, err := ReadKeyList(claimtest.List(), nil)
	if err != nil {
		t.Fatal(err)
	}
	return l
}

func testsPassClaim() Claim {
	return Claim{Method: "tests.pass", MethodMajor: 1, Params: map[string]any{}, Assertion: true,
		Evidence: []Evidence{{Slot: "log", Name: "go-test.json", MediaType: "application/x-ndjson", Bytes: []byte(`{"Action":"pass"}` + "\n")}},
		Label:    "row 1"}
}

func TestCheckReadsTheOutcomeFromTheSignedPayload(t *testing.T) {
	for _, sse := range []bool{false, true} {
		f := &fakeWitness{t: t, sse: sse, reply: func(map[string]any) map[string]any {
			return okResult(signedAnswer("SUPPORTED", "tests-passed", "", "The test output reports ..."))
		}}
		srv := httptest.NewServer(f)
		home := t.TempDir()
		res, err := newClient(t, srv, home).Check(context.Background(), testsPassClaim())
		srv.Close()
		if err != nil {
			t.Fatalf("sse=%v: %v", sse, err)
		}
		if res.Outcome != Supported || res.Finding != "tests-passed" || res.RecordID != strings.Repeat("c", 64) || res.Credits != 1 {
			t.Fatalf("sse=%v: got %+v", sse, res)
		}
		if res.Statement != "The test output reports ..." {
			t.Fatalf("sse=%v: statement %q", sse, res.Statement)
		}
		want := []string{"initialize", "notifications/initialized", "tools/call"}
		if strings.Join(f.calls, ",") != strings.Join(want, ",") {
			t.Fatalf("sse=%v: calls %v, want %v", sse, f.calls, want)
		}
	}
}

func TestCheckSendsTheFiveClaimKeysTheEvidenceAndPrivateOptions(t *testing.T) {
	f := &fakeWitness{t: t, reply: func(map[string]any) map[string]any {
		return okResult(signedAnswer("SUPPORTED", "tests-passed", "", ""))
	}}
	srv := httptest.NewServer(f)
	defer srv.Close()
	if _, err := newClient(t, srv, t.TempDir()).Check(context.Background(), testsPassClaim()); err != nil {
		t.Fatal(err)
	}
	a := f.args[0]
	if a["method"] != "tests.pass" || a["method_major"] != float64(1) || a["assertion"] != true {
		t.Fatalf("claim fields: %v", a)
	}
	if _, ok := a["statement"]; !ok || a["statement"] != nil {
		t.Fatalf("statement must be present and null for a mechanical claim: %v", a)
	}
	if p, ok := a["params"].(map[string]any); !ok || len(p) != 0 {
		t.Fatalf("params must be {}: %v", a["params"])
	}
	ev := a["evidence"].([]any)[0].(map[string]any)
	raw, _ := base64.StdEncoding.DecodeString(ev["content_b64"].(string))
	if ev["slot"] != "log" || ev["kind"] != "object" || string(raw) != `{"Action":"pass"}`+"\n" || ev["name"] != "go-test.json" {
		t.Fatalf("evidence: %v", ev)
	}
	opt := a["options"].(map[string]any)
	if opt["visibility"] != "private" {
		t.Fatalf("options: %v", opt)
	}
	if k, _ := a["idempotency_key"].(string); len(k) == 0 || len(k) > 128 {
		t.Fatalf("idempotency_key %q", k)
	}
}

func TestJudgeClaimAllowsTheProviderAndAsksOneModel(t *testing.T) {
	f := &fakeWitness{t: t, reply: func(map[string]any) map[string]any {
		return okResult(signedAnswer("NOT_SUPPORTED", "judged-contradicted", "", "x"))
	}}
	srv := httptest.NewServer(f)
	defer srv.Close()
	c := Claim{Method: "judge.supports", MethodMajor: 1, Params: map[string]any{}, Assertion: true, Statement: "reverse.go has a Reverse function",
		Evidence: []Evidence{{Slot: "evidence", Name: "reverse.go", MediaType: "text/plain", Bytes: []byte("package r\n")}}}
	res, err := newClient(t, srv, t.TempDir()).Check(context.Background(), c)
	if err != nil {
		t.Fatal(err)
	}
	if res.Outcome != NotSupported {
		t.Fatalf("outcome %q", res.Outcome)
	}
	opt := f.args[0]["options"].(map[string]any)
	m, _ := opt["models"].(map[string]any)
	if opt["allow_provider"] != true || m["count"] != float64(1) || f.args[0]["statement"] != "reverse.go has a Reverse function" {
		t.Fatalf("judge options: %v", f.args[0])
	}
}

func TestARefusalIsAServiceErrorWithItsStatusAndCode(t *testing.T) {
	f := &fakeWitness{t: t, reply: func(map[string]any) map[string]any {
		sc := map[string]any{"status": 402, "error": "insufficient_credits: the account has 0 credits available and this call needs 1 (HTTP 402)",
			"code": "insufficient_credits", "available": 0, "needed": 1}
		text, _ := json.Marshal(sc)
		return map[string]any{"content": []any{map[string]any{"type": "text", "text": string(text)}}, "structuredContent": sc, "isError": true}
	}}
	srv := httptest.NewServer(f)
	defer srv.Close()
	_, err := newClient(t, srv, t.TempDir()).Check(context.Background(), testsPassClaim())
	var se *ServiceError
	if !errors.As(err, &se) || se.Status != 402 || se.Code != "insufficient_credits" {
		t.Fatalf("got %v (%T)", err, err)
	}
	if strings.Contains(err.Error(), testKey) {
		t.Fatalf("the key is in the error: %v", err)
	}
}

func TestABadKeyIsAServiceError401(t *testing.T) {
	f := &fakeWitness{t: t}
	srv := httptest.NewServer(f)
	defer srv.Close()
	c, err := New(Options{URL: srv.URL + "/mcp", Keys: testKeys(t), Key: "odk_wrong", Home: t.TempDir(), HTTP: srv.Client()})
	if err != nil {
		t.Fatal(err)
	}
	_, err = c.Check(context.Background(), testsPassClaim())
	var se *ServiceError
	if !errors.As(err, &se) || se.Status != 401 {
		t.Fatalf("got %v", err)
	}
}

func TestEveryCallIsInTheEgressLogWithoutTheKey(t *testing.T) {
	f := &fakeWitness{t: t, reply: func(map[string]any) map[string]any {
		return okResult(signedAnswer("SUPPORTED", "tests-passed", "", ""))
	}}
	srv := httptest.NewServer(f)
	defer srv.Close()
	home := t.TempDir()
	if _, err := newClient(t, srv, home).Check(context.Background(), testsPassClaim()); err != nil {
		t.Fatal(err)
	}
	conns, err := egress.Read(home)
	if err != nil {
		t.Fatal(err)
	}
	if len(conns) != 3 {
		t.Fatalf("%d egress lines, want 3 (initialize, initialized, claim_check): %+v", len(conns), conns)
	}
	for _, c := range conns {
		if c.Via != "https" || c.Method != "POST" || c.Path != "/mcp" || c.Cmd != "hook stop" || !strings.HasPrefix(srv.URL, "http://"+c.Dest) {
			t.Fatalf("egress line %+v", c)
		}
	}
	b, _ := os.ReadFile(filepath.Join(home, "egress.jsonl"))
	if strings.Contains(string(b), testKey) || strings.Contains(string(b), "content_b64") {
		t.Fatalf("the egress log holds the key or a body: %s", b)
	}
}

func TestARedirectIsNotFollowed(t *testing.T) {
	var hit bool
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { hit = true }))
	defer other.Close()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, other.URL+"/mcp", http.StatusTemporaryRedirect)
	}))
	defer srv.Close()
	_, err := newClient(t, srv, t.TempDir()).Check(context.Background(), testsPassClaim())
	if err == nil || hit {
		t.Fatalf("err %v, redirect followed %v", err, hit)
	}
}

// The claims MCP's one public address (product decision, 27 Nov 2026: "remove claims-dev and witness-dev - mcp and api will go via
// evidence. subdomain").
func TestTheDefaultAddressIsTheEvidenceHost(t *testing.T) {
	if DefaultURL != "https://evidence.onedroid.ai/mcp" {
		t.Errorf("DefaultURL = %q, want https://evidence.onedroid.ai/mcp", DefaultURL)
	}
}

func TestTheAddressMustBeHTTPSOrThisMachine(t *testing.T) {
	for _, u := range []string{"http://evidence.onedroid.ai/mcp", "ftp://x/mcp", "https://user:pw@evidence.onedroid.ai/mcp", "https://evidence.onedroid.ai/mcp?x=1", ""} {
		if _, err := New(Options{URL: u, Key: testKey, Home: t.TempDir()}); err == nil {
			t.Errorf("%q accepted", u)
		}
	}
	for _, u := range []string{DefaultURL, "http://127.0.0.1:8080/mcp", "http://localhost/mcp"} {
		if _, err := New(Options{URL: u, Key: testKey, Home: t.TempDir()}); err != nil {
			t.Errorf("%q refused: %v", u, err)
		}
	}
	if _, err := New(Options{URL: DefaultURL, Key: "", Home: t.TempDir()}); err == nil {
		t.Error("an empty key accepted")
	}
}

func TestTheDeadlineStopsAHungWitness(t *testing.T) {
	release := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { <-release }))
	defer srv.Close()
	defer close(release)
	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()
	start := time.Now()
	_, err := newClient(t, srv, t.TempDir()).Check(ctx, testsPassClaim())
	if err == nil || time.Since(start) > 3*time.Second {
		t.Fatalf("err %v after %v", err, time.Since(start))
	}
}

func TestAnAnswerWithoutAReadablePayloadIsAnError(t *testing.T) {
	f := &fakeWitness{t: t, reply: func(map[string]any) map[string]any {
		a := signedAnswer("SUPPORTED", "tests-passed", "", "")
		a["envelope"].(map[string]any)["payload"] = "!!!not base64"
		return okResult(a)
	}}
	srv := httptest.NewServer(f)
	defer srv.Close()
	if _, err := newClient(t, srv, t.TempDir()).Check(context.Background(), testsPassClaim()); err == nil {
		t.Fatal("an unreadable payload was taken")
	}
}
