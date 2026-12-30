// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"io"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/OneDro1d/onedroid-indie/internal/claimcheck/claimtest"
	"github.com/OneDro1d/onedroid-indie/internal/recorder"
)

// The remote claims check (product decision, 26 Nov 2026: at the end of the turn Indie calls the claim witness and gets SUPPORTED,
// NOT_SUPPORTED or CANNOT_WITNESS for each claim; the user chooses whether it only shows the reply or asks the agent to
// fix). These tests drive the real paths: the Stop hook (cliHook, stopWith) and the command (run), against a fake MCP
// server on 127.0.0.1. No test reaches a real network.

const rcKey = "odk_cli_test_0000000000000000000000000000"

// rcCall is one claim_check the fake received.
type rcCall struct {
	Statement string
	Label     string
	Opts      map[string]any
	Evidence  []rcEv

	Method        string
	MethodMajor   float64
	Params        map[string]any
	Assertion     any
	StatementNull bool           // the statement was sent as JSON null
	Agent         map[string]any // the agent block, when the claim was signed
	Idem          string         // the idempotency key
}

type rcEv struct {
	Name  string
	Media string
	Bytes []byte
	Slot  string
	Kind  string
}

// rcReply is what the fake answers: a tool result, or (Status != 0) a raw HTTP answer.
type rcReply struct {
	Result map[string]any
	Status int
	Body   string
}

// rcFake is a stand-in for the claim witness's MCP endpoint (copied from internal/claimcheck's fakeWitness).
type rcFake struct {
	t       *testing.T
	reply   func(c rcCall) rcReply
	delay   time.Duration
	hang    bool
	release chan struct{}

	mu      sync.Mutex
	calls   []rcCall
	rpcs    []string
	inflite int
	maxIn   int
	badAuth bool

	agentKeys func() rcReply // claim_agent_keys; nil: the tool is unknown (as on a witness without it)
	keyLists  int            // claim_agent_keys calls
	signs     int            // the key it signs with, 1 when 0
	list      func() []byte  // not nil: the key list it publishes, nil for none now
	listGets  int            // how often it was asked for
	unsigned  bool           // send the answer as reply made it, not signed for the claim
}

func (f *rcFake) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/api/witness/keys" && f.list != nil {
		f.mu.Lock()
		f.listGets++
		l := f.list()
		f.mu.Unlock()
		if r.Header.Get("Authorization") != "" {
			f.t.Error("the user's key went with the request for the key list")
		}
		if l == nil {
			w.WriteHeader(http.StatusNotFound)
		}
		w.Write(l)
		return
	}
	if r.Header.Get("Authorization") != "Bearer "+rcKey {
		f.mu.Lock()
		f.badAuth = true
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
	if json.Unmarshal(body, &req) != nil {
		http.Error(w, "bad", 400)
		return
	}
	f.mu.Lock()
	f.rpcs = append(f.rpcs, req.Method)
	f.mu.Unlock()
	var result any
	switch req.Method {
	case "initialize":
		w.Header().Set("Mcp-Session-Id", "sess-1")
		result = map[string]any{"protocolVersion": "2025-06-18", "capabilities": map[string]any{}, "serverInfo": map[string]any{"name": "fake"}}
	case "notifications/initialized":
		w.WriteHeader(http.StatusAccepted)
		return
	case "tools/call":
		if req.Params.Name == "claim_agent_keys" {
			f.mu.Lock()
			f.keyLists++
			list := f.agentKeys
			f.mu.Unlock()
			if list == nil {
				out, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": req.ID, "error": map[string]any{"code": -32602, "message": "Unknown tool: claim_agent_keys"}})
				w.Header().Set("Content-Type", "application/json")
				w.Write(out)
				return
			}
			rep := list()
			if rep.Status != 0 {
				w.WriteHeader(rep.Status)
				io.WriteString(w, rep.Body)
				return
			}
			result = rep.Result
			break
		}
		a := req.Params.Arguments
		c := rcCall{Label: rcStr(a["label"])}
		c.Agent, _ = a["agent"].(map[string]any)
		c.Idem = rcStr(a["idempotency_key"])
		c.Statement, _ = a["statement"].(string)
		c.StatementNull = a["statement"] == nil
		c.Method, _ = a["method"].(string)
		c.MethodMajor, _ = a["method_major"].(float64)
		c.Params, _ = a["params"].(map[string]any)
		c.Assertion = a["assertion"]
		c.Opts, _ = a["options"].(map[string]any)
		if evs, ok := a["evidence"].([]any); ok {
			for _, e := range evs {
				m, _ := e.(map[string]any)
				b, _ := base64.StdEncoding.DecodeString(rcStr(m["content_b64"]))
				c.Evidence = append(c.Evidence, rcEv{Name: rcStr(m["name"]), Media: rcStr(m["media_type"]), Bytes: b,
					Slot: rcStr(m["slot"]), Kind: rcStr(m["kind"])})
			}
		}
		f.mu.Lock()
		f.calls = append(f.calls, c)
		f.inflite++
		if f.inflite > f.maxIn {
			f.maxIn = f.inflite
		}
		f.mu.Unlock()
		defer func() {
			f.mu.Lock()
			f.inflite--
			f.mu.Unlock()
		}()
		if f.hang {
			select {
			case <-f.release:
			case <-r.Context().Done():
			}
			return
		}
		if f.delay > 0 {
			time.Sleep(f.delay)
		}
		rep := f.reply(c)
		if rep.Status != 0 {
			w.WriteHeader(rep.Status)
			io.WriteString(w, rep.Body)
			return
		}
		result = rep.Result
		if m, ok := result.(map[string]any); ok && !f.unsigned {
			claimtest.SignAs(max(1, f.signs), m, a)
		}
	default:
		http.Error(w, "method", 400)
		return
	}
	out, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": req.ID, "result": result})
	w.Header().Set("Content-Type", "application/json")
	w.Write(out)
}

func rcStr(v any) string {
	s, _ := v.(string)
	return s
}

func (f *rcFake) claimCalls() []rcCall {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]rcCall(nil), f.calls...)
}

// rcAnswer is a witness answer for a private judge.supports record: outcome, finding, reason in the signed payload, 11
// credits, and the disclosure with the models' quotes (offsets into the first evidence item).
func rcAnswer(outcome, finding, reason, statement string, quoteStart, quoteEnd int) rcReply {
	stmt := map[string]any{
		"_type":         "https://in-toto.io/Statement/v1",
		"subject":       []any{map[string]any{"name": "claim", "digest": map[string]any{"sha256": strings.Repeat("a", 64)}}},
		"predicateType": "https://onedroid.ai/witness/claim/v1",
		"predicate": map[string]any{"visibility": "private", "outcome": outcome, "finding": finding, "reason": reason,
			"method": map[string]any{"id": "judge.supports", "version": "1.0.0"}},
	}
	payload, _ := json.Marshal(stmt)
	body := map[string]any{"statement": statement}
	if quoteEnd > quoteStart {
		body["judgment"] = map[string]any{"runs": []any{map[string]any{"model": "openai/gpt-4.1-mini", "finding": finding,
			"quotes": []any{map[string]any{"source": 0, "start": quoteStart, "end": quoteEnd}}}}}
	}
	ans := map[string]any{
		"record_id": sha(statement),
		"envelope": map[string]any{"payloadType": "application/vnd.in-toto+json", "payload": base64.StdEncoding.EncodeToString(payload),
			"signatures": []any{map[string]any{"keyid": "k1", "sig": "c2ln"}}},
		"seal":       map[string]any{"state": "pending"},
		"price":      map[string]any{"credits": 11},
		"disclosure": map[string]any{"salt": "c2FsdA", "body": body},
	}
	text, _ := json.Marshal(ans)
	return rcReply{Result: map[string]any{"content": []any{map[string]any{"type": "text", "text": string(text)}}, "structuredContent": ans}}
}

func rcSupported(c rcCall) rcReply {
	return rcAnswer("SUPPORTED", "judged-supports", "", c.Statement, 0, 0)
}

func rcRefusal(status int, code string) rcReply {
	sc := map[string]any{"status": status, "error": code + ": the account cannot pay", "code": code}
	text, _ := json.Marshal(sc)
	return rcReply{Result: map[string]any{"content": []any{map[string]any{"type": "text", "text": string(text)}}, "structuredContent": sc, "isError": true}}
}

// rcStart makes the session (auditSession), the fake witness, stores the key and turns the mode on through the real
// commands. mode "" leaves the check off (the key is still stored).
func rcStart(t *testing.T, f *rcFake, calls []auditCall, mode string, extra ...string) (dir, tp string, srv *httptest.Server) {
	t.Helper()
	t.Setenv("ONEDROID_WITNESS_KEY", "")
	home := t.TempDir() // no agent key unless a test makes one: never the real ~/.config/onedroid
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	dir, tp = auditSession(t, calls)
	f.t = t
	f.release = make(chan struct{})
	srv = httptest.NewServer(f)
	t.Cleanup(srv.Close)
	t.Cleanup(func() { close(f.release) }) // runs before srv.Close: a hung handler lets go
	var o, e bytes.Buffer
	if code := run([]string{"claims", "remote", "key"}, strings.NewReader(rcKey+"\n"), &o, &e); code != 0 {
		t.Fatalf("claims remote key: %d %s %s", code, o.String(), e.String())
	}
	knownWitness(t, srv.URL)
	if mode != "" {
		o.Reset()
		e.Reset()
		args := append([]string{"claims", "remote", mode, "--url", srv.URL + "/mcp", "--yes"}, extra...)
		if code := run(args, strings.NewReader(""), &o, &e); code != 0 {
			t.Fatalf("claims remote %s: %d %s %s", mode, code, o.String(), e.String())
		}
	}
	return dir, tp, srv
}

// knownWitness is a person's earlier yes to the stand-in's keys (`claims remote url` in a terminal).
func knownWitness(t *testing.T, url string) {
	t.Helper()
	if err := saveWitnessKeys(recorder.Store{Dir: recorder.Home()}, url, claimtest.List()); err != nil {
		t.Fatal(err)
	}
}

// rcRecord is the id of the kept record of the stand-in's answer about statement (claimtest.Sign keeps the id it was made up with).
func rcRecord(t *testing.T, statement string) string {
	t.Helper()
	files, _ := filepath.Glob(filepath.Join(recorder.Home(), "claims-remote", "records", "*.json"))
	for _, f := range files {
		var k struct {
			RecordID string `json:"record_id"`
			Envelope struct {
				Payload []byte `json:"payload"`
			} `json:"envelope"`
		}
		b, err := os.ReadFile(f)
		if err == nil && json.Unmarshal(b, &k) == nil && strings.Contains(string(k.Envelope.Payload), sha(statement)) {
			return k.RecordID
		}
	}
	t.Fatalf("no kept record about %q among %v", statement, files)
	return ""
}

func rcRun(t *testing.T, stdin string, args ...string) (int, string, string) {
	t.Helper()
	var o, e bytes.Buffer
	code := run(append([]string{"claims", "remote"}, args...), strings.NewReader(stdin), &o, &e)
	return code, o.String(), e.String()
}

const (
	rcRow1 = `{"id":"C-001","text":"Reverse is defined","kind":"rule","evidence":[{"file":"reverse.go","line":4}]}`
	rcRow2 = `{"id":"C-002","text":"it is on line 50","kind":"rule","evidence":[{"file":"reverse.go","line":50}]}`
	rcRow3 = `{"id":"C-003","text":"the package is named reverse","kind":"rule","evidence":[{"file":"reverse.go","line":1}]}`
)

func rcAudits(t *testing.T) string {
	t.Helper()
	b, _ := os.ReadFile(filepath.Join(os.Getenv("VALOR_HOME"), "audits", "aaaaaaaa-1111-2222-3333-444444444444.jsonl"))
	return string(b)
}

// ---------- settings and the command ----------

func TestRemoteKeyIsStoredPrivatelyAndNeverPrinted(t *testing.T) {
	t.Setenv("ONEDROID_WITNESS_KEY", "")
	home := filepath.Join(t.TempDir(), "valor")
	t.Setenv("VALOR_HOME", home)
	keyPath := filepath.Join(home, "claims-remote", "key")

	for _, bad := range []string{"", "not-a-key\n", "odk_has space in it\n", "sk_wrong_prefix_0000\n"} {
		if code, out, errs := rcRun(t, bad, "key"); code != 1 {
			t.Errorf("key %q: want exit 1, got %d %s %s", bad, code, out, errs)
		}
		if _, err := os.Stat(keyPath); err == nil {
			t.Fatalf("key %q was stored", bad)
		}
	}
	// a link planted at the key's place is replaced, never followed
	other := filepath.Join(t.TempDir(), "other")
	os.WriteFile(other, []byte("untouched\n"), 0o600)
	os.MkdirAll(filepath.Dir(keyPath), 0o700)
	if err := os.Symlink(other, keyPath); err != nil && runtime.GOOS != "windows" {
		t.Fatal(err)
	}
	code, out, errs := rcRun(t, rcKey+"\n", "key")
	if code != 0 || strings.Contains(out+errs, rcKey) {
		t.Fatalf("key: %d %q %q (the key must never be printed)", code, out, errs)
	}
	if b, _ := os.ReadFile(other); string(b) != "untouched\n" {
		t.Errorf("the key was written through a planted link: %q", b)
	}
	fi, err := os.Lstat(keyPath)
	if err != nil || !fi.Mode().IsRegular() {
		t.Fatalf("key file: %v %v", fi, err)
	}
	if runtime.GOOS != "windows" && fi.Mode().Perm() != 0o600 {
		t.Errorf("key mode %v, want 0600", fi.Mode().Perm())
	}
	if b, _ := os.ReadFile(keyPath); strings.TrimSpace(string(b)) != rcKey || strings.Count(string(b), "\n") != 1 {
		t.Errorf("key file: %q (one line)", b)
	}
	code, out, _ = rcRun(t, "", "status")
	if code != 0 || !strings.Contains(out, "key: set (file)") || strings.Contains(out, rcKey) {
		t.Errorf("status: %d %s", code, out)
	}
	t.Setenv("ONEDROID_WITNESS_KEY", "odk_from_environment_000000000000")
	if _, out, _ = rcRun(t, ""); !strings.Contains(out, "key: set (environment)") || strings.Contains(out, "odk_from_environment") {
		t.Errorf("status with the environment key: %s", out)
	}
	t.Setenv("ONEDROID_WITNESS_KEY", "")
	if code, out, _ = rcRun(t, "", "key", "--remove"); code != 0 {
		t.Fatalf("key --remove: %d %s", code, out)
	}
	if _, err := os.Stat(keyPath); err == nil {
		t.Error("the key survived key --remove")
	}
	if _, out, _ = rcRun(t, "", "status"); !strings.Contains(out, "key: not set") {
		t.Errorf("status after removal: %s", out)
	}
}

func TestRemoteShowAndFixNeedAKeyAndConsent(t *testing.T) {
	t.Setenv("ONEDROID_WITNESS_KEY", "")
	home := filepath.Join(t.TempDir(), "valor")
	t.Setenv("VALOR_HOME", home)

	if _, out, _ := rcRun(t, "", "status"); !strings.Contains(out, "off") || !strings.Contains(out, "key: not set") {
		t.Errorf("default status: %s", out)
	}
	// no key: refused, says how
	code, _, errs := rcRun(t, "", "fix", "--yes")
	if code != 1 || !strings.Contains(errs, "onedroid claims remote key") {
		t.Fatalf("fix without a key: %d %q", code, errs)
	}
	if _, out, _ := rcRun(t, "", "status"); !strings.Contains(out, "off") {
		t.Errorf("a refused fix changed the mode: %s", out)
	}
	if code, _, _ := rcRun(t, rcKey+"\n", "key"); code != 0 {
		t.Fatal("key")
	}
	// no consent: the text is shown, nothing is turned on
	code, out, errs := rcRun(t, "", "show")
	if code != 1 {
		t.Fatalf("show without --yes: want exit 1, got %d %s %s", code, out, errs)
	}
	text := out + errs
	// what the user agrees to stays true when the witness's model list or prices change (product decision, 27 Nov 2026:
	// "make sure the consent text is universal, let's mention commercial, publicly
	// available and open weight AI models"): the route, the kinds of model, where the models and prices are listed
	for _, want := range []string{"at https://evidence.onedroid.ai/mcp.", "with no AI model: 1 credit", "through OpenRouter",
		"commercial, publicly available or open-weight models", "run by their makers or by hosting providers",
		"1 credit plus the listed price of each model run", "sealed in a batch anchored on Base mainnet: at least 1 credit more", "https://evidence.onedroid.ai/api/witness/price.",
		"private", "keeps no copy of the evidence", "--yes", "onedroid claims remote off"} {
		if !strings.Contains(text, want) {
			t.Errorf("consent text lacks %q:\n%s", want, text)
		}
	}
	// no model, vendor, host or price that changes with the witness's list
	// nor the witness's old addresses, which are being removed (product decision, 27 Nov 2026:
	// "remove claims-dev and witness-dev - mcp and api will go via evidence. subdomain")
	// (the API too: the price list is on the evidence host, not the app's BFF)
	for _, bad := range []string{"drex", "nace", "DeepInfra", "OpenAI", "Google", "Mistral", "11 credits", "US$", "claims" + "-dev", "witness" + "-dev", "app.onedroid.ai", "/bff/"} {
		if strings.Contains(text, bad) {
			t.Errorf("consent text names %q, which changes with the witness's list:\n%s", bad, text)
		}
	}
	if _, out, _ := rcRun(t, "", "status"); !strings.Contains(out, "off") {
		t.Errorf("show without consent turned the check on: %s", out)
	}
	for _, bad := range [][]string{{"show", "--yes", "--rounds", "11"}, {"fix", "--yes", "--rounds", "-1"}, {"fix", "--yes", "--url", "http://example.com/mcp"}, {"fix", "--yes", "--url", "ftp://x/mcp"}} {
		if code, _, _ := rcRun(t, "", bad...); code == 0 {
			t.Errorf("%v: accepted", bad)
		}
	}
	// consent given: on, with the time recorded
	before := time.Now().UTC().Add(-time.Second)
	knownWitness(t, "http://127.0.0.1:1/mcp")
	if code, out, errs := rcRun(t, "", "fix", "--yes", "--rounds", "4", "--url", "http://127.0.0.1:1/mcp"); code != 0 {
		t.Fatalf("fix --yes: %d %s %s", code, out, errs)
	}
	_, out, _ = rcRun(t, "", "status")
	for _, want := range []string{"fix", "http://127.0.0.1:1/mcp", "4", "key: set (file)", "consent"} {
		if !strings.Contains(out, want) {
			t.Errorf("status lacks %q:\n%s", want, out)
		}
	}
	b, _ := os.ReadFile(filepath.Join(home, "config.json"))
	var cfg map[string]any
	json.Unmarshal(b, &cfg)
	ts, err := time.Parse(time.RFC3339, rcStr(cfg["claims_remote_consent"]))
	if err != nil || ts.Before(before) || cfg["claims_remote"] != "fix" || cfg["claims_remote_rounds"] != float64(4) {
		t.Errorf("config: %s (%v)", b, err)
	}
	// fix with `claims fix off`: the status warns that nothing is sent back
	run([]string{"claims", "fix", "off"}, nil, io.Discard, io.Discard)
	if _, out, _ := rcRun(t, "", "status"); !strings.Contains(out, "claims fix off") {
		t.Errorf("status lacks the fix-off warning:\n%s", out)
	}
	// off
	if code, _, _ := rcRun(t, "", "off"); code != 0 {
		t.Fatal("off")
	}
	_, out, _ = rcRun(t, "", "status")
	if !strings.Contains(out, "off") || strings.Contains(out, "claims fix off") {
		t.Errorf("status after off:\n%s", out)
	}
	// a typed answer also counts, when stdin is a terminal: not testable here; a pipe is not one, so --yes is needed
	if code, _, _ := rcRun(t, "y\n", "show"); code == 0 {
		t.Error("a piped y was taken as consent")
	}
}

// ---------- off means off ----------

// Since 28 Nov 2026 the default address is the production witness (witness team, 28 Nov 2026): no text says "dev witness only", and the refusal without a key says
// where a key is made (the production key page, which asks a signed-out browser to sign in; dev keys do not work there).
func TestRemoteTextNamesTheProductionWitness(t *testing.T) {
	t.Setenv("ONEDROID_WITNESS_KEY", "")
	t.Setenv("VALOR_HOME", filepath.Join(t.TempDir(), "valor"))

	if _, out, errs := rcRun(t, "", "status"); strings.Contains(out+errs, "dev witness") {
		t.Errorf("status still says dev witness: %s %s", out, errs)
	}
	code, out, errs := rcRun(t, "", "show", "--yes")
	if code != 1 || !strings.Contains(errs, "https://evidence.onedroid.ai/account/api-keys") {
		t.Errorf("show without a key should name where a key comes from: %d %q %q", code, out, errs)
	}
}

func TestRemoteOffConnectsNowhere(t *testing.T) {
	f := &rcFake{reply: rcSupported}
	dir, tp, _ := rcStart(t, f, nil, "") // the key is stored, the check never turned on
	a := stopWith(t, dir, tp, block(rcRow1))
	if len(f.claimCalls()) != 0 || len(f.rpcs) != 0 {
		t.Fatalf("off: the witness was called: %v %v", f.rpcs, f.claimCalls())
	}
	// B14: the only word on the witness is that it did not check the claims
	if m := a["systemMessage"]; !strings.HasSuffix(m, "\nclaims not checked by witness (witness off)") || strings.Count(m, "witness") != 2 {
		t.Errorf("off: the audit should say only 'claims not checked by witness (witness off)': %v", a)
	}
	if _, err := os.Stat(filepath.Join(os.Getenv("VALOR_HOME"), "egress.jsonl")); err == nil {
		t.Error("off: an egress line was written")
	}
}

func TestRemoteNeedsConsentAndAKeyAtRunTime(t *testing.T) {
	f := &rcFake{reply: rcSupported}
	dir, tp, srv := rcStart(t, f, nil, "")
	home := os.Getenv("VALOR_HOME")
	// the mode set by hand without a consent time (an edited config): nothing connects
	os.WriteFile(filepath.Join(home, "config.json"), []byte(`{"claims_remote":"show","claims_remote_url":"`+srv.URL+`/mcp"}`), 0o600)
	stopWith(t, dir, tp, block(rcRow1))
	if len(f.rpcs) != 0 {
		t.Fatalf("no consent: the witness was called: %v", f.rpcs)
	}
	// with the consent, but no key
	os.WriteFile(filepath.Join(home, "config.json"), []byte(`{"claims_remote":"show","claims_remote_url":"`+srv.URL+`/mcp","claims_remote_consent":"2026-11-26T10:00:00Z"}`), 0o600)
	os.Remove(filepath.Join(home, "claims-remote", "key"))
	stopWith(t, dir, tp, block(rcRow1))
	if len(f.rpcs) != 0 {
		t.Fatalf("no key: the witness was called: %v", f.rpcs)
	}
}

// ---------- show ----------

func TestRemoteShowAnswersEachRowAndTheDifferences(t *testing.T) {
	reply := map[string]rcReply{
		"Reverse is defined":           rcAnswer("NOT_SUPPORTED", "judged-contradicted", "", "Reverse is defined", 0, 7),
		"it is on line 50":             rcSupported(rcCall{Statement: "it is on line 50"}),
		"the package is named reverse": rcSupported(rcCall{Statement: "the package is named reverse"}),
	}
	f := &rcFake{reply: func(c rcCall) rcReply { return reply[c.Statement] }}
	dir, tp, _ := rcStart(t, f, nil, "show")
	run([]string{"claims", "fix", "off"}, nil, io.Discard, io.Discard) // so Indie's own red row is only shown
	rows := []string{rcRow1, rcRow2, rcRow3,
		`{"id":"C-004","text":"a claim with no evidence","kind":"rule","evidence":[]}`,
		`{"id":"C-005","text":"I will add tests next","kind":"promise","evidence":[{"file":"reverse.go","line":1}]}`}
	a := stopWith(t, dir, tp, block(rows...))
	m := a["systemMessage"]
	if a["decision"] != "" || m == "" {
		t.Fatalf("show: want only the audit message, got %v", a)
	}
	for _, want := range []string{
		"🟢 C-001 Reverse is defined", "witness: NOT SUPPORTED (judged-contradicted)",
		"🔴 C-002 it is on line 50", "witness: SUPPORTED (judged-supports)",
		"witness: not sent: not valid", "witness: not sent: a promise",
		"Claim witness: 2 SUPPORTED, 1 NOT SUPPORTED", "2 not sent", "33 credits",
		"C-001 (Indie 🟢, witness NOT SUPPORTED)", "C-002 (Indie 🔴, witness SUPPORTED)",
	} {
		if !strings.Contains(m, want) {
			t.Errorf("show message lacks %q:\n%s", want, m)
		}
	}
	if strings.Contains(m, "C-003 (Indie") {
		t.Errorf("C-003 agrees with Indie but is named as a difference:\n%s", m)
	}
	if n := len(f.claimCalls()); n != 3 {
		t.Errorf("sent %d claims, want 3 (the invalid row and the promise are not sent)", n)
	}
	// what was sent: the statement, the judge options, the file, a label
	for _, c := range f.claimCalls() {
		if c.Statement == "Reverse is defined" {
			if len(c.Evidence) != 1 || c.Evidence[0].Name != "reverse.go" || c.Evidence[0].Media != "text/plain" ||
				!strings.Contains(string(c.Evidence[0].Bytes), "func Reverse") {
				t.Errorf("evidence sent: %+v", c.Evidence)
			}
			if c.Opts["allow_provider"] != true || c.Opts["visibility"] != "private" {
				t.Errorf("options: %v", c.Opts)
			}
			if !strings.Contains(c.Label, "aaaaaaaa-1111-2222-3333-444444444444 #") || !strings.HasSuffix(c.Label, " C-001") {
				t.Errorf("label %q", c.Label)
			}
		}
	}
	// the audit file keeps each row's answer
	au := rcAudits(t)
	for _, want := range []string{`"remote":{"outcome":"NOT_SUPPORTED","finding":"judged-contradicted"`, `"credits":11`, `"note":"not sent: a promise`} {
		if !strings.Contains(au, want) {
			t.Errorf("audits file lacks %q:\n%s", want, au)
		}
	}
}

// Show never sends the witness's findings back, even with `claims fix` on (the default).
func TestRemoteShowNeverSendsTheWitnessBack(t *testing.T) {
	f := &rcFake{reply: func(c rcCall) rcReply {
		return rcAnswer("NOT_SUPPORTED", "judged-contradicted", "", c.Statement, 0, 0)
	}}
	dir, tp, _ := rcStart(t, f, nil, "show")
	for i := 0; i < 3; i++ {
		a := stopWith(t, dir, tp, block(rcRow1))
		if a["decision"] != "" || !strings.Contains(a["systemMessage"], "witness: NOT SUPPORTED") {
			t.Fatalf("stop %d: show must only report: %v", i, a)
		}
	}
}

// ---------- fix ----------

func TestRemoteFixSendsTheWitnessFindingBack(t *testing.T) {
	f := &rcFake{reply: func(c rcCall) rcReply {
		switch c.Statement {
		case "Reverse is defined":
			return rcAnswer("NOT_SUPPORTED", "judged-contradicted", "", c.Statement, 0, 12) // "package reve"
		case "it is injected":
			return rcAnswer("CANNOT_WITNESS", "", "possible-injection", c.Statement, 0, 0)
		case "it is silent":
			return rcAnswer("CANNOT_WITNESS", "", "judged-silent", c.Statement, 0, 0)
		}
		return rcSupported(c)
	}}
	dir, tp, _ := rcStart(t, f, nil, "fix")
	rows := []string{rcRow1,
		`{"id":"C-002","text":"it is injected","kind":"rule","evidence":[{"file":"reverse.go","line":1}]}`,
		`{"id":"C-003","text":"it is silent","kind":"rule","evidence":[{"file":"reverse.go","line":1}]}`,
		`{"id":"C-004","text":"the package is named reverse","kind":"rule","evidence":[{"file":"reverse.go","line":1}]}`}
	a := stopWith(t, dir, tp, block(rows...))
	r := a["reason"]
	if a["decision"] != "block" || !strings.Contains(r, "check 1 of 3") {
		t.Fatalf("round 1: want a send-back (check 1 of 3), got %v", a)
	}
	for _, want := range []string{"C-001", "NOT SUPPORTED", "judged-contradicted", `"package reve"`, "C-003", "CANNOT WITNESS", "judged-silent",
		"To fix: correct the code, the claim or its evidence (cite the file line or the command output that shows it), then submit your claims again."} {
		if !strings.Contains(r, want) {
			t.Errorf("reason lacks %q:\n%s", want, r)
		}
	}
	for _, not := range []string{"C-002", "possible-injection", "C-004"} {
		if strings.Contains(r, not) {
			t.Errorf("reason names %q, which is not for the agent to fix:\n%s", not, r)
		}
	}
	// the agent changes the file: new bytes, a new check; the witness now supports every claim, so the turn ends
	os.WriteFile(filepath.Join(dir, "reverse.go"), []byte("package reverse\n\n// Reverse reverses s.\nfunc Reverse(s string) string {\n\treturn s + \"\"\n}\n"), 0o600)
	f.reply = rcSupported
	a = stopWith(t, dir, tp, block(rows...))
	if a["decision"] != "" || !strings.Contains(a["systemMessage"], "witness: SUPPORTED") {
		t.Fatalf("round 2, all supported: want the message only, got %v", a)
	}
	if strings.Contains(a["systemMessage"], "NOT SUPPORTED") && !strings.Contains(a["systemMessage"], "CANNOT WITNESS") {
		t.Errorf("round 2 still shows an old answer:\n%s", a["systemMessage"])
	}
}

// CANNOT_WITNESS says the evidence sent does not speak to the claim, not that the claim is false. Seen live on
// the dev witness (26 Nov): sent back with the NOT_SUPPORTED wording, the agent withdrew a true claim. The send-back asks
// for the evidence instead, and only a NOT_SUPPORTED line is asked to change the code or the claim.
func TestRemoteFixAsksForEvidenceNotWithdrawalOnCannotWitness(t *testing.T) {
	f := &rcFake{reply: func(c rcCall) rcReply {
		switch c.Statement {
		case "Reverse is defined":
			return rcAnswer("NOT_SUPPORTED", "judged-contradicted", "", c.Statement, 0, 12)
		case "it is silent":
			return rcAnswer("CANNOT_WITNESS", "", "judged-silent", c.Statement, 0, 0)
		}
		return rcSupported(c)
	}}
	dir, tp, _ := rcStart(t, f, nil, "fix")
	rows := []string{rcRow1, `{"id":"C-003","text":"it is silent","kind":"rule","evidence":[{"file":"reverse.go","line":1}]}`}
	a := stopWith(t, dir, tp, block(rows...))
	r := a["reason"]
	if a["decision"] != "block" {
		t.Fatalf("want a send-back, got %v", a)
	}
	lineOf := func(id string) string {
		for _, l := range strings.Split(r, "\n") {
			if strings.Contains(l, " "+id+" ") {
				return l
			}
		}
		t.Fatalf("no line for %s in:\n%s", id, r)
		return ""
	}
	silent, contra := lineOf("C-003"), lineOf("C-001")
	for _, want := range []string{"CANNOT WITNESS (judged-silent)", "does not mean the claim is false", "do not withdraw it for this",
		"add or name the evidence that shows it"} {
		if !strings.Contains(silent, want) {
			t.Errorf("CANNOT_WITNESS line lacks %q:\n%s", want, silent)
		}
	}
	if strings.Contains(silent, "correct the code, the claim") {
		t.Errorf("CANNOT_WITNESS line asks to change the code or the claim:\n%s", silent)
	}
	if !strings.Contains(contra, "correct the code, the claim or its evidence") || strings.Contains(contra, "do not withdraw") {
		t.Errorf("NOT_SUPPORTED line must keep the fix ask:\n%s", contra)
	}
	if strings.Contains(strings.SplitN(r, "\n", 2)[0], "or withdraw it.") {
		t.Errorf("the header tells every line it may be withdrawn:\n%s", r)
	}
}

func TestRemoteFixIsCappedAtTheRoundsAndCachesIdenticalChecks(t *testing.T) {
	f := &rcFake{reply: func(c rcCall) rcReply {
		return rcAnswer("NOT_SUPPORTED", "judged-contradicted", "", c.Statement, 0, 0)
	}}
	dir, tp, _ := rcStart(t, f, nil, "fix", "--rounds", "2")
	for i := 1; i <= 2; i++ {
		a := stopWith(t, dir, tp, block(rcRow1))
		if a["decision"] != "block" || !strings.Contains(a["reason"], "check "+string(rune('0'+i))+" of 2") {
			t.Fatalf("round %d: want a send-back (of 2), got %v", i, a)
		}
	}
	a := stopWith(t, dir, tp, block(rcRow1))
	if a["decision"] != "" || !strings.Contains(a["systemMessage"], "sent back 2 times") || !strings.Contains(a["systemMessage"], "witness: NOT SUPPORTED") {
		t.Fatalf("round 3: the cap holds, want the message with what is left, got %v", a)
	}
	// the same claim with the same evidence is sent once; the later rounds use the cached answer and say so
	if n := len(f.claimCalls()); n != 1 {
		t.Errorf("the witness was called %d times for one claim with the same evidence, want 1", n)
	}
	if !strings.Contains(a["systemMessage"], "cached") {
		t.Errorf("the cached answer is not said to be cached:\n%s", a["systemMessage"])
	}
	// a new prompt starts the count again
	cliHook(t, "UserPromptSubmit", map[string]any{"prompt": "again"})
	if a := stopWith(t, dir, tp, block(rcRow1)); a["decision"] != "block" || !strings.Contains(a["reason"], "check 1 of 2") {
		t.Fatalf("after a new prompt: %v", a)
	}
	files, _ := filepath.Glob(filepath.Join(os.Getenv("VALOR_HOME"), "claims-remote", "cache", "*.json"))
	if len(files) != 1 {
		t.Fatalf("cache files: %v", files)
	}
	if runtime.GOOS != "windows" {
		if fi, _ := os.Stat(files[0]); fi.Mode().Perm() != 0o600 {
			t.Errorf("cache file mode %v", fi.Mode().Perm())
		}
	}
}

func TestRemoteFixOffNeverSendsBackButShows(t *testing.T) {
	f := &rcFake{reply: func(c rcCall) rcReply { return rcAnswer("NOT_SUPPORTED", "judged-contradicted", "", c.Statement, 0, 0) }}
	dir, tp, _ := rcStart(t, f, nil, "fix")
	run([]string{"claims", "fix", "off"}, nil, io.Discard, io.Discard)
	a := stopWith(t, dir, tp, block(rcRow1))
	if a["decision"] != "" || !strings.Contains(a["systemMessage"], "witness: NOT SUPPORTED") {
		t.Fatalf("claims fix off: want only the message, got %v", a)
	}
}

// ---------- rows that are not sent, and what is sent ----------

func TestRemoteRowsThatAreNotSent(t *testing.T) {
	f := &rcFake{reply: rcSupported}
	dir, tp, _ := rcStart(t, f, []auditCall{{id: "toolu_1", cmd: "go vet ./...", out: "ok\n"}}, "show")
	run([]string{"claims", "fix", "off"}, nil, io.Discard, io.Discard) // so the audit's own red rows are only shown, in full
	long := strings.Repeat("x", 2500)                                  // over the format's 2000 characters: not valid, so not sent (and never cut)
	rows := []string{
		`{"id":"C-001","text":"bad kind","kind":"nonsense","evidence":[{"file":"reverse.go","line":4}]}`,
		`{"id":"C-002","text":"promised","kind":"promise","evidence":[]}`,
		`{"id":"C-003","text":"no pointer","kind":"rule","evidence":[]}`,
		`{"id":"C-004","text":"only a record","kind":"rule","evidence":[{"record":"aaaaaaaa-1111-2222-3333-444444444444#1"}]}`,
		`{"id":"C-005","text":"` + long + `","kind":"rule","evidence":[{"file":"reverse.go","line":4}]}`,
		`{"id":"C-006","text":"the file is not there","kind":"rule","evidence":[{"file":"nope.go","line":1}]}`,
		`{"id":"C-007","text":"the output is not recorded","kind":"process","evidence":[{"command":"go vet ./...","output_sha256":"` + strings.Repeat("ab", 32) + `"}]}`,
		`{"id":"C-008","text":"a path outside the repo","kind":"rule","evidence":[{"file":"../../etc/hostname","line":1}]}`,
	}
	a := stopWith(t, dir, tp, block(rows...))
	if n := len(f.claimCalls()); n != 0 {
		t.Fatalf("%d claims were sent, none should be: %v", n, f.claimCalls())
	}
	m := a["systemMessage"] + a["reason"]
	if got := strings.Count(m, "witness: not sent:"); got < 8 {
		t.Errorf("want one 'not sent' reason per row (8), got %d:\n%s", got, m)
	}
	au := rcAudits(t)
	for _, want := range []string{"only record pointers", "no evidence", "not found on this machine", "not valid"} {
		if !strings.Contains(au, want) {
			t.Errorf("audits file lacks the reason %q:\n%s", want, au)
		}
	}
	if len(f.rpcs) != 0 {
		t.Errorf("nothing was to be sent, yet the witness was contacted: %v", f.rpcs)
	}
}

func TestRemoteEvidenceIsCappedAtFiveAndWindowed(t *testing.T) {
	f := &rcFake{reply: rcSupported}
	tail := strings.Repeat("0123456789", 15000) + "\nok  example.com/pkg  0.01s\n" // 150 KB of output; its summary is at the end
	dir, tp, _ := rcStart(t, f, []auditCall{{id: "toolu_t", cmd: "go test ./...", out: tail}}, "show")
	var ptrs []string
	for i := 1; i <= 7; i++ {
		name := "f" + string(rune('0'+i)) + ".txt"
		os.WriteFile(filepath.Join(dir, name), []byte("content of "+name+"\n"), 0o600)
		ptrs = append(ptrs, `{"file":"`+name+`","line":1}`)
	}
	var big strings.Builder
	for i := 1; i <= 3000; i++ { // 300 KB
		big.WriteString("line " + strings.Repeat("0", 4-len(itoa(i))) + itoa(i) + " " + strings.Repeat("-", 90) + "\n")
	}
	os.WriteFile(filepath.Join(dir, "big.txt"), []byte(big.String()), 0o600)
	rows := []string{
		`{"id":"C-001","text":"seven files","kind":"rule","evidence":[` + strings.Join(ptrs, ",") + `]}`,
		`{"id":"C-002","text":"a big file","kind":"rule","evidence":[{"file":"big.txt","line":1500}]}`,
		`{"id":"C-003","text":"the tests pass","kind":"process","evidence":[{"command":"go test ./...","output_sha256":"` + sha(tail) + `"}]}`,
	}
	a := stopWith(t, dir, tp, block(rows...))
	byStmt := map[string]rcCall{}
	for _, c := range f.claimCalls() {
		byStmt[c.Statement] = c
	}
	seven := byStmt["seven files"]
	if len(seven.Evidence) != 5 {
		t.Errorf("seven pointers: %d evidence items sent, want 5", len(seven.Evidence))
	}
	if !strings.Contains(a["systemMessage"]+rcAudits(t), "2 left out") {
		t.Errorf("the cap is not said:\n%s\n%s", a["systemMessage"], rcAudits(t))
	}
	bg := byStmt["a big file"]
	if len(bg.Evidence) != 1 || bg.Evidence[0].Name != "big.txt:1400-1600" {
		t.Fatalf("big file evidence: %+v", bg.Evidence)
	}
	lines := strings.Split(big.String(), "\n")
	if want := strings.Join(lines[1399:1600], "\n"); string(bg.Evidence[0].Bytes) != want {
		t.Errorf("big file window: %d bytes, want the lines 1400-1600 (%d bytes)", len(bg.Evidence[0].Bytes), len(want))
	}
	ts := byStmt["the tests pass"]
	// the command line, then the output's last 100 KB (the witness's model sees no item name: TestRemoteCommandEvidenceShowsTheCommand)
	if len(ts.Evidence) != 1 || string(ts.Evidence[0].Bytes) != "$ go test ./...\n"+tail[len(tail)-100*1024:] {
		t.Errorf("test output evidence: %d items, want the command line and the last 100 KB", len(ts.Evidence))
	}
	if !strings.Contains(ts.Evidence[0].Name, "go test") {
		t.Errorf("the output is named %q, want after the command", ts.Evidence[0].Name)
	}
}

func TestRemoteACachedAnswerServesLaterTurns(t *testing.T) {
	f := &rcFake{reply: rcSupported}
	dir, tp, _ := rcStart(t, f, nil, "show")
	stopWith(t, dir, tp, block(rcRow1))
	cliHook(t, "UserPromptSubmit", map[string]any{"prompt": "next turn"})
	a := stopWith(t, dir, tp, block(rcRow1))
	if n := len(f.claimCalls()); n != 1 {
		t.Fatalf("the same claim and evidence went to the witness %d times, want 1", n)
	}
	if !strings.Contains(a["systemMessage"], "witness: SUPPORTED") || !strings.Contains(a["systemMessage"], "cached") {
		t.Errorf("the second turn: %v", a)
	}
	if strings.Contains(a["systemMessage"], "11 credits") {
		t.Errorf("a cached answer cost nothing this turn:\n%s", a["systemMessage"])
	}
	// a changed claim text is a new check
	row := strings.Replace(rcRow1, "Reverse is defined", "Reverse is defined here", 1)
	cliHook(t, "UserPromptSubmit", map[string]any{"prompt": "third"})
	stopWith(t, dir, tp, block(row))
	if n := len(f.claimCalls()); n != 2 {
		t.Errorf("a changed claim: %d calls, want 2", n)
	}
}

// ---------- failures of the service ----------

func TestRemote402StopsTheTurnsRemainingSends(t *testing.T) {
	// The refusals wait until all the parallel sends are in: a send that starts after the first refusal is rightly not
	// made, so without this a slow start gives fewer calls.
	f := &rcFake{}
	var in atomic.Int32
	all := make(chan struct{})
	f.reply = func(rcCall) rcReply {
		if in.Add(1) == remoteParallel {
			close(all)
		}
		select {
		case <-all:
		case <-time.After(5 * time.Second):
		}
		return rcRefusal(402, "insufficient_credits")
	}
	dir, tp, _ := rcStart(t, f, nil, "show")
	run([]string{"claims", "fix", "off"}, nil, io.Discard, io.Discard)
	var rows []string
	for i := 1; i <= 6; i++ {
		rows = append(rows, `{"id":"C-00`+itoa(i)+`","text":"claim number `+itoa(i)+`","kind":"rule","evidence":[{"file":"reverse.go","line":4}]}`)
	}
	a := stopWith(t, dir, tp, block(rows...))
	if n := len(f.claimCalls()); n != 4 {
		t.Errorf("after a 402 the rest of the turn is not sent: %d claim_check calls, want the 4 already running", n)
	}
	m := a["systemMessage"]
	if a["decision"] != "" || !strings.Contains(m, "insufficient_credits") || !strings.Contains(m, "witness: not sent: ") || !strings.Contains(m, "Claim witness: not checked") {
		t.Errorf("402: want one message with why, got %v", a)
	}
	if strings.Contains(m, rcKey) {
		t.Errorf("the key is in the message")
	}
}

func TestRemoteAnServiceProblemNeverBlocksTheHook(t *testing.T) {
	f := &rcFake{reply: func(rcCall) rcReply {
		return rcReply{Status: 500, Body: `{"error":"upstream failed for key ` + rcKey + `"}`}
	}}
	dir, tp, _ := rcStart(t, f, nil, "fix")
	a := stopWith(t, dir, tp, block(rcRow1))
	if a["decision"] == "block" {
		t.Fatalf("a service problem sent the agent back: %v", a)
	}
	if !strings.Contains(a["systemMessage"], "Claim witness: not checked: ") || !strings.Contains(a["systemMessage"], "🟢 C-001") {
		t.Errorf("want one line about the service and Indie's own audit, got %v", a)
	}
	if strings.Contains(a["systemMessage"], rcKey) {
		t.Errorf("the key was printed: %v", a)
	}
	filepath.WalkDir(os.Getenv("VALOR_HOME"), func(p string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() && !strings.HasSuffix(p, filepath.Join("claims-remote", "key")) {
			if b, _ := os.ReadFile(p); strings.Contains(string(b), rcKey) {
				t.Errorf("the key is in %s", p)
			}
		}
		return nil
	})
}

func TestRemoteUpToFourAtATime(t *testing.T) {
	f := &rcFake{reply: rcSupported, delay: 80 * time.Millisecond}
	dir, tp, _ := rcStart(t, f, nil, "show")
	var rows []string
	for i := 1; i <= 8; i++ {
		rows = append(rows, `{"id":"C-00`+itoa(i)+`","text":"claim number `+itoa(i)+`","kind":"rule","evidence":[{"file":"reverse.go","line":4}]}`)
	}
	stopWith(t, dir, tp, block(rows...))
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.calls) != 8 || f.maxIn > 4 || f.maxIn < 2 {
		t.Errorf("calls %d, at most %d at a time: want 8 claims, between 2 and 4 at a time", len(f.calls), f.maxIn)
	}
}

func TestRemoteHungWitnessEndsWithinTheBudget(t *testing.T) {
	old := remoteBudget
	remoteBudget = 400 * time.Millisecond
	defer func() { remoteBudget = old }()
	f := &rcFake{reply: rcSupported, hang: true}
	dir, tp, _ := rcStart(t, f, nil, "fix")
	start := time.Now()
	a := stopWith(t, dir, tp, block(rcRow1, rcRow3))
	if d := time.Since(start); d > 5*time.Second {
		t.Fatalf("the hook took %v with a hung witness", d)
	}
	m := a["systemMessage"]
	if a["decision"] == "block" || !strings.Contains(m, "not checked in time") || !strings.Contains(m, "Claim witness: not checked") {
		t.Errorf("hung witness: want a message saying not checked in time, got %v", a)
	}
}

// ---------- the record, the egress log, the key ----------

func TestRemoteKeepsRecordsLogsEgressAndNeverStoresTheKey(t *testing.T) {
	f := &rcFake{reply: rcSupported}
	dir, tp, srv := rcStart(t, f, nil, "show")
	a := stopWith(t, dir, tp, block(rcRow1, rcRow3))
	out, _ := json.Marshal(a)
	if strings.Contains(string(out), rcKey) {
		t.Fatalf("the hook's output holds the key: %s", out)
	}
	home := os.Getenv("VALOR_HOME")
	id := rcRecord(t, "Reverse is defined")
	rec := filepath.Join(home, "claims-remote", "records", id+".json")
	b, err := os.ReadFile(rec)
	if err != nil {
		t.Fatalf("the signed record was not kept: %v", err)
	}
	var kept struct {
		RecordID   string          `json:"record_id"`
		Envelope   json.RawMessage `json:"envelope"`
		Disclosure json.RawMessage `json:"disclosure"`
	}
	if json.Unmarshal(b, &kept) != nil || kept.RecordID != id || !strings.Contains(string(kept.Envelope), "payload") || !strings.Contains(string(kept.Disclosure), "salt") {
		t.Errorf("record file: %s", b)
	}
	if runtime.GOOS != "windows" {
		if fi, _ := os.Stat(rec); fi.Mode().Perm() != 0o600 {
			t.Errorf("record mode %v", fi.Mode().Perm())
		}
	}
	// every request is one egress line: host, path, no key
	eg, _ := os.ReadFile(filepath.Join(home, "egress.jsonl"))
	if n := strings.Count(string(eg), "\n"); n != 6 { // two claims x (initialize, initialized, call)
		t.Errorf("egress lines: %d, want 6:\n%s", n, eg)
	}
	host := strings.TrimPrefix(srv.URL, "http://")
	if !strings.Contains(string(eg), `"dest":"`+host+`"`) || !strings.Contains(string(eg), `"path":"/mcp"`) {
		t.Errorf("egress lines do not name the witness:\n%s", eg)
	}
	// the key is in no file under the home but its own
	filepath.WalkDir(home, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		if body, _ := os.ReadFile(p); strings.Contains(string(body), rcKey) && !strings.HasSuffix(p, filepath.Join("claims-remote", "key")) {
			t.Errorf("the key is in %s", p)
		}
		return nil
	})
	f.mu.Lock()
	bad := f.badAuth
	f.mu.Unlock()
	if bad {
		t.Error("a request went without the key")
	}
}

func TestRemoteEgressNamesTheWitnessOnlyWhenOn(t *testing.T) {
	f := &rcFake{reply: rcSupported}
	_, _, srv := rcStart(t, f, nil, "")
	var o, e bytes.Buffer
	if run([]string{"egress"}, nil, &o, &e) != 0 || strings.Contains(o.String(), "claim witness") {
		t.Fatalf("off: egress names the witness:\n%s%s", o.String(), e.String())
	}
	if code, _, errs := rcRun(t, "", "show", "--yes", "--url", srv.URL+"/mcp"); code != 0 {
		t.Fatal(errs)
	}
	o.Reset()
	if run([]string{"egress"}, nil, &o, &e) != 0 || !strings.Contains(o.String(), "claim witness") || !strings.Contains(o.String(), srv.URL+"/mcp") {
		t.Errorf("on: egress does not name the witness:\n%s%s", o.String(), e.String())
	}
}

func TestPurgeRemovesTheRemoteCheckFolderWithTheKey(t *testing.T) {
	vhome, _ := uninstallEnv(t)
	if code, _, errs := initRun(t, "init", "--claude"); code != 0 {
		t.Fatalf("init: %d %s", code, errs)
	}
	os.MkdirAll(filepath.Join(vhome, "claims-remote"), 0o700)
	os.WriteFile(filepath.Join(vhome, "claims-remote", "key"), []byte(rcKey+"\n"), 0o600)
	if code, out, errs := initRun(t, "uninstall", "--purge", "--yes"); code != 0 {
		t.Fatalf("purge: %d %s %s", code, out, errs)
	}
	if _, err := os.Stat(filepath.Join(vhome, "claims-remote")); err == nil {
		t.Error("claims-remote survived --purge")
	}
}
