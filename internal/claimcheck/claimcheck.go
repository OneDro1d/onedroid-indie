// SPDX-License-Identifier: Apache-2.0

// Package claimcheck is the client of the OneDroid claim witness, a remote service that checks one claim against the
// bytes it is sent and answers a signed SUPPORTED, NOT_SUPPORTED or CANNOT_WITNESS. It is not Indie's own `witness`
// (internal/witness), which records a person's sign-off on the machine.
//
// It speaks MCP over HTTP (JSON-RPC: initialize, notifications/initialized, tools/call claim_check) to the address the
// user turned on, with the user's own key as a Bearer header. It is used only after the user turned the claims check
// on: nothing is sent otherwise. Every request goes through the egress log (internal/egress) with its host and path,
// never the key, a header or a body. A redirect is never followed.
//
// The outcome is read from the signed record itself (the DSSE envelope's payload, an in-toto Statement whose
// predicate holds outcome, finding and reason), never from text beside it, and only after its signature was checked with
// the witness's own key and the record was found to be about the claim that was sent (verify.go).
package claimcheck

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/OneDro1d/onedroid-indie/internal/egress"
)

// The three outcomes of a signed record.
const (
	Supported     = "SUPPORTED"
	NotSupported  = "NOT_SUPPORTED"
	CannotWitness = "CANNOT_WITNESS"
)

// DefaultURL is the claim witness's address: OneDroid's production witness (since 28 Nov 2026). Dev keys do not work
// there; the dev witness is https://evidence-dev.onedroid.ai/mcp (`onedroid claims remote ... --url`).
const DefaultURL = "https://evidence.onedroid.ai/mcp"

const (
	maxAnswer       = 8 << 20 // an answer carries the signed record and its disclosure, never the evidence bytes
	protocol        = "2025-06-18"
	defaultWait     = 30 // seconds the witness may take before it answers with a job instead
	perCallLimit    = 90 * time.Second
	maxStatement    = 4000
	maxEvidenceGo   = 20
	maxEvidenceURL  = 2048
	maxObservations = 100
)

// Options configure a client.
type Options struct {
	URL     string // https://..., or http:// to this machine only
	Key     string // the user's odk_ key with the claim scope
	Home    string // the record store, for the egress log
	Cmd     string // the onedroid command, for the egress log
	Version string // the kit's version, for the User-Agent
	HTTP    *http.Client
	Now     func() time.Time
	Keys    *KeyList         // the witness's keys; nil: the kit's own for the address (BuiltinKeys)
	NewKeys func(raw []byte) // called with a newer key list a trusted key signed, to be kept
	Agent   *Agent           // when set, each claim_check is signed with the agent's own key (agent.go); nil: unsigned, as before
}

// Client talks to one claim witness.
type Client struct {
	o    Options
	base *url.URL
	poll time.Duration                              // how long to wait between claim_job calls for a pending check
	wait func(context.Context, time.Duration) error // the wait after a rate limit (ratelimit.go); nil = a real wait

	keysMu sync.Mutex // guards o.Keys (verify.go)
}

// The kinds of an Evidence item. The zero Kind is an object.
const (
	KindObject      = "object"      // bytes the client sends (the default)
	KindURL         = "url"         // a page the witness fetches itself
	KindObservation = "observation" // a page observation the witness already holds, by id
)

// Evidence is one item sent with a claim. Kind "" or "object": Bytes travel as base64 (Name, MediaType optional). Kind
// "url": the witness fetches URL itself (Capture "page", the default, or "post"); MaxAge is how many seconds old an
// observation of that URL it may reuse (0: a fresh one). Kind "observation": ObservationID names one the witness holds.
type Evidence struct {
	Slot          string
	Kind          string
	Name          string
	MediaType     string
	Bytes         []byte
	URL           string
	Capture       string
	MaxAge        int
	ObservationID string
}

// Claim is one claim_check call: the claim's five fields, its evidence, and a label for the record.
type Claim struct {
	Method      string
	MethodMajor int
	Params      map[string]any
	Assertion   bool
	Statement   string // judge.supports only; empty means null
	Evidence    []Evidence
	Label       string
	Attempt     int // part of the idempotency key: a retry of the same attempt resends the same bytes

	// Public asks for a public record: options.visibility "public" and the top-level consent true the witness requires for
	// it. False (the default) is a private record, sent exactly as before.
	Public bool
}

// Result is what the witness signed.
type Result struct {
	RecordID   string
	Outcome    string // SUPPORTED | NOT_SUPPORTED | CANNOT_WITNESS
	Finding    string // the method's finding, e.g. tests-passed, judged-contradicted
	Reason     string // why there is no finding, e.g. possible-injection, unreadable
	Statement  string // the rendered statement, from the disclosure body when sent
	Credits    int
	Envelope   json.RawMessage // the signed record, kept as sent
	Disclosure json.RawMessage // the private record's {salt, body}, kept as sent
	Judgment   json.RawMessage // judge.supports: the models' verified quotes, from the disclosure body

	// Observations are the ids of the page observations the record relied on, read from the signed record: the
	// observations of its url items, the ids of its observation items and its relied_on list, in the record's order, each
	// once. A public record carries them in the signed payload; a private record only in its disclosure body.
	Observations []string

	// RelianceRequests is the signed detail's count of evidence passages that ask to be believed (judge.supports, from
	// method 1.1.0): with a decision model it is the only sign that a judged-silent answer rested on self-vouching text.
	RelianceRequests int

	// FailingTests are the names of the failing tests of a tests.pass answer that found tests-failed. The witness sends
	// them beside the signed record, never inside it (claim_witness/service.py: answer["failing_tests"]), so they are
	// not signed: shown to the person, never a ground for a decision.
	FailingTests []string

	// MethodVersion is the version of the method that answered, from the signed payload (predicate.method.version); "" when
	// the record names none.
	MethodVersion string
}

// maxFailingTests bounds how many failing test names of an answer are kept.
const maxFailingTests = 200

// ServiceError is a refusal by the witness or its gateway: no record was signed.
type ServiceError struct {
	Status  int
	Code    string
	Message string
}

func (e *ServiceError) Error() string {
	switch {
	case e.Code != "" && e.Message != "":
		return fmt.Sprintf("claim witness refused (HTTP %d, %s): %s", e.Status, e.Code, cut(e.Message, 300))
	case e.Code != "":
		return fmt.Sprintf("claim witness refused (HTTP %d, %s)", e.Status, e.Code)
	default:
		return fmt.Sprintf("claim witness refused (HTTP %d)", e.Status)
	}
}

// ErrPending: the witness took the claim but answered with a job, not a record, inside the time allowed.
var ErrPending = errors.New("the claim witness did not answer in time (the check is still running there)")

// ErrBadURL: the address is not https://, or http:// to this machine.
var ErrBadURL = errors.New("the claim witness address must be https://host/path, or http:// to this machine only")

// New checks the options and returns a client. It opens no connection.
func New(o Options) (*Client, error) {
	u, err := checkURL(o.URL)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(o.Key) == "" || strings.ContainsAny(o.Key, " \t\r\n") {
		return nil, errors.New("no claim witness key (or a key with spaces in it)")
	}
	if o.Keys == nil {
		o.Keys = BuiltinKeys(o.URL)
	}
	return &Client{o: o, base: u, poll: 2 * time.Second}, nil
}

func checkURL(raw string) (*url.URL, error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Host == "" || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || u.Opaque != "" {
		return nil, ErrBadURL
	}
	switch u.Scheme {
	case "https":
	case "http":
		h := u.Hostname()
		if ip := net.ParseIP(h); h != "localhost" && (ip == nil || !ip.IsLoopback()) {
			return nil, ErrBadURL
		}
	default:
		return nil, ErrBadURL
	}
	return u, nil
}

func (c *Client) now() time.Time {
	if c.o.Now != nil {
		return c.o.Now()
	}
	return time.Now()
}

// Check sends one claim and returns the signed record's outcome. ctx bounds the whole exchange.
func (c *Client) Check(ctx context.Context, cl Claim) (Result, error) {
	if c.o.Keys == nil {
		return Result{}, ErrNoKeys // before anything is sent
	}
	args, err := c.arguments(cl)
	if err != nil {
		return Result{}, err
	}
	if c.o.Agent != nil {
		// after the Idempotency-Key: the witness leaves `agent` out of the request hash (SPEC A6), so a resend with a
		// fresh block answers the first record
		if args["agent"], err = c.agentBlock(cl); err != nil {
			return Result{}, err
		}
	}
	var sid string
	var payload json.RawMessage
	err = c.withRateRetry(ctx, func() error {
		var err error
		if sid, err = c.open(ctx); err != nil {
			return err
		}
		raw, err := c.rpc(ctx, sid, 3, "tools/call", map[string]any{"name": "claim_check", "arguments": args})
		if err != nil {
			return err
		}
		payload, err = toolPayload(raw)
		return err
	})
	if err != nil {
		return Result{}, err
	}
	job := pendingJob(payload)
	for id := 4; job != ""; id++ {
		// the witness took the claim but answered with a job (options.wait ran out): collect it with claim_job until it
		// is done, it failed, or ctx ends (then ErrPending: the check goes on there and is charged, but no record came back)
		select {
		case <-ctx.Done():
			return Result{}, ErrPending
		case <-time.After(c.poll):
		}
		raw, err := c.rpc(ctx, sid, id, "tools/call", map[string]any{"name": "claim_job", "arguments": map[string]any{"job_id": job}})
		if err != nil {
			if ctx.Err() != nil {
				return Result{}, ErrPending
			}
			return Result{}, err
		}
		jp, err := toolPayload(raw)
		if err != nil {
			return Result{}, err
		}
		var j struct {
			State  string          `json:"state"`
			Answer json.RawMessage `json:"answer"`
			Error  any             `json:"error"`
		}
		if err := json.Unmarshal(jp, &j); err != nil {
			return Result{}, fmt.Errorf("the claim witness's job answer is not readable: %v", err)
		}
		switch j.State {
		case "done":
			return c.verified(ctx, j.Answer, cl)
		case "failed":
			return Result{}, &ServiceError{Status: http.StatusBadGateway, Code: "job-failed", Message: str(j.Error)}
		}
	}
	return c.verified(ctx, payload, cl)
}

// pendingJob is the job id of a "still running" answer ({job_id, pending: true, state}), else "".
func pendingJob(payload json.RawMessage) string {
	var p struct {
		JobID    string          `json:"job_id"`
		Pending  bool            `json:"pending"`
		State    string          `json:"state"`
		Envelope json.RawMessage `json:"envelope"`
	}
	if json.Unmarshal(payload, &p) != nil || p.JobID == "" || len(p.Envelope) > 0 {
		return ""
	}
	if p.Pending || p.State == "running" || p.State == "queued" {
		return p.JobID
	}
	return ""
}

// arguments builds claim_check's arguments: the claim's exactly five fields (the REST door refuses any other set, and
// the MCP door passes them on), the evidence as inline objects, private visibility, and an idempotency key derived from
// the request itself so a retry of the same attempt is the same request.
func (c *Client) arguments(cl Claim) (map[string]any, error) {
	if cl.Method == "" || cl.MethodMajor < 1 {
		return nil, errors.New("claim: no method")
	}
	if len(cl.Evidence) == 0 || len(cl.Evidence) > maxEvidenceGo {
		return nil, fmt.Errorf("claim: %d evidence items (1 to %d)", len(cl.Evidence), maxEvidenceGo)
	}
	if len([]rune(cl.Statement)) > maxStatement {
		return nil, fmt.Errorf("claim: the statement is over %d characters", maxStatement)
	}
	ev := make([]map[string]any, 0, len(cl.Evidence))
	for _, e := range cl.Evidence {
		item, err := evidenceItem(e)
		if err != nil {
			return nil, err
		}
		ev = append(ev, item)
	}
	opts := map[string]any{"visibility": "private", "wait": defaultWait}
	if cl.Public {
		opts["visibility"] = "public"
	}
	if cl.Method == "judge.supports" {
		// a private judge claim is refused unless the user allowed the evidence to go to the model vendors: turning the
		// check on asks for exactly that consent, so it is always true here
		opts["allow_provider"] = true
		opts["models"] = map[string]any{"count": 1}
	}
	args := claimFields(cl) // the same five fields an agent signature covers (agent.go)
	args["evidence"], args["options"] = ev, opts
	if cl.Label != "" {
		args["label"] = cut(cl.Label, 200)
	}
	if cl.Public {
		args["consent"] = true // the witness refuses a public check without it
	}
	body, err := json.Marshal(args)
	if err != nil {
		return nil, err
	}
	sum := sha256.Sum256(append(body, []byte(fmt.Sprintf("\x00attempt=%d", cl.Attempt))...))
	args["idempotency_key"] = hex.EncodeToString(sum[:])
	return args, nil
}

// evidenceItem is one evidence item as claim_check takes it.
func evidenceItem(e Evidence) (map[string]any, error) {
	switch e.Kind {
	case "", KindObject:
		item := map[string]any{"slot": e.Slot, "kind": KindObject, "content_b64": base64.StdEncoding.EncodeToString(e.Bytes)}
		if e.Name != "" {
			item["name"] = cut(e.Name, 255)
		}
		if e.MediaType != "" {
			item["media_type"] = e.MediaType
		}
		return item, nil
	case KindURL:
		if strings.TrimSpace(e.URL) == "" || len(e.URL) > maxEvidenceURL {
			return nil, fmt.Errorf("claim: the url evidence %q has no address (or one over %d bytes)", e.Slot, maxEvidenceURL)
		}
		capture := e.Capture
		if capture == "" {
			capture = "page"
		}
		if capture != "page" && capture != "post" {
			return nil, fmt.Errorf("claim: the url evidence %q has capture %q (page or post)", e.Slot, cut(capture, 20))
		}
		if e.MaxAge < 0 {
			return nil, fmt.Errorf("claim: the url evidence %q has a negative max_age", e.Slot)
		}
		item := map[string]any{"slot": e.Slot, "kind": KindURL, "url": e.URL, "capture": capture}
		if e.MaxAge > 0 {
			item["max_age"] = e.MaxAge
		}
		return item, nil
	case KindObservation:
		if strings.TrimSpace(e.ObservationID) == "" {
			return nil, fmt.Errorf("claim: the observation evidence %q has no id", e.Slot)
		}
		return map[string]any{"slot": e.Slot, "kind": KindObservation, "id": e.ObservationID}, nil
	}
	return nil, fmt.Errorf("claim: evidence %q has kind %q (object, url or observation)", e.Slot, cut(e.Kind, 20))
}

// open starts an MCP session: initialize, then notifications/initialized. It returns the session id.
func (c *Client) open(ctx context.Context) (string, error) {
	init := map[string]any{"jsonrpc": "2.0", "id": 1, "method": "initialize", "params": map[string]any{
		"protocolVersion": protocol, "capabilities": map[string]any{},
		"clientInfo": map[string]any{"name": "onedroid-indie", "version": c.o.Version}}}
	status, hdr, body, err := c.post(ctx, "", init)
	if err != nil {
		return "", err
	}
	if status != http.StatusOK {
		return "", refusal(status, body)
	}
	if _, err := rpcResult(body); err != nil {
		return "", err
	}
	sid := hdr.Get("Mcp-Session-Id")
	status, _, body, err = c.post(ctx, sid, map[string]any{"jsonrpc": "2.0", "method": "notifications/initialized"})
	if err != nil {
		return "", err
	}
	if status >= 300 {
		return "", refusal(status, body)
	}
	return sid, nil
}

func (c *Client) rpc(ctx context.Context, sid string, id int, method string, params any) (json.RawMessage, error) {
	status, _, body, err := c.post(ctx, sid, map[string]any{"jsonrpc": "2.0", "id": id, "method": method, "params": params})
	if err != nil {
		return nil, err
	}
	if status != http.StatusOK {
		return nil, refusal(status, body)
	}
	return rpcResult(body)
}

// post sends one JSON-RPC message and records it in the egress log. A redirect is the answer, never followed.
// Every request that carries the user's key goes through here, and none goes to a witness whose signing key is not known.
func (c *Client) post(ctx context.Context, sid string, msg any) (int, http.Header, []byte, error) {
	c.keysMu.Lock()
	known := c.o.Keys != nil
	c.keysMu.Unlock()
	if !known {
		return 0, nil, nil, ErrNoKeys
	}
	reqBody, err := json.Marshal(msg)
	if err != nil {
		return 0, nil, nil, err
	}
	client := &http.Client{Timeout: perCallLimit}
	if c.o.HTTP != nil {
		cp := *c.o.HTTP
		client = &cp
	}
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.base.String(), bytes.NewReader(reqBody))
	if err != nil {
		return 0, nil, nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	req.Header.Set("User-Agent", "onedroid-indie/"+c.o.Version)
	req.Header.Set("Authorization", "Bearer "+c.o.Key)
	if sid != "" {
		req.Header.Set("Mcp-Session-Id", sid)
	}
	start := c.now()
	res, err := client.Do(req)
	var out []byte
	var hdr http.Header
	status := 0
	if err == nil {
		status, hdr = res.StatusCode, res.Header
		out, err = io.ReadAll(io.LimitReader(res.Body, maxAnswer+1))
		res.Body.Close()
		if err == nil && len(out) > maxAnswer {
			err = fmt.Errorf("the claim witness's answer is over %d bytes", maxAnswer)
		}
	}
	conn := egress.Conn{TS: start.UTC(), Cmd: c.o.Cmd, Via: "https", Dest: c.base.Host, Method: http.MethodPost, Path: c.base.Path,
		BytesOut: len(reqBody), BytesIn: len(out), Millis: c.now().Sub(start).Milliseconds()}
	if err != nil {
		conn.Err = scrub(err.Error(), c.o.Key)
	} else if status >= 300 {
		conn.Err = fmt.Sprintf("HTTP %d", status)
	}
	egress.Append(c.o.Home, conn) // a log that cannot be written never stops the check
	if err != nil {
		return 0, nil, nil, errors.New(scrub(err.Error(), c.o.Key))
	}
	return status, hdr, out, nil
}

// rpcResult takes the JSON-RPC result out of a plain JSON answer or an SSE stream (the last data: line that parses).
func rpcResult(body []byte) (json.RawMessage, error) {
	var msgs [][]byte
	trimmed := bytes.TrimSpace(body)
	if len(trimmed) > 0 && trimmed[0] == '{' {
		msgs = append(msgs, trimmed)
	} else {
		for _, line := range strings.Split(string(body), "\n") {
			line = strings.TrimRight(line, "\r")
			if strings.HasPrefix(line, "data:") {
				msgs = append(msgs, []byte(strings.TrimSpace(strings.TrimPrefix(line, "data:"))))
			}
		}
	}
	for i := len(msgs) - 1; i >= 0; i-- {
		var m struct {
			Result json.RawMessage `json:"result"`
			Error  *struct {
				Code    int    `json:"code"`
				Message string `json:"message"`
			} `json:"error"`
		}
		if json.Unmarshal(msgs[i], &m) != nil {
			continue
		}
		if m.Error != nil {
			return nil, &ServiceError{Status: http.StatusOK, Code: fmt.Sprintf("jsonrpc-%d", m.Error.Code), Message: m.Error.Message}
		}
		if len(m.Result) > 0 {
			return m.Result, nil
		}
	}
	return nil, errors.New("the claim witness's answer holds no JSON-RPC result")
}

// readResult reads a claim_check tool result: a refusal (isError), a pending job (ErrPending) or the witness's answer.
func readResult(raw json.RawMessage) (Result, error) {
	payload, err := toolPayload(raw)
	if err != nil {
		return Result{}, err
	}
	return decodeAnswer(payload)
}

// toolPayload takes a tool result's JSON (structuredContent, else the first JSON text item). A refusal (isError) is a
// ServiceError.
func toolPayload(raw json.RawMessage) (json.RawMessage, error) {
	var tr struct {
		Content []struct {
			Type string `json:"type"`
			Text string `json:"text"`
		} `json:"content"`
		Structured json.RawMessage `json:"structuredContent"`
		IsError    bool            `json:"isError"`
	}
	if err := json.Unmarshal(raw, &tr); err != nil {
		return nil, fmt.Errorf("the claim witness's answer is not a tool result: %v", err)
	}
	payload := tr.Structured
	if len(payload) == 0 || string(payload) == "null" {
		for _, c := range tr.Content {
			if c.Type == "text" && strings.HasPrefix(strings.TrimSpace(c.Text), "{") {
				payload = json.RawMessage(c.Text)
				break
			}
		}
	}
	if tr.IsError {
		var e struct {
			Status int    `json:"status"`
			Code   string `json:"code"`
			Error  string `json:"error"`
		}
		_ = json.Unmarshal(payload, &e)
		if e.Status == 0 {
			e.Status = http.StatusBadGateway
		}
		if e.Error == "" && len(tr.Content) > 0 {
			e.Error = tr.Content[0].Text
		}
		return nil, &ServiceError{Status: e.Status, Code: e.Code, Message: e.Error}
	}
	if len(payload) == 0 {
		return nil, errors.New("the claim witness's answer is empty")
	}
	return payload, nil
}

// decodeAnswer reads the witness's answer (record_id, envelope, seal, price, disclosure): the outcome from the signed
// payload, the statement and the models' quotes from the disclosure body.
// RecordMethodVersion is the method version a kept record copy ({record_id, envelope, disclosure}, the shape of an answer)
// names in its signed payload (predicate.method.version); "" when the copy is not readable or names none.
func RecordMethodVersion(kept []byte) string {
	r, err := decodeAnswer(kept)
	if err != nil {
		return ""
	}
	return r.MethodVersion
}

func decodeAnswer(payload json.RawMessage) (Result, error) {
	var a struct {
		RecordID   string          `json:"record_id"`
		Envelope   json.RawMessage `json:"envelope"`
		Disclosure json.RawMessage `json:"disclosure"`
		JobID      string          `json:"job_id"`
		Price      struct {
			Credits int `json:"credits"`
		} `json:"price"`
		FailingTests []any `json:"failing_tests"`
	}
	if err := json.Unmarshal(payload, &a); err != nil {
		return Result{}, fmt.Errorf("the claim witness's answer is not readable: %v", err)
	}
	if len(a.Envelope) == 0 {
		if a.JobID != "" {
			return Result{}, ErrPending
		}
		return Result{}, errors.New("the claim witness's answer holds no signed record")
	}
	var env struct {
		Payload string `json:"payload"`
	}
	if err := json.Unmarshal(a.Envelope, &env); err != nil {
		return Result{}, fmt.Errorf("the signed record is not readable: %v", err)
	}
	pb, err := base64.StdEncoding.DecodeString(env.Payload)
	if err != nil {
		return Result{}, fmt.Errorf("the signed record's payload is not base64: %v", err)
	}
	var stmt struct {
		Predicate struct {
			Evidence []recordEvidence `json:"evidence"`
			ReliedOn []recordEvidence `json:"relied_on"`
			// a public record says these itself, a private one in its disclosure
			Visibility string          `json:"visibility"`
			Statement  string          `json:"statement"`
			Judgment   json.RawMessage `json:"judgment"`

			Outcome string `json:"outcome"`
			Finding any    `json:"finding"`
			Reason  any    `json:"reason"`
			Method  any    `json:"method"` // {id, version}
			Detail  struct {
				RelianceRequests any `json:"reliance_requests"`
			} `json:"detail"`
		} `json:"predicate"`
	}
	if err := json.Unmarshal(pb, &stmt); err != nil {
		return Result{}, fmt.Errorf("the signed record's payload is not JSON: %v", err)
	}
	switch stmt.Predicate.Outcome {
	case Supported, NotSupported, CannotWitness:
	default:
		return Result{}, fmt.Errorf("the signed record has no known outcome (%q)", cut(stmt.Predicate.Outcome, 40))
	}
	r := Result{RecordID: a.RecordID, Outcome: stmt.Predicate.Outcome, Finding: str(stmt.Predicate.Finding),
		Reason: str(stmt.Predicate.Reason), Credits: a.Price.Credits, Envelope: a.Envelope, Disclosure: a.Disclosure}
	// a count the kit cannot read (not a whole number from 0 up) is taken as none
	if n, ok := stmt.Predicate.Detail.RelianceRequests.(float64); ok && n >= 1 && n <= 1e9 && n == float64(int(n)) {
		r.RelianceRequests = int(n)
	}
	r.Observations = observationIDs(nil, stmt.Predicate.Evidence, stmt.Predicate.ReliedOn)
	if m, ok := stmt.Predicate.Method.(map[string]any); ok {
		r.MethodVersion = cut(str(m["version"]), 40)
	}
	for _, n := range a.FailingTests {
		if s, ok := n.(string); ok && strings.TrimSpace(s) != "" && len(r.FailingTests) < maxFailingTests {
			r.FailingTests = append(r.FailingTests, s)
		}
	}
	if stmt.Predicate.Visibility == "public" {
		// whatever stands beside it as a disclosure is not signed: nothing is taken from it, and it is not kept
		r.Statement, r.Disclosure = stmt.Predicate.Statement, nil
		if j := stmt.Predicate.Judgment; len(j) > 0 && string(j) != "null" {
			r.Judgment = j
		}
	} else if len(a.Disclosure) > 0 {
		var d struct {
			Body struct {
				Statement string           `json:"statement"`
				Judgment  json.RawMessage  `json:"judgment"`
				Evidence  []recordEvidence `json:"evidence"`
				ReliedOn  []recordEvidence `json:"relied_on"`
			} `json:"body"`
		}
		if json.Unmarshal(a.Disclosure, &d) == nil {
			r.Observations = observationIDs(r.Observations, d.Body.Evidence, d.Body.ReliedOn)
			r.Statement = d.Body.Statement
			if len(d.Body.Judgment) > 0 && string(d.Body.Judgment) != "null" {
				r.Judgment = d.Body.Judgment
			}
		}
	}
	return r, nil
}

// recordEvidence is one entry of a record's evidence list or relied_on list: {slot, kind: url, url, capture,
// observations: [ids]}, {slot, kind: observation, id} or {id, kind: observation, signer, trusted} (README_CLAIM
// "Observations", decision 42).
type recordEvidence struct {
	Kind         string   `json:"kind"`
	ID           string   `json:"id"`
	Observations []string `json:"observations"`
}

// observationIDs adds to ids the observation ids of the evidence entries and then of the relied_on entries, each once.
func observationIDs(ids []string, lists ...[]recordEvidence) []string {
	seen := map[string]bool{}
	for _, id := range ids {
		seen[id] = true
	}
	add := func(id string) {
		if id = strings.TrimSpace(id); id != "" && !seen[id] && len(ids) < maxObservations {
			seen[id] = true
			ids = append(ids, id)
		}
	}
	for _, l := range lists {
		for _, e := range l {
			for _, id := range e.Observations {
				add(id)
			}
			if e.Kind == KindObservation {
				add(e.ID)
			}
		}
	}
	return ids
}

// refusal reads a non-200 HTTP answer: {"error": ..., "code": ...} when the gateway sends one.
func refusal(status int, body []byte) error {
	var e struct {
		Error any    `json:"error"`
		Code  string `json:"code"`
	}
	_ = json.Unmarshal(body, &e)
	msg := str(e.Error)
	if msg == "" {
		msg = strings.TrimSpace(string(body))
	}
	return &ServiceError{Status: status, Code: e.Code, Message: cut(msg, 300)}
}

func str(v any) string {
	switch x := v.(type) {
	case nil:
		return ""
	case string:
		return x
	default:
		b, _ := json.Marshal(x)
		return string(b)
	}
}

func cut(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n]) + "…"
	}
	return s
}

func scrub(s, key string) string {
	if key == "" {
		return s
	}
	return strings.ReplaceAll(s, key, "[key]")
}
