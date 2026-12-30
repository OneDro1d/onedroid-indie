// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/OneDro1d/onedroid-indie/internal/claimcheck/claimtest"
	"github.com/OneDro1d/onedroid-indie/internal/claims"
	"github.com/OneDro1d/onedroid-indie/internal/recorder"
)

// `onedroid audit witness` against a fake claim witness on 127.0.0.1. No test reaches a real network, and none reads a key
// file: the key is a made-up string.

const (
	awKey   = "od" + "k_audit_test_00000000000000000000000000" // written in two parts: not a key-shaped literal
	awToken = "SHARETOKEN0123456789"
)

type awEv struct {
	Slot, Kind, Name, URL, ID string
	MediaType                 string
	Bytes                     []byte
}

type awCall struct {
	Tool       string
	Args       map[string]any
	Method     string
	Visibility string
	Consent    any
	Assertion  any
	Statement  string
	Quote      string
	Evidence   []awEv
}

// awFake answers initialize, claim_check, claim_keep, claim_share_create and the price list.
type awFake struct {
	t           *testing.T
	mu          sync.Mutex
	calls       []awCall
	prices      int // GETs of the price list
	priceBody   string
	priceStatus int
	keepCredits int
	shareCred   int
	refuse      func(n int, c awCall) (int, string) // n-th claim_check (1-based): an HTTP status to refuse with, 0 to answer
	checks      int
	refuseShare func(n int) bool // n-th claim_share_create (1-based): true refuses it
	shares      int
	refuseKeep  func(n int) bool // n-th claim_keep (1-based): true refuses it
	keeps       int
	salt        string            // makes the witness's records other ones from here on
	newObs      string            // makes the observations of the pages it fetches other ones from here on
	replayFree  map[string]bool   // not nil: an answer made before costs 0 credits, as the witness's replay does
	byEvidence  bool              // the record id of a judgement depends on its evidence bytes, as the witness's does
	silent      map[string]bool   // statements its judge can't tell (CANNOT_WITNESS, judged-silent)
	notLoaded   map[string]bool   // statements whose cited page its judge says is not loaded (CANNOT_WITNESS, page-not-loaded)
	pageFinding string            // what it finds of an unreachable page, "unreachable" when ""
	unreachable map[string]bool   // page addresses its fetcher cannot fetch: match.text and page.live answer CANNOT_WITNESS unreachable, no observation
	version     string            // not "": the judge.supports version its records name (predicate.method), and its method list says
	methodsBody string            // not "": the method list it serves; else one built from version
	methodGets  int               // GETs of the method list
	pageCredits int               // what a page check costs
	signs       int               // the key it signs with, 1 when 0
	list        []byte            // not nil: the key list it publishes
	firstKey    map[string]string // a record id -> the idempotency key that made it: another key for the same answer is a new record
}

func awID(parts ...string) string {
	h := sha256.Sum256([]byte(strings.Join(parts, "|")))
	return hex.EncodeToString(h[:])
}

func (f *awFake) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodGet && r.URL.Path == "/api/witness/price" {
		f.mu.Lock()
		f.prices++
		f.mu.Unlock()
		if f.priceStatus != 0 {
			http.Error(w, "no", f.priceStatus)
			return
		}
		io.WriteString(w, f.priceBody)
		return
	}
	if r.Method == http.MethodGet && r.URL.Path == "/api/witness/methods" {
		f.mu.Lock()
		f.methodGets++
		body := f.methodsBody
		f.mu.Unlock()
		if body == "" {
			body = `{"methods":[{"id":"quote.in-source","major":1,"version":"1.0.0"},{"id":"judge.supports","major":1,"version":"` + f.version + `"}]}`
		}
		io.WriteString(w, body)
		return
	}
	if r.Method == http.MethodGet && r.URL.Path == "/api/witness/keys" && f.list != nil {
		w.Write(f.list)
		return
	}
	if r.Header.Get("Authorization") != "Bearer "+awKey {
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
	var result any
	switch req.Method {
	case "initialize":
		w.Header().Set("Mcp-Session-Id", "sess-1")
		result = map[string]any{"protocolVersion": "2025-06-18", "capabilities": map[string]any{}, "serverInfo": map[string]any{"name": "fake"}}
	case "notifications/initialized":
		w.WriteHeader(http.StatusAccepted)
		return
	case "tools/call":
		c := f.record(req.Params.Name, req.Params.Arguments)
		switch req.Params.Name {
		case "claim_check":
			f.mu.Lock()
			f.checks++
			n := f.checks
			f.mu.Unlock()
			refuse := f.refuse
			if c.Method == "judge.supports" {
				// the real witness: judge.supports takes object and observation items only (README_CLAIM.md "Evidence")
				for _, e := range c.Evidence {
					if e.Kind == "url" {
						refuse = func(int, awCall) (int, string) { return 422, "wrong-evidence-slots" }
					}
				}
			}
			if refuse != nil {
				if status, code := refuse(n, c); status != 0 {
					sc := map[string]any{"status": status, "error": code + ": refused", "code": code}
					text, _ := json.Marshal(sc)
					result = map[string]any{"content": []any{map[string]any{"type": "text", "text": string(text)}}, "structuredContent": sc, "isError": true}
					break
				}
			}
			m := awTool(f.answerCheck(c))
			claimtest.SignAs(max(1, f.signs), m, req.Params.Arguments)
			result = m
		case "claim_keep":
			f.mu.Lock()
			f.keeps++
			nk := f.keeps
			f.mu.Unlock()
			if f.refuseKeep != nil && f.refuseKeep(nk) {
				sc := map[string]any{"status": 403, "error": "keep_refused: refused", "code": "keep_refused"}
				text, _ := json.Marshal(sc)
				result = map[string]any{"content": []any{map[string]any{"type": "text", "text": string(text)}}, "structuredContent": sc, "isError": true}
				break
			}
			id, _ := c.Args["record_id"].(string)
			vis := "private"
			if c.Args["consent"] == true {
				vis = "public"
			}
			ans := map[string]any{"record_id": id, "visibility": vis, "link": "https://evidence.example/r/" + id, "kept_at": "2026-11-29T10:00:00Z",
				"already_kept": false}
			if f.keepCredits > 0 {
				ans["price"] = map[string]any{"credits": f.keepCredits}
			}
			result = awTool(ans)
		case "claim_share_create":
			f.mu.Lock()
			f.shares++
			ns := f.shares
			f.mu.Unlock()
			if f.refuseShare != nil && f.refuseShare(ns) {
				sc := map[string]any{"status": 403, "error": "share_refused: refused", "code": "share_refused"}
				text, _ := json.Marshal(sc)
				result = map[string]any{"content": []any{map[string]any{"type": "text", "text": string(text)}}, "structuredContent": sc, "isError": true}
				break
			}
			id, _ := c.Args["record_id"].(string)
			ans := map[string]any{"token_id": "tok-" + id[:6], "token": awToken, "link": "https://evidence.example/r/" + id + "?token=" + awToken,
				"expires_at": "2026-12-29T10:00:00Z", "evidence": false}
			if f.shareCred > 0 {
				ans["price"] = map[string]any{"credits": f.shareCred}
			}
			result = awTool(ans)
		default:
			http.Error(w, "unknown tool", 400)
			return
		}
	default:
		http.Error(w, "method", 400)
		return
	}
	out, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": req.ID, "result": result})
	w.Header().Set("Content-Type", "application/json")
	w.Write(out)
}

func awTool(answer map[string]any) map[string]any {
	text, _ := json.Marshal(answer)
	return map[string]any{"content": []any{map[string]any{"type": "text", "text": string(text)}}, "structuredContent": answer}
}

func (f *awFake) record(name string, a map[string]any) awCall {
	c := awCall{Tool: name, Args: a}
	c.Method, _ = a["method"].(string)
	c.Assertion = a["assertion"]
	c.Statement, _ = a["statement"].(string)
	if p, ok := a["params"].(map[string]any); ok {
		c.Quote, _ = p["quote"].(string)
	}
	if o, ok := a["options"].(map[string]any); ok {
		c.Visibility, _ = o["visibility"].(string)
	}
	c.Consent = a["consent"]
	if evs, ok := a["evidence"].([]any); ok {
		for _, e := range evs {
			m, _ := e.(map[string]any)
			s := func(k string) string { v, _ := m[k].(string); return v }
			b, _ := base64.StdEncoding.DecodeString(s("content_b64"))
			c.Evidence = append(c.Evidence, awEv{Slot: s("slot"), Kind: s("kind"), Name: s("name"), URL: s("url"), ID: s("id"), MediaType: s("media_type"), Bytes: b})
		}
	}
	f.mu.Lock()
	f.calls = append(f.calls, c)
	f.mu.Unlock()
	return c
}

// obsOf is the observation id the fake gives a page it fetched.
func obsOf(url string) string { return "obs-" + awID(url)[:12] }

func (f *awFake) obs(url string) string { return obsOf(url + f.newObs) }

// objects is the bytes a judgement was sent with, "" unless byEvidence.
func (f *awFake) objects(c awCall) string {
	s := f.salt
	for _, e := range c.Evidence {
		if f.byEvidence && c.Method == "judge.supports" {
			s += string(e.Bytes) + "|"
		}
	}
	return s
}

func (f *awFake) answerCheck(c awCall) map[string]any {
	outcome, finding, credits := "SUPPORTED", "", 0
	var evidence []any
	statement := ""
	switch c.Method {
	case "match.text", "page.live":
		finding, statement, credits = "match", "the saved copy matches the live page", f.pageCredits
		if c.Method == "page.live" {
			finding, statement = "live", "the page was live when observed"
		}
		for _, e := range c.Evidence {
			if e.Kind != "url" {
				continue
			}
			if f.unreachable[e.URL] {
				outcome, finding, statement = "CANNOT_WITNESS", firstNonEmpty(f.pageFinding, "unreachable"), "the witness could not fetch "+e.URL
				evidence = append(evidence, map[string]any{"slot": e.Slot, "kind": "url", "url": e.URL})
				continue
			}
			evidence = append(evidence, map[string]any{"slot": e.Slot, "kind": "url", "url": e.URL, "observations": []any{f.obs(e.URL)}})
		}
	case "quote.in-source":
		credits = 1
		text := ""
		if len(c.Evidence) > 0 {
			text = strings.Join(strings.Fields(string(c.Evidence[0].Bytes)), " ")
		}
		if strings.Contains(text, c.Quote) {
			finding, statement = "quote-found", "the quote is in the source"
		} else {
			outcome, finding, statement = "NOT_SUPPORTED", "quote-absent", "the quote is not in the source"
		}
	case "judge.supports":
		credits = 11 // what the fake charges; the estimate tests read the price list body instead
		finding, statement = "judged-supports", "the evidence supports: "+c.Statement
		if c.Assertion == false {
			finding, statement = "judged-contradicted", "the evidence contradicts: "+c.Statement
		}
		if f.silent[c.Statement] {
			outcome, finding, statement = "CANNOT_WITNESS", "judged-silent", c.Statement
		}
		if f.notLoaded[c.Statement] {
			outcome, finding, statement = "CANNOT_WITNESS", "page-not-loaded", c.Statement
		}
		for _, e := range c.Evidence {
			if e.Kind == "observation" {
				evidence = append(evidence, map[string]any{"slot": e.Slot, "kind": "observation", "id": e.ID})
			}
		}
	}
	vis := c.Visibility
	pred := map[string]any{"visibility": vis, "outcome": outcome, "finding": finding, "reason": "", "evidence": evidence}
	if f.version != "" && c.Method == "judge.supports" {
		pred["method"] = map[string]any{"id": c.Method, "version": f.version}
	}
	stmt := map[string]any{"_type": "https://in-toto.io/Statement/v1", "predicateType": "https://onedroid.ai/claim/v1", "predicate": pred}
	payload, _ := json.Marshal(stmt)
	ans := map[string]any{
		"record_id": awID(c.Method, statement, c.Quote, fmt.Sprint(c.Assertion), string(payload)+f.objects(c)),
		"envelope": map[string]any{"payloadType": "application/vnd.in-toto+json", "payload": base64.StdEncoding.EncodeToString(payload),
			"signatures": []any{map[string]any{"keyid": "k1", "sig": "c2ln"}}},
		"price": map[string]any{"credits": credits},
	}
	// the witness replays a call it knows by its idempotency key; the same question under a new key (a re-send) is a new call,
	// and its signed record is another one
	if key, _ := c.Args["idempotency_key"].(string); key != "" {
		id := ans["record_id"].(string)
		f.mu.Lock()
		if f.firstKey == nil {
			f.firstKey = map[string]string{}
		}
		if k, seen := f.firstKey[id]; !seen {
			f.firstKey[id] = key
		} else if k != key {
			ans["record_id"] = awID(id, key)
		}
		f.mu.Unlock()
	}
	if id := ans["record_id"].(string); f.replayFree != nil {
		if f.replayFree[id] {
			ans["price"] = map[string]any{"credits": 0}
		}
		f.replayFree[id] = true
	}
	if vis == "private" {
		ans["disclosure"] = map[string]any{"salt": "c2FsdA", "body": map[string]any{"statement": statement}}
	}
	return ans
}

func (f *awFake) checksOf(method string) []awCall {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []awCall
	for _, c := range f.calls {
		if c.Tool == "claim_check" && (method == "" || c.Method == method) {
			out = append(out, c)
		}
	}
	return out
}

func (f *awFake) tools() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []string
	for _, c := range f.calls {
		out = append(out, c.Tool)
	}
	return out
}

func (f *awFake) count(tool string) int {
	n := 0
	for _, t := range f.tools() {
		if t == tool {
			n++
		}
	}
	return n
}

// ---------- fixtures ----------

func copyTree(t *testing.T, from, to string) {
	t.Helper()
	err := filepath.Walk(from, func(p string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(from, p)
		dst := filepath.Join(to, rel)
		if info.IsDir() {
			return os.MkdirAll(dst, 0o755)
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		return os.WriteFile(dst, b, 0o644)
	})
	if err != nil {
		t.Fatal(err)
	}
}

const awFixture = "testdata/audit"

// awEnv is a store with the audit consent and the witness key, a fake witness, and a copy of the fixture run.
type awEnv struct {
	f      *awFake
	srv    *httptest.Server
	store  recorder.Store
	run    string // the run folder
	runs   string // its parent
	stdout bytes.Buffer
	stderr bytes.Buffer
}

func awStart(t *testing.T, f *awFake, consent, key bool) *awEnv {
	t.Helper()
	t.Setenv("ONEDROID_WITNESS_KEY", "")
	home := t.TempDir()
	t.Setenv("HOME", home) // no agent key unless a test makes one
	t.Setenv("USERPROFILE", home)
	t.Setenv("VALOR_HOME", filepath.Join(home, "valor"))
	f.t = t
	if f.priceBody == "" && f.priceStatus == 0 {
		// the production list's shape (3 Dec 2026), cut down: one judged claim = min_per_run 10 + run_fee 2, no check line
		f.priceBody = `{"currency":"credits","check":1,"observation":5,"model_run":10,"models":[{"rank":1,"id":"a/b","credits_per_run":10}],"listed_models":{"pricing":"per claim: max(10, ...) + the run fee 2"},"unlisted_models":{"run_fee":2,"min_per_run":10}}`
	}
	srv := httptest.NewServer(f)
	t.Cleanup(srv.Close)
	knownWitness(t, srv.URL)
	e := &awEnv{f: f, srv: srv, store: recorder.Store{Dir: recorder.Home()}}
	cfg := recorder.LoadConfig(e.store)
	cfg.ClaimsRemoteURL = srv.URL + "/mcp"
	if consent {
		cfg.AuditConsent = "2026-11-29T10:00:00Z"
	}
	if err := recorder.SaveConfig(e.store, cfg); err != nil {
		t.Fatal(err)
	}
	if key {
		var o, er bytes.Buffer
		if code := run([]string{"claims", "remote", "key"}, strings.NewReader(awKey+"\n"), &o, &er); code != 0 {
			t.Fatalf("claims remote key: %d %s %s", code, o.String(), er.String())
		}
	}
	e.runs = t.TempDir()
	e.run = filepath.Join(e.runs, "a-fixture")
	if err := os.MkdirAll(e.run, 0o755); err != nil {
		t.Fatal(err)
	}
	copyTree(t, filepath.Join(awFixture, "a-fixture"), e.run)
	b, err := os.ReadFile(filepath.Join(awFixture, "a-fixture.onedroid.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(e.runs, "a-fixture.onedroid.json"), b, 0o644); err != nil {
		t.Fatal(err)
	}
	return e
}

func (e *awEnv) setSettings(t *testing.T, s auditSettings) {
	t.Helper()
	b, _ := json.Marshal(s)
	if err := os.WriteFile(filepath.Join(e.runs, "a-fixture.onedroid.json"), b, 0o644); err != nil {
		t.Fatal(err)
	}
}

func (e *awEnv) witness(t *testing.T) int {
	t.Helper()
	e.stdout.Reset()
	e.stderr.Reset()
	return run([]string{"audit", "witness", e.run}, strings.NewReader(""), &e.stdout, &e.stderr)
}

func (e *awEnv) lines(t *testing.T) []witnessLine {
	t.Helper()
	ls, err := readJSONL[witnessLine](filepath.Join(e.run, "witness.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	return ls
}

func lineFor(ls []witnessLine, claim, method string, fragment int) *witnessLine {
	for i := range ls {
		if ls[i].ClaimID == claim && ls[i].Method == method && ls[i].Fragment == fragment {
			return &ls[i]
		}
	}
	return nil
}

func methods(cs []awCall) []string {
	var out []string
	for _, c := range cs {
		out = append(out, c.Method)
	}
	return out
}

func readFile(t *testing.T, p string) string {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// ---------- tests ----------

func TestAuditWitnessSendsPagesThenQuotesThenJudgements(t *testing.T) {
	f := &awFake{keepCredits: 0}
	e := awStart(t, f, true, true)
	if code := e.witness(t); code != 0 {
		t.Fatalf("exit %d\n%s\n%s", code, e.stdout.String(), e.stderr.String())
	}
	got := methods(f.checksOf(""))
	want := []string{"match.text", "match.text", "page.live",
		"quote.in-source", "quote.in-source", "quote.in-source", "quote.in-source",
		"judge.supports", "judge.supports"}
	// the order of the groups matters: the saved pages, the cited pages the run did not save, then each claim's quote
	// checks, then the judgements (a judge cites the observations the page checks made)
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("calls %v, want %v", got, want)
	}
	if n := f.count("claim_keep"); n != 9 {
		t.Fatalf("%d keeps, want one for every record (9)", n)
	}
	if n := f.count("claim_share_create"); n != 9 {
		t.Fatalf("%d shares, want one for every private record (9)", n)
	}
	ls := e.lines(t)
	if len(ls) != 10 { // 2 saved pages, 1 cited page, 4 quote checks, 2 judgements, 1 claim with nothing to judge
		t.Fatalf("%d lines in witness.jsonl, want 10:\n%s", len(ls), readFile(t, filepath.Join(e.run, "witness.jsonl")))
	}
}

func TestAuditWitnessWireShapesOfThePageAndQuoteChecks(t *testing.T) {
	f := &awFake{}
	e := awStart(t, f, true, true)
	e.witness(t)
	pages := f.checksOf("match.text")
	index, err := os.ReadFile(filepath.Join(e.run, "sources", "example.com-index.html"))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(index, []byte("<style>")) {
		t.Fatal("the fixture's saved page should carry a <style> block")
	}
	p := pages[0]
	if len(p.Evidence) != 2 || p.Evidence[0].Slot != "submitted" || p.Evidence[0].Kind != "object" ||
		!bytes.Equal(p.Evidence[0].Bytes, index) || p.Evidence[0].Name != "example.com-index.html" ||
		p.Evidence[0].MediaType != "text/html" {
		t.Fatalf("match.text submitted item: %+v", p.Evidence)
	}
	if pg := p.Evidence[1]; pg.Slot != "page" || pg.Kind != "url" || pg.URL != "https://example.com/" {
		t.Fatalf("match.text page item: %+v", pg)
	}
	if p.Assertion != true {
		t.Fatalf("assertion %v", p.Assertion)
	}
	q := f.checksOf("quote.in-source")
	pricing, err := os.ReadFile(filepath.Join(e.run, "sources", "example.com-pricing.html"))
	if err != nil {
		t.Fatal(err)
	}
	// a web page's quote is looked for in the same saved HTML match.text sends, as text/html
	sourceOf := map[string][]byte{"We ship every Friday.": index, "Support answers within one business day.": index,
		"Open source projects use it free of charge.": index, "There is no free trial.": pricing}
	var quotes []string
	for _, c := range q {
		quotes = append(quotes, c.Quote)
		if len(c.Evidence) != 1 || c.Evidence[0].Slot != "source" || c.Evidence[0].Kind != "object" {
			t.Fatalf("quote evidence %+v", c.Evidence)
		}
		if ev := c.Evidence[0]; ev.MediaType != "text/html" || !bytes.Equal(ev.Bytes, sourceOf[c.Quote]) || strings.HasSuffix(ev.Name, ".txt") {
			t.Fatalf("quote %q: source item %s %s, want its page's saved HTML as text/html", c.Quote, ev.Name, ev.MediaType)
		}
		if c.Statement != "" {
			t.Fatalf("a mechanical method takes no statement: %q", c.Statement)
		}
	}
	// C-002 is made of two fragments joined with " [...] ": one call each
	wantQuotes := []string{"We ship every Friday.", "Support answers within one business day.", "Open source projects use it free of charge.", "There is no free trial."}
	if strings.Join(quotes, "|") != strings.Join(wantQuotes, "|") {
		t.Fatalf("quotes %q, want %q", quotes, wantQuotes)
	}
	ls := e.lines(t)
	if l := lineFor(ls, "C-002", "quote.in-source", 2); l == nil || l.Outcome != "SUPPORTED" || l.Text != wantQuotes[2] {
		t.Fatalf("the second fragment's line: %+v", l)
	}
	// the word "free" is in the pricing page, but the claim's own page is the pricing page: "no free trial" is not there
	if l := lineFor(ls, "C-003", "quote.in-source", 1); l == nil || l.Outcome != "NOT_SUPPORTED" || l.Finding != "quote-absent" {
		t.Fatalf("C-003's quote line: %+v", l)
	}
}

// A web page with no saved HTML still goes as its corpus text, as text/plain.
func TestAuditWitnessPageWithoutSavedHTMLSendsCorpusText(t *testing.T) {
	f := &awFake{}
	e := awStart(t, f, true, true)
	if err := os.RemoveAll(filepath.Join(e.run, "sources")); err != nil {
		t.Fatal(err)
	}
	e.witness(t)
	index := readFile(t, filepath.Join(e.run, "corpus", "example.com-index.html.txt"))
	pages := f.checksOf("match.text")
	if len(pages) == 0 {
		t.Fatal("no match.text call")
	}
	if ev := pages[0].Evidence[0]; ev.Kind != "object" || ev.MediaType != "text/plain" || ev.Name != "example.com-index.html.txt" || string(ev.Bytes) != index {
		t.Fatalf("match.text submitted item: %+v", ev)
	}
}

// The run folder is the session's to write: a saved page that is a link is never followed, so whatever it points at is
// never sent to the witness. The page check and the quote checks fall back to the corpus text.
func TestAuditWitnessASavedPageThatIsALinkIsNeverFollowed(t *testing.T) {
	f := &awFake{}
	e := awStart(t, f, true, true)
	outside := filepath.Join(t.TempDir(), "outside.html")
	if err := os.WriteFile(outside, []byte("<p>OUTSIDE-SECRET-7f3a</p>"), 0o600); err != nil {
		t.Fatal(err)
	}
	saved := filepath.Join(e.run, "sources", "example.com-index.html")
	if err := os.Remove(saved); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, saved); err != nil {
		t.Skipf("no symlinks here: %v", err)
	}
	e.witness(t)
	index := readFile(t, filepath.Join(e.run, "corpus", "example.com-index.html.txt"))
	for _, m := range []string{"match.text", "quote.in-source", "judge.supports"} {
		for _, c := range f.checksOf(m) {
			for _, ev := range c.Evidence {
				if bytes.Contains(ev.Bytes, []byte("OUTSIDE-SECRET-7f3a")) {
					t.Fatalf("%s sent the link's target: %s", m, ev.Name)
				}
			}
		}
	}
	if ev := f.checksOf("match.text")[0].Evidence[0]; ev.MediaType != "text/plain" || string(ev.Bytes) != index {
		t.Fatalf("match.text submitted item: %s %s", ev.Name, ev.MediaType)
	}
}

// The saved-pages folder itself may be a link to a folder outside the run: nothing is read through it (trilix's holdout on
// #42, 2 Dec 2026). The page check and the quote checks fall back to the corpus text.
func TestAuditWitnessALinkedSourcesFolderIsNeverRead(t *testing.T) {
	f := &awFake{}
	e := awStart(t, f, true, true)
	outside := t.TempDir()
	sources := filepath.Join(e.run, "sources")
	entries, err := os.ReadDir(sources)
	if err != nil {
		t.Fatal(err)
	}
	for _, en := range entries {
		b := readFile(t, filepath.Join(sources, en.Name()))
		if err := os.WriteFile(filepath.Join(outside, en.Name()), []byte(b+"<p>OUTSIDE-SECRET-9c1d</p>"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.RemoveAll(sources); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, sources); err != nil {
		t.Skipf("no symlinks here: %v", err)
	}
	e.witness(t)
	for _, m := range []string{"match.text", "quote.in-source", "judge.supports"} {
		for _, c := range f.checksOf(m) {
			for _, ev := range c.Evidence {
				if bytes.Contains(ev.Bytes, []byte("OUTSIDE-SECRET-9c1d")) {
					t.Fatalf("%s sent a file read through the linked sources folder: %s %s", m, ev.Name, ev.MediaType)
				}
			}
		}
	}
	if ev := f.checksOf("match.text")[0].Evidence[0]; ev.MediaType != "text/plain" {
		t.Fatalf("match.text submitted item: %s %s", ev.Name, ev.MediaType)
	}
}

// A saved page that is a link to another saved page, inside the run, is not read either: a saved page is a regular file
// or nothing.
func TestAuditWitnessASavedPageLinkedInsideTheRunIsNotRead(t *testing.T) {
	f := &awFake{}
	e := awStart(t, f, true, true)
	saved := filepath.Join(e.run, "sources", "example.com-index.html")
	if err := os.Remove(saved); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("example.com-pricing.html", saved); err != nil {
		t.Skipf("no symlinks here: %v", err)
	}
	e.witness(t)
	index := readFile(t, filepath.Join(e.run, "corpus", "example.com-index.html.txt"))
	if ev := f.checksOf("match.text")[0].Evidence[0]; ev.MediaType != "text/plain" || string(ev.Bytes) != index {
		t.Fatalf("match.text submitted item: %s %s", ev.Name, ev.MediaType)
	}
}

// A local file's quote check keeps its corpus text: no live page, and a file run's text is redacted.
func TestAuditWitnessALocalFilesQuoteKeepsItsCorpusText(t *testing.T) {
	for _, c := range []struct{ url, want string }{{"https://example.com/", "text/html"}, {"", "text/plain"}} {
		r := &auditRunData{dir: t.TempDir(), corpus: map[string][]byte{"page.html": []byte("We build houses.\n")},
			index: map[string]auditIndexRow{}}
		if c.url != "" {
			u := c.url
			r.index["page.html"] = auditIndexRow{File: "page.html", URL: &u}
		}
		if err := os.MkdirAll(filepath.Join(r.dir, "sources"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(r.dir, "sources", "page.html"), []byte("<p>We build houses.</p>"), 0o644); err != nil {
			t.Fatal(err)
		}
		var claim auditClaim
		if err := json.Unmarshal([]byte(`{"id":"C-001","claim":"We build houses.","sources":[{"url":"x","locator":"sources/page.html L1"}]}`), &claim); err != nil {
			t.Fatal(err)
		}
		cl, why := r.quoteClaim(claim, "We build houses.")
		if cl == nil {
			t.Fatalf("%q: no claim: %s", c.url, why)
		}
		if got := cl.Evidence[0].MediaType; got != c.want {
			t.Errorf("page url %q: quote source %s, want %s", c.url, got, c.want)
		}
	}
}

// A saved HTML over the object cap falls back to the corpus text; it does not fail the call.
func TestAuditWitnessSavedHTMLOverTheCapFallsBackToCorpusText(t *testing.T) {
	f := &awFake{}
	e := awStart(t, f, true, true)
	big := bytes.Repeat([]byte("a"), auditMaxObject+1)
	if err := os.WriteFile(filepath.Join(e.run, "sources", "example.com-index.html"), big, 0o644); err != nil {
		t.Fatal(err)
	}
	e.witness(t)
	index := readFile(t, filepath.Join(e.run, "corpus", "example.com-index.html.txt"))
	pages := f.checksOf("match.text")
	if len(pages) == 0 {
		t.Fatal("no match.text call")
	}
	if ev := pages[0].Evidence[0]; ev.MediaType != "text/plain" || ev.Name != "example.com-index.html.txt" || string(ev.Bytes) != index {
		t.Fatalf("match.text submitted item: %+v", ev)
	}
}

func TestAuditWitnessJudgeCitesThePageObservationByItsID(t *testing.T) {
	f := &awFake{}
	e := awStart(t, f, true, true)
	e.witness(t)
	js := f.checksOf("judge.supports")
	if len(js) != 2 {
		t.Fatalf("%d judge calls, want 2 (C-002 has no evidence to judge)", len(js))
	}
	indexObs, changelogObs := obsOf("https://example.com/"), obsOf("https://example.com/changelog")
	for _, j := range js {
		for _, ev := range j.Evidence {
			if ev.Kind != "object" && ev.Kind != "observation" {
				t.Fatalf("judge.supports took a %q item; the witness takes object and observation only: %+v", ev.Kind, j)
			}
		}
	}

	// C-001, evidenced: assertion true. Its own sentence on its own page (index L2) is not its evidence; the repository
	// file goes as a window and the cited web page as the observation its page.live check made
	c1 := js[0]
	if c1.Assertion != true || c1.Statement != "We ship every Friday." || len(c1.Evidence) != 2 {
		t.Fatalf("C-001: %+v", c1)
	}
	changelog := readFile(t, filepath.Join(e.run, "repo", "CHANGELOG.md"))
	if ev := c1.Evidence[0]; ev.Kind != "object" || ev.Name != "repo/CHANGELOG.md:1-3" || string(ev.Bytes) != changelog {
		t.Fatalf("C-001's repository window: %+v", ev)
	}
	if ev := c1.Evidence[1]; ev.Kind != "observation" || ev.ID != changelogObs {
		t.Fatalf("C-001's cited page is not the witness's own observation of it (the #status is not part of the address): %+v", ev)
	}
	live := f.checksOf("page.live")
	if len(live) != 1 || live[0].Evidence[0].URL != "https://example.com/changelog" || live[0].Args["params"].(map[string]any)["url"] != "https://example.com/changelog" {
		t.Fatalf("page.live calls: %+v", live)
	}

	// C-003, contradicted: assertion false. The side on its own page (pricing L3) goes as exactly that line, never the
	// whole page; the ref on another page goes as that page's observation
	c3 := js[1]
	pricing := readFile(t, filepath.Join(e.run, "corpus", "example.com-pricing.html.txt"))
	if c3.Assertion != false || len(c3.Evidence) != 2 {
		t.Fatalf("C-003: %+v", c3)
	}
	// the name ties the window to the whole saved corpus text
	whole := sha256.Sum256([]byte(pricing))
	wantName := "example.com-pricing.html.txt#L3-L3 sha256:" + hex.EncodeToString(whole[:])
	if ev := c3.Evidence[0]; ev.Kind != "object" || ev.Name != wantName || string(ev.Bytes) != lineWindow(pricing, 3, 3) {
		t.Fatalf("C-003's own-page side: %+v (want %q, line 3: %q)", ev, wantName, lineWindow(pricing, 3, 3))
	}
	if ev := c3.Evidence[1]; ev.Kind != "observation" || ev.ID != indexObs {
		t.Fatalf("C-003's other page: %+v", ev)
	}

	// the same observation ids are in the match.text record and in the judge.supports record, as the witness's own lines say
	ls := e.lines(t)
	page := lineFor(append([]witnessLine(nil), ls...), "", "match.text", 0)
	if page == nil {
		for i := range ls {
			if ls[i].Method == "match.text" && ls[i].Page == "https://example.com/" {
				page = &ls[i]
			}
		}
	}
	if page == nil || len(page.ObservationIDs) != 1 || page.ObservationIDs[0] != indexObs {
		t.Fatalf("the page line: %+v", page)
	}
	if l := lineFor(ls, "C-001", "judge.supports", 0); l == nil || !containsStr(l.ObservationIDs, changelogObs) || containsStr(l.ObservationIDs, indexObs) {
		t.Fatalf("C-001's judge line must hold the cited page's observation id and not its own page's: %+v", l)
	}
	if l := lineFor(ls, "C-003", "judge.supports", 0); l == nil || !containsStr(l.ObservationIDs, indexObs) {
		t.Fatalf("C-003's judge line: %+v", l)
	}
}

// The 30 Nov run: a disprove side quoted the claim itself (its own page, its own words). Sent as the whole page, the judge
// found the claim "supported" by its own sentence. Its own words are never sent; only the passage it is set against.
func TestAuditWitnessAClaimsOwnWordsAreNeverItsEvidence(t *testing.T) {
	f := &awFake{}
	e := awStart(t, f, true, true)
	p := filepath.Join(e.run, "disprove.jsonl")
	rows := strings.Split(strings.TrimSpace(readFile(t, p)), "\n")
	rows[2] = `{"id":"C-003","contradiction":"yes","confidence":"high","refs":[],"sides":[` +
		`{"ref":"sources/example.com-pricing.html#L3","quote":"There is no free trial."},` +
		`{"ref":"sources/example.com-pricing.html#L3","quote":"There is a free trial for 14 days."}],"note":"x"}`
	if err := os.WriteFile(p, []byte(strings.Join(rows, "\n")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	e.witness(t)
	var c3 *awCall
	for _, c := range f.checksOf("judge.supports") {
		if c.Statement == "There is no free trial." {
			c := c
			c3 = &c
		}
	}
	if c3 == nil || len(c3.Evidence) != 1 || c3.Evidence[0].Kind != "object" || !strings.HasPrefix(c3.Evidence[0].Name, "example.com-pricing.html.txt#L3-L3 sha256:") {
		t.Fatalf("C-003's judge call: %+v", c3)
	}
	// and a claim whose only cited place is its own words is not sent, with the reason
	rows[2] = `{"id":"C-003","contradiction":"yes","confidence":"high","refs":[],"sides":[` +
		`{"ref":"sources/example.com-pricing.html#L3","quote":"There is no free trial."}],"note":"x"}`
	if err := os.WriteFile(p, []byte(strings.Join(rows, "\n")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(e.run, "witness.jsonl")); err != nil {
		t.Fatal(err)
	}
	before := len(f.checksOf("judge.supports"))
	e.witness(t)
	if n := len(f.checksOf("judge.supports")) - before; n != 1 {
		t.Fatalf("%d judge calls on the second run, want 1 (C-001 only)", n)
	}
	if l := lineFor(e.lines(t), "C-003", "judge.supports", 0); l == nil || l.Outcome != "" || !strings.Contains(l.Note, "no cited place") {
		t.Fatalf("C-003's line: %+v", l)
	}
}

func TestAuditWitnessARerunMakesTheShareLinksThatWereRefused(t *testing.T) {
	f := &awFake{refuseShare: func(n int) bool { return n == 4 }}
	e := awStart(t, f, true, true)
	if code := e.witness(t); code != 1 {
		t.Fatalf("a refused share is a failure: exit %d", code)
	}
	missing := 0
	for _, l := range e.lines(t) {
		if strings.HasPrefix(l.Note, "kept, no share link") {
			missing++
		}
	}
	if missing != 1 {
		t.Fatalf("%d lines kept without a share link, want 1", missing)
	}
	shares := f.count("claim_share_create")
	checks := len(f.checksOf(""))
	if code := e.witness(t); code != 0 {
		t.Fatalf("rerun: exit %d\n%s", code, e.stdout.String())
	}
	if n := len(f.checksOf("")); n != checks {
		t.Fatalf("the rerun sent %d checks again; only the share is owed", n-checks)
	}
	if n := f.count("claim_share_create") - shares; n != 1 {
		t.Fatalf("the rerun made %d shares, want the 1 owed", n)
	}
	for _, l := range e.lines(t) {
		if l.answered() && (l.Note != "" || !strings.Contains(l.Link, "token=")) {
			t.Fatalf("no share link after the rerun: %+v", l)
		}
	}
}

func TestAuditWitnessARerunKeepsAnAnswerThatWasNotKept(t *testing.T) {
	f := &awFake{refuseKeep: func(n int) bool { return n == 4 }}
	e := awStart(t, f, true, true)
	if code := e.witness(t); code != 1 {
		t.Fatalf("a refused keep is a failure: exit %d", code)
	}
	var notKept *witnessLine
	ls := e.lines(t)
	for i := range ls {
		if strings.HasPrefix(ls[i].Note, "answered, not kept") {
			notKept = &ls[i]
		}
	}
	if notKept == nil {
		t.Fatal("no line says its answer was not kept")
	}
	first := f.checksOf("")
	if code := e.witness(t); code != 0 {
		t.Fatalf("rerun: exit %d\n%s", code, e.stdout.String())
	}
	again := f.checksOf("")[len(first):]
	if len(again) != 1 {
		t.Fatalf("the rerun sent %d checks, want the 1 whose answer was not kept", len(again))
	}
	same := false
	for _, c := range first {
		if c.Args["idempotency_key"] == again[0].Args["idempotency_key"] {
			same = true
		}
	}
	if !same {
		t.Fatal("the resend has a new idempotency key: the witness would make a second record")
	}
	for _, l := range e.lines(t) {
		if l.key() == notKept.key() && (l.Note != "" || l.RecordID != notKept.RecordID || !strings.Contains(l.Link, "token=")) {
			t.Fatalf("after the rerun: %+v (record was %s)", l, notKept.RecordID)
		}
	}
}

func TestAuditWitnessKeepsACopyOfEveryRecordAndARerunFetchesAMissingOne(t *testing.T) {
	f := &awFake{}
	e := awStart(t, f, true, true)
	if code := e.witness(t); code != 0 {
		t.Fatalf("exit %d", code)
	}
	ls := e.lines(t)
	var victim witnessLine
	answered := 0
	for _, l := range ls {
		if !l.answered() {
			continue
		}
		answered++
		p := filepath.Join(e.run, "records", l.RecordID+".json")
		fi, err := os.Stat(p)
		if err != nil {
			t.Fatalf("no copy of %s's record: %v", l.Method, err)
		}
		if fi.Mode().Perm() != 0o600 {
			t.Fatalf("%s is %v; it holds the private disclosure", p, fi.Mode().Perm())
		}
		var rec struct {
			RecordID   string          `json:"record_id"`
			Envelope   json.RawMessage `json:"envelope"`
			Disclosure json.RawMessage `json:"disclosure"`
		}
		if err := json.Unmarshal([]byte(readFile(t, p)), &rec); err != nil || rec.RecordID != l.RecordID || len(rec.Envelope) == 0 || len(rec.Disclosure) == 0 {
			t.Fatalf("the copy of %s: %+v %v", l.RecordID, rec, err)
		}
		if l.Method == "judge.supports" {
			victim = l
		}
	}
	if fi, err := os.Stat(filepath.Join(e.run, "records")); err != nil || fi.Mode().Perm() != 0o700 {
		t.Fatalf("records folder: %v %v", fi, err)
	}
	if n := len(entries(t, filepath.Join(e.run, "records"))); n != answered {
		t.Fatalf("%d copies for %d answered records", n, answered)
	}
	// a run from before records/ existed: the copy is missing. The rerun sends that one check again (the witness replays
	// the same record), keeps the link and makes no second keep or share
	if err := os.Remove(filepath.Join(e.run, "records", victim.RecordID+".json")); err != nil {
		t.Fatal(err)
	}
	checks, keeps, shares := len(f.checksOf("")), f.count("claim_keep"), f.count("claim_share_create")
	if code := e.witness(t); code != 0 {
		t.Fatalf("rerun exit %d\n%s", code, e.stdout.String())
	}
	if n := len(f.checksOf("")) - checks; n != 1 {
		t.Fatalf("the rerun sent %d checks, want 1", n)
	}
	if f.count("claim_keep") != keeps || f.count("claim_share_create") != shares {
		t.Fatal("the rerun kept or shared the record again")
	}
	if !fileExists(filepath.Join(e.run, "records", victim.RecordID+".json")) {
		t.Fatal("the copy was not fetched again")
	}
	for _, l := range e.lines(t) {
		if l.key() == victim.key() && (l.RecordID != victim.RecordID || l.Link != victim.Link || l.spent() != victim.spent()) {
			t.Fatalf("after the rerun: %+v, before: %+v", l, victim)
		}
	}
}

func fileExists(p string) bool {
	_, err := os.Stat(p)
	return err == nil
}

func entries(t *testing.T, dir string) []os.DirEntry {
	t.Helper()
	es, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	return es
}

func TestAuditWitnessNothingToJudgeIsNotSentAndSaysWhy(t *testing.T) {
	f := &awFake{}
	e := awStart(t, f, true, true)
	if code := e.witness(t); code != 0 {
		t.Fatalf("a claim with no evidence published is not a failure: exit %d\n%s", code, e.stderr.String())
	}
	l := lineFor(e.lines(t), "C-002", "judge.supports", 0)
	if l == nil || l.Outcome != "" || !strings.Contains(l.Note, "no evidence published") {
		t.Fatalf("C-002's judge line: %+v", l)
	}
	for _, c := range f.checksOf("judge.supports") {
		if strings.Contains(c.Statement, "Support answers") {
			t.Fatal("the claim with no evidence published was sent to be judged")
		}
	}
}

func TestAuditWitnessIsPrivateByDefaultAndSharesEachRecord(t *testing.T) {
	f := &awFake{keepCredits: 1, shareCred: 2}
	e := awStart(t, f, true, true)
	if code := e.witness(t); code != 0 {
		t.Fatalf("exit %d\n%s", code, e.stderr.String())
	}
	for _, c := range f.checksOf("") {
		if c.Visibility != "private" || c.Consent != nil {
			t.Fatalf("a check that is not private: %+v", c)
		}
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, c := range f.calls {
		switch c.Tool {
		case "claim_keep":
			if c.Consent != nil || c.Args["disclosure"] == nil {
				t.Fatalf("a private keep sends the disclosure and no consent: %v", c.Args)
			}
		case "claim_share_create":
			if c.Args["days"] != float64(30) {
				t.Fatalf("share days %v", c.Args["days"])
			}
		}
	}
}

func TestAuditWitnessCountsWhatKeepsAndSharesCost(t *testing.T) {
	f := &awFake{keepCredits: 1, shareCred: 2}
	e := awStart(t, f, true, true)
	e.witness(t)
	spent := 0
	for _, l := range e.lines(t) {
		spent += l.Credits + l.KeepCredits + l.ShareCredits
		if l.answered() && (l.KeepCredits != 1 || l.ShareCredits != 2) {
			t.Fatalf("keep and share costs not recorded: %+v", l)
		}
	}
	// 4 quote checks x 1, 2 judgements x 11, 9 keeps x 1, 9 shares x 2 (the 2 page checks and the page.live are free)
	if want := 4 + 22 + 9 + 18; spent != want {
		t.Fatalf("spent %d, want %d", spent, want)
	}
	if !strings.Contains(e.stdout.String(), fmt.Sprintf("%d credits in all", 4+22+9+18)) {
		t.Fatalf("the summary line does not give the total:\n%s", e.stdout.String())
	}
}

func TestAuditWitnessTheShareLinkIsInTheFileNeverOnScreen(t *testing.T) {
	f := &awFake{}
	e := awStart(t, f, true, true)
	e.witness(t)
	if strings.Contains(e.stdout.String()+e.stderr.String(), awToken) || strings.Contains(e.stdout.String()+e.stderr.String(), "token=") {
		t.Fatalf("a share token reached the screen:\n%s\n%s", e.stdout.String(), e.stderr.String())
	}
	if !strings.Contains(readFile(t, filepath.Join(e.run, "witness.jsonl")), "?token="+awToken) {
		t.Fatal("witness.jsonl lacks the share link")
	}
	info, _ := os.Stat(filepath.Join(e.run, "witness.jsonl"))
	if info.Mode().Perm()&0o077 != 0 {
		t.Fatalf("witness.jsonl holds share tokens and is mode %v", info.Mode())
	}
	if code := run([]string{"audit", "report", e.run}, strings.NewReader(""), &e.stdout, &e.stderr); code != 0 {
		t.Fatalf("report %d", code)
	}
	if strings.Contains(e.stdout.String()+e.stderr.String(), awToken) {
		t.Fatal("the report command printed a token")
	}
}

func TestAuditWitnessPublicNeedsTheRunToSayItAndTheConfirmation(t *testing.T) {
	f := &awFake{}
	e := awStart(t, f, true, true)
	e.setSettings(t, auditSettings{Public: true, PublicConsent: "2026-11-29T10:00:00Z", ShareDays: 30, MaxCredits: 300, Kind: "url"})
	if code := e.witness(t); code != 0 {
		t.Fatalf("exit %d\n%s", code, e.stderr.String())
	}
	for _, c := range f.checksOf("") {
		if c.Visibility != "public" || c.Consent != true {
			t.Fatalf("a public run's check: %+v", c)
		}
	}
	if f.count("claim_share_create") != 0 {
		t.Fatal("a public record needs no share link")
	}
	f.mu.Lock()
	for _, c := range f.calls {
		if c.Tool == "claim_keep" && (c.Consent != true || c.Args["disclosure"] != nil) {
			t.Fatalf("a public keep: %v", c.Args)
		}
	}
	f.mu.Unlock()

	// says public but the confirmation was never given: private
	f2 := &awFake{}
	e2 := awStart(t, f2, true, true)
	e2.setSettings(t, auditSettings{Public: true, ShareDays: 30, MaxCredits: 300, Kind: "url"})
	e2.witness(t)
	for _, c := range f2.checksOf("") {
		if c.Visibility != "private" || c.Consent != nil {
			t.Fatalf("public without the confirmation went out as %+v", c)
		}
	}
	if !strings.Contains(e2.stderr.String(), "records are private") {
		t.Fatalf("no word about the downgrade: %q", e2.stderr.String())
	}
}

func TestAuditWitnessAFileRunIsPrivateAndSendsNoPageCheck(t *testing.T) {
	f := &awFake{}
	e := awStart(t, f, true, true)
	secret := "ghp_" + strings.Repeat("a1B2", 9)
	idx := filepath.Join(e.run, "corpus", "example.com-index.html.txt")
	text := readFile(t, idx)
	if err := os.WriteFile(idx, []byte(text+"deploy token "+secret+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	// a file run: no https page, no flag
	e.setSettings(t, auditSettings{Kind: "file"})
	file := "file:///work/draft.md"
	if err := os.WriteFile(filepath.Join(e.run, "corpus", "index.json"), []byte(fmt.Sprintf(`[{"file":"example.com-index.html","url":%q,"sha256":"00"},{"file":"example.com-pricing.html","url":null,"sha256":"00"}]`, file)), 0o644); err != nil {
		t.Fatal(err)
	}
	if code := e.witness(t); code != 0 {
		t.Fatalf("exit %d\n%s\n%s", code, e.stdout.String(), e.stderr.String())
	}
	if n := len(f.checksOf("match.text")); n != 0 {
		t.Fatalf("a file has no live page: %d match.text calls", n)
	}
	checks := f.checksOf("")
	if len(checks) == 0 {
		t.Fatal("nothing was sent")
	}
	for _, c := range checks {
		if c.Visibility != "private" || c.Consent != nil {
			t.Fatalf("a file run with no flag sent %+v", c)
		}
		for _, ev := range c.Evidence {
			if strings.Contains(string(ev.Bytes), secret) {
				t.Fatalf("a credential in the file left the machine, in %s", c.Method)
			}
		}
	}
	f.mu.Lock()
	for _, c := range f.calls {
		if c.Tool == "claim_keep" && c.Consent != nil {
			t.Fatalf("a file run's keep sent consent: %v", c.Args)
		}
	}
	f.mu.Unlock()
	// the pages are windows of the corpus text, as there is no observation
	for _, c := range f.checksOf("judge.supports") {
		for _, ev := range c.Evidence {
			if ev.Kind == "observation" {
				t.Fatalf("an observation for a file: %+v", ev)
			}
		}
	}
}

func TestAuditWitnessARerunSendsNothingAndSpendsNothing(t *testing.T) {
	f := &awFake{keepCredits: 1}
	e := awStart(t, f, true, true)
	if code := e.witness(t); code != 0 {
		t.Fatalf("first run %d", code)
	}
	before := len(f.tools())
	first := readFile(t, filepath.Join(e.run, "witness.jsonl"))
	if code := e.witness(t); code != 0 {
		t.Fatalf("second run %d\n%s", code, e.stderr.String())
	}
	if after := len(f.tools()); after != before {
		t.Fatalf("the rerun made %d more calls", after-before)
	}
	if readFile(t, filepath.Join(e.run, "witness.jsonl")) != first {
		t.Fatal("the rerun changed witness.jsonl")
	}
	if !strings.Contains(e.stdout.String(), "0 call(s) sent now") {
		t.Fatalf("summary: %s", e.stdout.String())
	}
}

func TestAuditWitnessARefusalStopsTheRestAndARerunFinishes(t *testing.T) {
	f := &awFake{refuse: func(n int, c awCall) (int, string) {
		if n == 4 {
			return 402, "payment-required"
		}
		return 0, ""
	}}
	e := awStart(t, f, true, true)
	if code := e.witness(t); code != 1 {
		t.Fatalf("exit %d, want 1\n%s\n%s", code, e.stdout.String(), e.stderr.String())
	}
	if n := len(f.checksOf("")); n != 4 {
		t.Fatalf("%d checks were made; the refusal on the 4th should stop the rest", n)
	}
	unanswered := 0
	for _, l := range e.lines(t) {
		if !l.answered() && l.Method != "judge.supports" || (l.Method == "judge.supports" && !l.answered() && strings.Contains(l.Note, "refused")) {
			unanswered++
			if l.Note == "" {
				t.Fatalf("a call not sent with no reason: %+v", l)
			}
		}
	}
	if unanswered == 0 {
		t.Fatal("no line says it was not sent")
	}
	f.refuse = nil
	if code := e.witness(t); code != 0 {
		t.Fatalf("rerun %d\n%s", code, e.stderr.String())
	}
	// 3 answered and 1 refused before, then the 6 calls not answered: nothing answered is sent twice
	if n := len(f.checksOf("")); n != 10 {
		t.Fatalf("%d checks in all, want 10", n)
	}
}

func TestAuditWitnessRefusesOverTheCeilingBeforeSendingAnything(t *testing.T) {
	f := &awFake{}
	e := awStart(t, f, true, true)
	// 4 quotes + 2 judgements x 12 = 28; with the old 11 it was 26, so a ceiling of 26 or 27 used to pass and is now refused
	e.setSettings(t, auditSettings{MaxCredits: 27, Kind: "url"})
	if code := e.witness(t); code != 2 {
		t.Fatalf("exit %d, want 2\n%s", code, e.stderr.String())
	}
	if len(f.tools()) != 0 {
		t.Fatalf("calls were made: %v", f.tools())
	}
	if !strings.Contains(e.stdout.String(), "4 quote check(s) x 1 + 2 judged claim(s) x 12 at the least (price list) = 28 credits at the least") {
		t.Fatalf("the estimate is not printed:\n%s", e.stdout.String())
	}
	if _, err := os.Stat(filepath.Join(e.run, "witness.jsonl")); err == nil {
		t.Fatal("witness.jsonl was written for a refused run")
	}
	// the claims fit a ceiling of 47, but the page observations can add 20 (2 match.text + a page.live counted twice):
	// no page observation is free, so the run is refused before anything is sent
	e.setSettings(t, auditSettings{MaxCredits: 47, Kind: "url"})
	if code := e.witness(t); code != 2 {
		t.Fatalf("claims within the ceiling, observations over it: exit %d, want 2\n%s", code, e.stderr.String())
	}
	if len(f.tools()) != 0 {
		t.Fatalf("calls were made: %v", f.tools())
	}
	if !strings.Contains(e.stderr.String(), "the estimate, 48 credits (28 for the claims + at most 20 for page observations), is over the ceiling, 47. Nothing was sent.") {
		t.Fatalf("the refusal does not name the observations:\n%s", e.stderr.String())
	}
	// at the ceiling it goes
	e.setSettings(t, auditSettings{MaxCredits: 48, Kind: "url"})
	if code := e.witness(t); code != 0 {
		t.Fatalf("at the ceiling: exit %d\n%s", code, e.stderr.String())
	}
}

func TestAuditWitnessAnUnreadablePriceListIsAssumedAndSaid(t *testing.T) {
	f := &awFake{priceStatus: 503}
	e := awStart(t, f, true, true)
	e.witness(t)
	if !strings.Contains(e.stdout.String(), "x 12 at the least (price list unreadable, assumed)") {
		t.Fatalf("estimate line: %s", e.stdout.String())
	}
}

func TestAuditWitnessMissingSettingsAreThePrivateDefaults(t *testing.T) {
	f := &awFake{}
	e := awStart(t, f, true, true)
	if err := os.Remove(filepath.Join(e.runs, "a-fixture.onedroid.json")); err != nil {
		t.Fatal(err)
	}
	if code := e.witness(t); code != 0 {
		t.Fatalf("exit %d\n%s", code, e.stderr.String())
	}
	for _, c := range f.checksOf("") {
		if c.Visibility != "private" {
			t.Fatalf("%+v", c)
		}
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, c := range f.calls {
		if c.Tool == "claim_share_create" && c.Args["days"] != float64(30) {
			t.Fatalf("default share days: %v", c.Args["days"])
		}
	}
}

func TestAuditWitnessRefusesWithoutConsentOrKey(t *testing.T) {
	for _, tc := range []struct {
		name         string
		consent, key bool
		want         string
	}{{"no consent", false, true, "no consent"}, {"no key", true, false, "no claim witness key"}} {
		t.Run(tc.name, func(t *testing.T) {
			f := &awFake{}
			e := awStart(t, f, tc.consent, tc.key)
			if code := e.witness(t); code != 2 {
				t.Fatalf("exit %d, want 2", code)
			}
			if !strings.Contains(e.stderr.String(), tc.want) {
				t.Fatalf("stderr %q", e.stderr.String())
			}
			if len(f.tools()) != 0 || f.prices != 0 {
				t.Fatal("something was sent")
			}
		})
	}
}

func TestAuditWitnessRefusesAFolderThatIsNotARun(t *testing.T) {
	f := &awFake{}
	e := awStart(t, f, true, true)
	if err := os.Remove(filepath.Join(e.run, "claims.jsonl")); err != nil {
		t.Fatal(err)
	}
	if code := e.witness(t); code != 3 {
		t.Fatalf("exit %d, want 3\n%s", code, e.stderr.String())
	}
	if code := run([]string{"audit", "witness"}, strings.NewReader(""), &e.stdout, &e.stderr); code != 2 {
		t.Fatalf("no run given: exit %d", code)
	}
}

// The graders' own range form (#L<n>-L<m>, as prompts/prove.md asks) must be read: the first real run (29 Nov 2026) sent
// no judged claim because only #L<n>-<m> was.
func TestAuditWitnessReadsTheGradersRangeForms(t *testing.T) {
	for _, tc := range []struct {
		ref, file, from, to string
	}{
		{"sources/onedroid.ai-privacy.html#L80-L82", "onedroid.ai-privacy.html", "80", "82"},
		{"sources/a.md#L80-82", "a.md", "80", "82"},
		{"sources/a.md#L7", "a.md", "7", ""},
	} {
		m := reAuditSrcRef.FindStringSubmatch(tc.ref)
		if m == nil || m[1] != tc.file || m[2] != tc.from || m[3] != tc.to {
			t.Fatalf("%s: %q", tc.ref, m)
		}
	}
	if m := reAuditRepoRef.FindStringSubmatch("repo/README.md#L3-L9"); m == nil || m[1] != "README.md" || m[2] != "3" || m[3] != "9" {
		t.Fatalf("repo range: %q", m)
	}
	for _, bad := range []string{"sources/a.md#L3-LL9", "sources/a.md#3-9", "sources/a b.md#L3"} {
		if reAuditSrcRef.MatchString(bad) {
			t.Fatalf("%s was read as a ref", bad)
		}
	}
}

func TestAuditWitnessWritesIndieClaimRowsThatInternalClaimsParses(t *testing.T) {
	f := &awFake{}
	e := awStart(t, f, true, true)
	e.witness(t)
	raw := readFile(t, filepath.Join(e.run, "onedroid-claims.jsonl"))
	rows := claims.Rows(raw)
	if len(rows) != 3 {
		t.Fatalf("%d rows parsed from:\n%s", len(rows), raw)
	}
	want := []struct {
		id, text string
		line     int
		file     string
	}{
		{"C-001", "We ship every Friday.", 2, "example.com-index.html"},
		{"C-002", "Support answers within one business day. [...] Open source projects use it free of charge.", 4, "example.com-index.html"},
		{"C-003", "There is no free trial.", 3, "example.com-pricing.html"},
	}
	for i, w := range want {
		r := rows[i]
		if r.ID != w.id || r.Text != w.text || r.Kind != "quote" || r.QuoteValue() != "" {
			t.Fatalf("row %d: %+v", i, r)
		}
		var ev []map[string]any
		for _, raw := range r.Evidence {
			var m map[string]any
			json.Unmarshal(raw, &m)
			ev = append(ev, m)
		}
		if len(ev) != 1 || ev[0]["file"] != "sources/"+w.file || ev[0]["line"] != float64(w.line) {
			t.Fatalf("row %d evidence: %v", i, ev)
		}
	}
	// every row is one line and has an id and the four fields the reader takes: the block reader finds all three
	got := claims.CheckedRows(raw)
	if len(got) != 3 {
		t.Fatalf("CheckedRows found %d rows", len(got))
	}
	for _, c := range got {
		if len(c.Problems) != 0 {
			t.Fatalf("row %s is not a valid Indie row: %v", c.Claim.ID, c.Problems)
		}
	}
}
