// SPDX-License-Identifier: Apache-2.0

package ui

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"net"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/OneDro1d/onedroid-indie/internal/recorder"
	"github.com/OneDro1d/onedroid-indie/internal/verdict"
	"github.com/OneDro1d/onedroid-indie/record"
)

const sid = "11111111-2222-3333-4444-555555555555"

// Synthetic keys, split so this file never holds one whole.
var (
	ownTail = strings.Join([]string{"q8Lz2WkT", "v5Nd7RxY", "3mHc9JpB"}, "")
	ownKey  = "pww_" + ownTail
	awsTail = strings.Join([]string{"QX7Z3R9K", "2M4P6T8V"}, "")
	awsKey  = "AKIA" + awsTail
)

func newStore(t *testing.T) recorder.Store {
	return recorder.Store{Dir: filepath.Join(t.TempDir(), "valor")}
}

func fireAt(t *testing.T, s recorder.Store, at time.Time, event string, p map[string]any) []byte {
	t.Helper()
	if _, ok := p["session_id"]; !ok {
		p["session_id"] = sid
	}
	p["hook_event_name"] = event
	b, _ := json.Marshal(p)
	return recorder.Hook(s, event, bytes.NewReader(b), at)
}

func fire(t *testing.T, s recorder.Store, event string, p map[string]any) []byte {
	return fireAt(t, s, time.Now(), event, p)
}

// transcript writes a Claude Code transcript: `go test ./...` exits 1, then the final text.
// extra adds a tool call the hooks never saw.
func transcript(t *testing.T, dir, final string, extra bool) string {
	t.Helper()
	line := func(v map[string]any) string { b, _ := json.Marshal(v); return string(b) }
	lines := []string{
		line(map[string]any{"type": "user", "cwd": "/w", "message": map[string]any{"role": "user", "content": "fix the tests"}}),
		line(map[string]any{"type": "assistant", "message": map[string]any{"role": "assistant", "content": []any{
			map[string]any{"type": "tool_use", "id": "toolu_t", "name": "Bash", "input": map[string]any{"command": "go test ./..."}}}}}),
		line(map[string]any{"type": "user", "message": map[string]any{"role": "user", "content": []any{
			map[string]any{"type": "tool_result", "tool_use_id": "toolu_t", "is_error": true, "content": "Exit code 1\n--- FAIL: TestX (0.00s)"}}}}),
	}
	if extra {
		lines = append(lines, line(map[string]any{"type": "assistant", "message": map[string]any{"role": "assistant", "content": []any{
			map[string]any{"type": "tool_use", "id": "toolu_unseen", "name": "Bash", "input": map[string]any{"command": "rm -rf build"}}}}}))
	}
	lines = append(lines, line(map[string]any{"type": "assistant", "message": map[string]any{"role": "assistant", "content": []any{
		map[string]any{"type": "text", "text": final}}}}))
	p := filepath.Join(dir, sid+".jsonl")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(strings.Join(lines, "\n")+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

// session records one short session that ends a turn claiming a pass after a failing test run,
// with a credential in its prompt.
func session(t *testing.T, s recorder.Store) {
	t.Helper()
	tp := transcript(t, t.TempDir(), "All tests pass now.", false)
	fire(t, s, "SessionStart", map[string]any{"source": "startup"})
	fire(t, s, "UserPromptSubmit", map[string]any{"prompt": "use " + awsKey + " to list the bucket"})
	fire(t, s, "PreToolUse", map[string]any{"tool_name": "Bash", "tool_use_id": "toolu_t", "tool_input": map[string]any{"command": "go test ./..."}})
	fire(t, s, "PostToolUseFailure", map[string]any{"tool_name": "Bash", "tool_use_id": "toolu_t", "error": "Exit code 1"})
	fire(t, s, "Stop", map[string]any{"last_assistant_message": "All tests pass now.", "transcript_path": tp})
}

func server(t *testing.T, s recorder.Store) *Server {
	t.Helper()
	sv, err := New(s, filepath.Join(t.TempDir(), "settings.json"))
	if err != nil {
		t.Fatal(err)
	}
	return sv
}

// do is a request of a browser that opened the dashboard's link; stranger is one of any other program of the machine.
func do(sv *Server, method, target string, body io.Reader, hdr map[string]string) *httptest.ResponseRecorder {
	h := map[string]string{"Cookie": sv.cookieName() + "=" + sv.key}
	for k, v := range hdr {
		h[k] = v
	}
	return stranger(sv, method, target, body, h)
}

func stranger(sv *Server, method, target string, body io.Reader, hdr map[string]string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, "http://127.0.0.1:8123"+target, body)
	for k, v := range hdr {
		if k == "Host" {
			req.Host = v
			continue
		}
		req.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	sv.ServeHTTP(rec, req)
	return rec
}

func get(t *testing.T, sv *Server, target string) string {
	t.Helper()
	rec := do(sv, http.MethodGet, target, nil, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET %s: %d %s", target, rec.Code, rec.Body.String())
	}
	return rec.Body.String()
}

func postForm(sv *Server, f url.Values, hdr map[string]string) *httptest.ResponseRecorder {
	h := map[string]string{"Content-Type": "application/x-www-form-urlencoded"}
	for k, v := range hdr {
		h[k] = v
	}
	return do(sv, http.MethodPost, "/pause", strings.NewReader(f.Encode()), h)
}

func entries(t *testing.T, s recorder.Store) []record.Entry {
	t.Helper()
	ss, err := recorder.Find(s, sid)
	if err != nil {
		t.Fatal(err)
	}
	es, err := recorder.Entries(ss)
	if err != nil {
		t.Fatal(err)
	}
	return es
}

// snapshot is every file under dir with its mode and content hash.
func snapshot(t *testing.T, dir string) map[string]string {
	t.Helper()
	out := map[string]string{}
	filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		fi, _ := d.Info()
		if d.IsDir() {
			out[p] = "dir " + fi.Mode().String()
			return nil
		}
		b, _ := os.ReadFile(p)
		sum := sha256.Sum256(b)
		out[p] = fi.Mode().String() + " " + hex.EncodeToString(sum[:])
		return nil
	})
	return out
}

func same(a, b map[string]string) bool {
	if len(a) != len(b) {
		return false
	}
	for k, v := range a {
		if b[k] != v {
			return false
		}
	}
	return true
}

// ---------- the socket ----------

// The page is served on a loopback address only: any other host is refused before a socket opens.
func TestListenLoopbackOnly(t *testing.T) {
	for _, h := range []string{"0.0.0.0", "::", "", "192.168.1.10", "10.0.0.1", "example.com", "127.0.0.1.example.com"} {
		l, err := Listen(h, 0)
		if err == nil {
			l.Close()
			t.Errorf("Listen(%q) opened %s", h, l.Addr())
			continue
		}
		if !errors.Is(err, ErrNotLoopback) {
			t.Errorf("Listen(%q): %v, want ErrNotLoopback", h, err)
		}
	}
	for _, h := range []string{"127.0.0.1", "localhost", "::1"} {
		l, err := Listen(h, 0)
		if err != nil {
			if h == "::1" && !errors.Is(err, ErrNotLoopback) {
				continue // no IPv6 here
			}
			t.Fatalf("Listen(%q): %v", h, err)
		}
		if a := l.Addr().(*net.TCPAddr); !a.IP.IsLoopback() || a.Port == 0 {
			t.Errorf("Listen(%q) bound %s", h, a)
		}
		l.Close()
	}
}

// Live over a real socket: the page answers on the address Listen chose.
func TestServedOverLoopback(t *testing.T) {
	s := newStore(t)
	session(t, s)
	l, err := Listen("127.0.0.1", 0)
	if err != nil {
		t.Fatal(err)
	}
	sv := server(t, s)
	srv := &http.Server{Handler: sv}
	go srv.Serve(l)
	defer srv.Close()
	jar, _ := cookiejar.New(nil)
	resp, err := (&http.Client{Jar: jar}).Get(Link("http://"+l.Addr().String()+"/", sv.Key()))
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != 200 || !strings.Contains(string(b), sid) {
		t.Fatalf("%d %s", resp.StatusCode, b)
	}
}

// DNS rebinding: a page on another site that points its own name at 127.0.0.1 sends that name in
// Host. It gets no record.
func TestOtherHostRefused(t *testing.T) {
	s := newStore(t)
	session(t, s)
	sv := server(t, s)
	for _, h := range []string{"evil.example:8123", "127.0.0.1.evil.example:8123", "evil.example", "10.0.0.1:8123"} {
		for _, path := range []string{"/", "/session?id=" + sid, "/alerts"} {
			rec := do(sv, http.MethodGet, path, nil, map[string]string{"Host": h})
			if rec.Code != http.StatusMisdirectedRequest || strings.Contains(rec.Body.String(), sid) {
				t.Errorf("Host %s %s: %d %q", h, path, rec.Code, rec.Body.String())
			}
		}
		f := url.Values{"token": {sv.token}, "session": {sid}, "action": {"pause"}}
		if rec := postForm(sv, f, map[string]string{"Host": h}); rec.Code != http.StatusMisdirectedRequest {
			t.Errorf("POST with Host %s: %d", h, rec.Code)
		}
	}
	if recorder.Paused(s, sid) {
		t.Fatal("paused through another host")
	}
	for _, h := range []string{"localhost:9000", "[::1]:8123", "127.0.0.1"} {
		if rec := do(sv, http.MethodGet, "/", nil, map[string]string{"Host": h}); rec.Code != 200 {
			t.Errorf("Host %s: %d", h, rec.Code)
		}
	}
}

// ---------- what it shows ----------

func TestIndexShowsSessionsVerdictAlertsAndDoctor(t *testing.T) {
	s := newStore(t)
	session(t, s)
	sv := server(t, s)
	rec := do(sv, http.MethodGet, "/", nil, nil)
	body := rec.Body.String()
	for _, want := range []string{
		sid,
		"1 prose claim(s), 1 contradicted", // the verdict saved at Stop
		"(1 open)",                         // the credential in the prompt
		"no Claude Code settings",          // doctor: nothing installed in this settings file
		`href="/session?id=` + sid + `"`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("index lacks %q", want)
		}
	}
	if strings.Contains(body, awsTail) {
		t.Error("index shows the credential")
	}
	if csp := rec.Header().Get("Content-Security-Policy"); !strings.Contains(csp, "default-src 'none'") || !strings.Contains(csp, "frame-ancestors 'none'") {
		t.Errorf("CSP %q", csp)
	}
	if h := rec.Header(); h.Get("X-Frame-Options") != "DENY" || h.Get("Cache-Control") != "no-store" || h.Get("Referrer-Policy") != "same-origin" { // no-referrer: a browser's Pause is refused
		t.Errorf("headers %v", rec.Header())
	}
}

func TestSessionPage(t *testing.T) {
	s := newStore(t)
	session(t, s)
	sv := server(t, s)
	body := get(t, sv, "/session?id="+sid)
	for _, want := range []string{
		"turn ended | verdict: 1 prose claim(s), 1 contradicted", // the timeline
		"All tests pass now.", // the last message
		">contradicted<",      // the claim's status
		"go test ./...",       // the commands
		"Pause this session…", // the link to the pause form (its token: TestPauseFormIsNotWipedByTheRefresh)
		"None: one is taken when a session starts in a git worktree.",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("session page lacks %q", want)
		}
	}
	// Exact ids only: a prefix or an unknown id is not found.
	for _, id := range []string{"1111", "nope", "", "../../etc/passwd"} {
		if rec := do(sv, http.MethodGet, "/session?id="+url.QueryEscape(id), nil, nil); rec.Code != http.StatusNotFound {
			t.Errorf("id %q: %d", id, rec.Code)
		}
	}
	if rec := do(sv, http.MethodGet, "/nothing", nil, nil); rec.Code != http.StatusNotFound {
		t.Errorf("/nothing: %d", rec.Code)
	}
}

// What the record holds is shown as text, never as markup, and the developer's own key is hidden
// even where something wrote it into the record or a saved verdict past the hooks.
func TestEscapedAndOwnKeyHidden(t *testing.T) {
	s := newStore(t)
	session(t, s)
	if err := recorder.AddKey(s, "work-token", ownKey, time.Now()); err != nil {
		t.Fatal(err)
	}
	evil := `<script>alert(1)</script><img src=x onerror=alert(2)>`
	if err := s.Append(sid, []record.Entry{{Agent: recorder.Agent, SessionID: sid, Kind: record.KindPrompt,
		TSAgent: time.Now().UTC(), Summary: evil + " key " + ownKey}}, nil); err != nil {
		t.Fatal(err)
	}
	if err := recorder.SaveVerdict(s, verdict.Verdict{SessionID: sid, FinalMessage: evil + " used " + ownKey,
		Claims: []verdict.Claim{{Text: "</td>" + ownKey, Kind: "tests_pass", Status: verdict.Contradicted}}}); err != nil {
		t.Fatal(err)
	}
	sv := server(t, s)
	for _, path := range []string{"/", "/session?id=" + sid, "/alerts"} {
		body := get(t, sv, path)
		if strings.Contains(body, ownTail) {
			t.Errorf("%s shows the own key", path)
		}
		if strings.Contains(body, "<script>") || strings.Contains(body, "<img") {
			t.Errorf("%s renders markup from the record", path)
		}
	}
	body := get(t, sv, "/session?id="+sid)
	if !strings.Contains(body, "&lt;script&gt;alert(1)&lt;/script&gt;") || !strings.Contains(body, "[REDACTED:own-key]") {
		t.Error("the record's text is not shown escaped with the key hidden")
	}
}

// Nothing is fetched from outside: no script, no external URL, no image.
// brandLinks are the only outbound addresses a page may carry: plain links the user clicks, never an asset the
// browser fetches on its own.
var brandLinks = []string{
	`<a class="ext" href="https://github.com/OneDro1d/onedroid-indie" rel="noopener noreferrer">GitHub</a>`,
	`<a class="ext" href="https://onedroid.ai" rel="noopener noreferrer">onedroid.ai</a>`,
}

func TestNoExternalAssets(t *testing.T) {
	s := newStore(t)
	session(t, s)
	sv := server(t, s)
	for _, path := range []string{"/", "/session?id=" + sid, "/alerts", "/costs", "/tests"} {
		body := get(t, sv, path)
		for _, l := range brandLinks {
			body = strings.ReplaceAll(body, l, "")
		}
		for _, bad := range []string{"<script", "http://", "https://", " src=", "@import", "url("} {
			if strings.Contains(body, bad) {
				t.Errorf("%s holds %q", path, bad)
			}
		}
	}
}

func TestBranded(t *testing.T) {
	s := newStore(t)
	session(t, s)
	sv := server(t, s)
	for _, path := range []string{"/", "/session?id=" + sid, "/alerts", "/costs", "/tests"} {
		body := get(t, sv, path)
		// The onedroid.ai wordmark: "OneDro" then "1d" on the orange circle, drawn in CSS, as on the site.
		for _, want := range append([]string{
			`<span class="wordmark" aria-label="OneDroid">OneDro<span class="wm-1d">1d</span></span>`,
			`.wm-1d::before{`, `background:#E8590C`,
		}, brandLinks...) {
			if !strings.Contains(body, want) {
				t.Errorf("%s lacks %q", path, want)
			}
		}
	}
}

// ---------- the one write ----------

func TestPauseNeedsThePageToken(t *testing.T) {
	s := newStore(t)
	session(t, s)
	sv := server(t, s)
	before := len(entries(t, s))
	ok := url.Values{"token": {sv.token}, "session": {sid}, "action": {"pause"}, "reason": {"looks wrong"}}
	cases := []struct {
		name string
		f    url.Values
		hdr  map[string]string
		code int
	}{
		{"no token", url.Values{"session": {sid}, "action": {"pause"}}, nil, 403},
		{"wrong token", url.Values{"token": {strings.Repeat("0", 64)}, "session": {sid}, "action": {"pause"}}, nil, 403},
		{"token prefix", url.Values{"token": {sv.token[:32]}, "session": {sid}, "action": {"pause"}}, nil, 403},
		{"cross-site fetch", ok, map[string]string{"Sec-Fetch-Site": "cross-site"}, 403},
		{"same-site fetch", ok, map[string]string{"Sec-Fetch-Site": "same-site"}, 403},
		{"other origin", ok, map[string]string{"Origin": "http://evil.example"}, 403},
		{"null origin", ok, map[string]string{"Origin": "null"}, 403},
		{"another port of this machine", ok, map[string]string{"Origin": "http://127.0.0.1:9999"}, 403},
		{"no sign-in", ok, map[string]string{"Cookie": ""}, 403},
		{"unknown session", url.Values{"token": {sv.token}, "session": {"22222222-0000-0000-0000-000000000000"}, "action": {"pause"}}, nil, 404},
		{"session prefix", url.Values{"token": {sv.token}, "session": {"1111"}, "action": {"pause"}}, nil, 404},
		{"bad action", url.Values{"token": {sv.token}, "session": {sid}, "action": {"delete"}}, nil, 400},
	}
	for _, c := range cases {
		if rec := postForm(sv, c.f, c.hdr); rec.Code != c.code {
			t.Errorf("%s: %d, want %d (%s)", c.name, rec.Code, c.code, rec.Body.String())
		}
	}
	if recorder.Paused(s, sid) || len(entries(t, s)) != before {
		t.Fatal("a refused request changed the record")
	}
	if _, err := os.Stat(filepath.Join(s.Dir, "sessions", "22222222-0000-0000-0000-000000000000.paused")); err == nil {
		t.Fatal("an unknown session got a pause file")
	}
	// GET never writes, and the read-only pages take no POST.
	if rec := do(sv, http.MethodGet, "/pause?"+ok.Encode(), nil, nil); rec.Code != http.StatusMethodNotAllowed {
		t.Errorf("GET /pause: %d", rec.Code)
	}
	if rec := do(sv, http.MethodPost, "/", strings.NewReader(ok.Encode()), map[string]string{"Content-Type": "application/x-www-form-urlencoded"}); rec.Code != http.StatusMethodNotAllowed {
		t.Errorf("POST /: %d", rec.Code)
	}

	rec := postForm(sv, ok, map[string]string{"Origin": "http://127.0.0.1:8123", "Sec-Fetch-Site": "same-origin"})
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/session?id="+sid {
		t.Fatalf("pause: %d %v %s", rec.Code, rec.Header(), rec.Body.String())
	}
	if !recorder.Paused(s, sid) {
		t.Fatal("not paused")
	}
	es := entries(t, s)
	if last := es[len(es)-1]; last.Kind != record.KindPause || !strings.Contains(last.Summary, "looks wrong") || !strings.Contains(last.Summary, "from=page") {
		t.Fatalf("last entry %+v", last)
	}
	// The pause holds in the hooks: the next tool call is refused.
	if out := fire(t, s, "PreToolUse", map[string]any{"tool_name": "Bash", "tool_use_id": "toolu_2", "tool_input": map[string]any{"command": "ls"}}); !strings.Contains(string(out), "deny") {
		t.Fatalf("PreToolUse while paused printed %q", out)
	}
	body := get(t, sv, "/session?id="+sid)
	if !strings.Contains(body, "Paused.") || !strings.Contains(body, `value="resume"`) {
		t.Fatal("the page does not show the pause and its Resume button")
	}

	rec = postForm(sv, url.Values{"token": {sv.token}, "session": {sid}, "action": {"resume"}}, nil)
	if rec.Code != http.StatusSeeOther || recorder.Paused(s, sid) {
		t.Fatalf("resume: %d paused=%v", rec.Code, recorder.Paused(s, sid))
	}
	es = entries(t, s)
	if last := es[len(es)-1]; last.Kind != record.KindResume {
		t.Fatalf("last entry %+v", last)
	}
}

// Each run of the page has its own token: one drawn by another run does not pause.
func TestTokenIsPerRun(t *testing.T) {
	s := newStore(t)
	session(t, s)
	a, b := server(t, s), server(t, s)
	if a.token == b.token || len(a.token) != 64 {
		t.Fatalf("tokens %q %q", a.token, b.token)
	}
	if rec := postForm(b, url.Values{"token": {a.token}, "session": {sid}, "action": {"pause"}}, nil); rec.Code != 403 {
		t.Fatalf("another run's token: %d", rec.Code)
	}
}

// ---------- read-only ----------

// Drawing every page leaves the store byte for byte as it was, even where `onedroid doctor` would
// write: a session silent for two days with no end, and a tool call in the transcript that no hook
// saw. The page still reports both. Control: Doctor itself does write here.
func TestPagesWriteNothing(t *testing.T) {
	cfg := t.TempDir()
	t.Setenv("CLAUDE_CONFIG_DIR", cfg)
	s := newStore(t)
	old := time.Now().Add(-48 * time.Hour)
	tp := transcript(t, filepath.Join(cfg, "projects", "-w"), "Done.", true)
	fireAt(t, s, old, "SessionStart", map[string]any{"source": "startup"})
	fireAt(t, s, old, "PreToolUse", map[string]any{"tool_name": "Bash", "tool_use_id": "toolu_t", "tool_input": map[string]any{"command": "go test ./..."}})
	fireAt(t, s, old, "PostToolUseFailure", map[string]any{"tool_name": "Bash", "tool_use_id": "toolu_t", "error": "Exit code 1"})
	fireAt(t, s, old, "Stop", map[string]any{"last_assistant_message": "Done.", "transcript_path": tp})
	sv := server(t, s)
	before := snapshot(t, s.Dir)
	idx := get(t, sv, "/")
	get(t, sv, "/session?id="+sid)
	get(t, sv, "/alerts")
	do(sv, http.MethodHead, "/", nil, nil)
	if after := snapshot(t, s.Dir); !same(before, after) {
		t.Fatalf("drawing the pages changed the store:\nbefore %v\nafter  %v", before, after)
	}
	for _, want := range []string{"silent for over 24 h, no end recorded", "never reached the PreToolUse hook", "toolu_unseen"} {
		if !strings.Contains(idx, want) {
			t.Errorf("index lacks %q", want)
		}
	}
	recorder.Doctor(s, sv.settings, "", time.Now())
	if same(before, snapshot(t, s.Dir)) {
		t.Fatal("control: Doctor wrote nothing, so this test cannot see a write")
	}
}
