// SPDX-License-Identifier: Apache-2.0

package plane

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/OneDro1d/onedroid-indie/internal/egress"
	"github.com/OneDro1d/onedroid-indie/internal/recorder"
	"github.com/OneDro1d/onedroid-indie/record"
)

const (
	goodCode = "odenr_good"
	cred     = "odent_secret-credential"
)

// fakePlane answers /agent-record/v1/ as the plane's edge does: idempotent on batch_id and (session_id, sequence). next holds forced answers for
// POST batches, used once each, in order.
type fakePlane struct {
	t      *testing.T
	mu     sync.Mutex
	srv    *httptest.Server
	stored map[string]bool // session|sequence
	ids    []string        // every batch id received, in order
	bodies map[string][]byte
	sizes  []int // entries per batch received
	usage  []record.UsageRow
	beats  []record.Heartbeat
	auths  []string // Authorization header of every request
	enrols []map[string]any
	paths  []string
	next   []int // forced status for the next POST batches
	// onBatch runs when a batch arrives, before the answer.
	onBatch func()
	// echoKey: the enrol answer carries back the public_key it was sent, as a plane that binds the key does; echoOther
	// answers another key instead.
	echoKey, echoOther bool
}

func newFake(t *testing.T) *fakePlane {
	f := &fakePlane{t: t, stored: map[string]bool{}, bodies: map[string][]byte{}}
	f.srv = httptest.NewServer(http.HandlerFunc(f.serve))
	t.Cleanup(f.srv.Close)
	return f
}

func (f *fakePlane) reply(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	json.NewEncoder(w).Encode(v)
}

func (f *fakePlane) serve(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	body, _ := io.ReadAll(r.Body)
	f.auths = append(f.auths, r.Header.Get("Authorization"))
	f.paths = append(f.paths, r.Method+" "+r.URL.Path)
	switch r.URL.Path {
	case "/agent-record/v1/enrol":
		var req map[string]any
		json.Unmarshal(body, &req)
		f.enrols = append(f.enrols, req)
		switch req["code"] {
		case goodCode:
			ans := map[string]any{"credential": cred, "org_id": "org-1", "team_id": "team-1", "environment_id": "env-1",
				"user_id": "user-1", "machine_id": req["machine_id"], "notice": "recorded by Example Org", "recording_enabled": true, "full_capture_enabled": false}
			switch {
			case f.echoOther:
				ans["public_key"] = "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIOther"
			case f.echoKey:
				ans["public_key"] = req["public_key"]
			}
			f.reply(w, 200, ans)
		case "odenr_taken":
			f.reply(w, 409, map[string]string{"error": "machine enrolled to another member; revoke that credential first"})
		default:
			f.reply(w, 403, map[string]string{"error": "enrol code refused"})
		}
	case "/agent-record/v1/batches":
		if r.Header.Get("Authorization") != "Bearer "+cred {
			f.reply(w, 401, map[string]string{"error": "unauthorized"})
			return
		}
		var b record.Batch
		if err := json.Unmarshal(body, &b); err != nil || record.ValidateBatch(b) != nil {
			f.t.Errorf("the kit sent a batch the wire refuses: %v %v", err, record.ValidateBatch(b))
			f.reply(w, 400, map[string]string{"error": "malformed batch"})
			return
		}
		f.ids = append(f.ids, b.BatchID)
		f.sizes = append(f.sizes, len(b.Entries))
		f.usage = append(f.usage, b.Usage...)
		f.beats = append(f.beats, b.Heartbeat)
		if prev, ok := f.bodies[b.BatchID]; ok && !bytes.Equal(prev, body) {
			f.t.Errorf("batch %s re-sent with other bytes", b.BatchID)
		}
		f.bodies[b.BatchID] = body
		if f.onBatch != nil {
			f.onBatch()
		}
		if len(f.next) > 0 {
			code := f.next[0]
			f.next = f.next[1:]
			switch code {
			case 400:
				f.reply(w, 400, map[string]any{"error": "conflict", "code": "conflict"})
			case 409:
				f.reply(w, 409, map[string]any{"error": "upload these chunks first", "missing": []string{strings.Repeat("a", 64)}})
			default:
				f.reply(w, code, map[string]string{"error": "forced"})
			}
			return
		}
		stored, dup := 0, 0
		for _, e := range b.Entries {
			k := fmt.Sprintf("%s|%d", e.SessionID, e.Sequence)
			if f.stored[k] {
				dup++
			} else {
				f.stored[k] = true
				stored++
			}
		}
		f.reply(w, 202, map[string]any{"accepted": len(b.Entries), "stored": stored, "duplicates": dup, "batch_id": b.BatchID, "gaps": []any{}})
	default:
		f.reply(w, 404, map[string]string{"error": "no such route"})
	}
}

func (f *fakePlane) storedCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.stored)
}

// rec appends n entries to a session the way the recorder does; every other one carries a
// hash-only manifest.
func rec(t *testing.T, home, session string, n int) {
	t.Helper()
	var es []record.Entry
	var ms []record.Manifest
	no := false
	for i := 0; i < n; i++ {
		e := record.Entry{Agent: "claude-code", SessionID: session, Kind: record.KindToolCall, ToolName: "Bash",
			Summary: "ran a command", TSAgent: time.Now().Add(-time.Hour)}
		if i%2 == 0 {
			ref := fmt.Sprintf("00000000-0000-4000-8000-%012d", time.Now().UnixNano()%1e12+int64(i))
			e.EvidenceRef = ref
			ms = append(ms, record.Manifest{EvidenceRef: ref, Kind: record.EvidenceToolInput, TotalSize: 10,
				SHA256Whole: strings.Repeat("b", 64), Chunks: []string{}, Stored: &no})
		}
		es = append(es, e)
	}
	if err := (recorder.Store{Dir: home}).Append(session, es, ms); err != nil {
		t.Fatal(err)
	}
}

func opts(f *fakePlane) Options {
	return Options{Version: "0.1.0-dev test", Platform: "linux/amd64", MachineID: "valor-test-machine", Cmd: "test"}
}

// ---------- connect ----------

func TestConnect(t *testing.T) {
	f := newFake(t)
	home := t.TempDir()
	rec(t, home, "s-before", 3)
	o := opts(f)
	c, err := Connect(home, f.srv.URL, goodCode, o)
	if err != nil {
		t.Fatal(err)
	}
	if c.OrgID != "org-1" || c.TeamID != "team-1" || c.EnvironmentID != "env-1" || c.UserID != "user-1" || c.MachineID != "valor-test-machine" || c.Notice == "" {
		t.Errorf("connection = %+v", c)
	}
	// The enrol request: the code in the body, never an Authorization header.
	if len(f.enrols) != 1 || f.enrols[0]["mode"] != "code" || f.enrols[0]["machine_id"] != "valor-test-machine" ||
		f.enrols[0]["recorder_version"] != "0.1.0-dev test" || f.enrols[0]["platform"] != "linux/amd64" {
		t.Errorf("enrol body = %v", f.enrols)
	}
	if f.auths[0] != "" {
		t.Errorf("enrol sent an Authorization header")
	}
	// The credential is kept 0600, and only there.
	p := filepath.Join(Dir(home), "credential")
	st, err := os.Stat(p)
	if err != nil || st.Mode().Perm() != 0o600 {
		t.Fatalf("credential file: %v %v", st, err)
	}
	walkNoSecret(t, home, cred, p)
	if got, ok, err := Load(home); err != nil || !ok || got.URL != f.srv.URL {
		t.Errorf("Load = %+v %v %v", got, ok, err)
	}
	// Every connection is in the egress log, with the plane's host and no credential.
	conns, err := egress.Read(home)
	if err != nil || len(conns) != 1 || conns[0].Path != "/agent-record/v1/enrol" || conns[0].Via != "https" || conns[0].Cmd != "test" {
		t.Errorf("egress = %+v %v", conns, err)
	}
}

func walkNoSecret(t *testing.T, home, secret, except string) {
	t.Helper()
	filepath.Walk(home, func(p string, info os.FileInfo, err error) error {
		if err != nil || info.IsDir() || p == except {
			return nil
		}
		if b, _ := os.ReadFile(p); bytes.Contains(b, []byte(secret)) {
			t.Errorf("%s holds the credential", p)
		}
		return nil
	})
}

func TestConnectRefusals(t *testing.T) {
	f := newFake(t)
	for _, c := range []struct {
		code string
		want error
	}{{"odenr_wrong", ErrCodeRefused}, {"odenr_taken", ErrMachineTaken}} {
		home := t.TempDir()
		if _, err := Connect(home, f.srv.URL, c.code, opts(f)); !errors.Is(err, c.want) {
			t.Errorf("%s: err = %v", c.code, err)
		}
		if _, ok, _ := Load(home); ok {
			t.Errorf("%s: connected after a refusal", c.code)
		}
	}
	// No plain http to another machine: the credential would cross the network in clear.
	if _, err := Connect(t.TempDir(), "http://plane.example.com", goodCode, opts(f)); !errors.Is(err, ErrBadURL) {
		t.Errorf("plain http to a remote host: %v", err)
	}
	for _, u := range []string{"ftp://x", "https://", "https://user:pw@plane.example.com", "https://plane.example.com/?q=1"} {
		if _, err := Connect(t.TempDir(), u, goodCode, opts(f)); !errors.Is(err, ErrBadURL) {
			t.Errorf("%s: %v", u, err)
		}
	}
	// A plane that is down: nothing kept.
	home := t.TempDir()
	if _, err := Connect(home, "http://127.0.0.1:1", goodCode, opts(f)); !errors.Is(err, ErrUnavailable) {
		t.Errorf("down: %v", err)
	}
	if _, ok, _ := Load(home); ok {
		t.Error("connected to a plane that never answered")
	}
}

// A redirect is never followed: the credential goes to the connected plane only.
func TestNoRedirect(t *testing.T) {
	other := newFake(t)
	redir := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, other.srv.URL+r.URL.Path, http.StatusTemporaryRedirect)
	}))
	defer redir.Close()
	if _, err := Connect(t.TempDir(), redir.URL, goodCode, opts(other)); err == nil {
		t.Error("followed a redirect")
	}
	if len(other.paths) != 0 {
		t.Errorf("the other host got %v", other.paths)
	}
}

// ---------- sync ----------

// Off unless connected: no connection at all.
func TestSyncNotConnected(t *testing.T) {
	home := t.TempDir()
	rec(t, home, "s1", 2)
	if _, err := Sync(home, Options{Cmd: "sync"}); !errors.Is(err, ErrNotConnected) {
		t.Errorf("err = %v", err)
	}
	if conns, _ := egress.Read(home); len(conns) != 0 {
		t.Errorf("a connection while not connected: %+v", conns)
	}
	if Due(home, time.Now()) {
		t.Error("due while not connected")
	}
}

func TestSyncDeliversAndHeartbeats(t *testing.T) {
	f := newFake(t)
	home := t.TempDir()
	rec(t, home, "s-old", 3) // before connect: not sent without --history
	if _, err := Connect(home, f.srv.URL, goodCode, opts(f)); err != nil {
		t.Fatal(err)
	}
	rec(t, home, "s-old", 2) // the same session after connect: sequences 3 and 4
	rec(t, home, "s-new", 4)
	r, err := Sync(home, opts(f))
	if err != nil {
		t.Fatal(err)
	}
	if r.Sent != 6 || r.Stored != 6 || r.Batches != 1 || r.Heartbeat {
		t.Errorf("first sync = %+v", r)
	}
	if !f.stored["s-old|3"] || !f.stored["s-old|4"] || f.stored["s-old|0"] {
		t.Errorf("stored = %v", f.stored)
	}
	// The bearer is the credential on every call after enrol.
	for _, a := range f.auths[1:] {
		if a != "Bearer "+cred {
			t.Errorf("Authorization = %q", a)
		}
	}
	// Nothing new: a heartbeat, an empty batch with a FRESH id every time (review rule E2).
	r1, err := Sync(home, opts(f))
	if err != nil || !r1.Heartbeat || r1.Sent != 0 {
		t.Fatalf("second sync = %+v %v", r1, err)
	}
	if _, err := Sync(home, opts(f)); err != nil {
		t.Fatal(err)
	}
	n := len(f.ids)
	if n != 3 || f.ids[1] == f.ids[2] || f.sizes[1] != 0 || f.sizes[2] != 0 {
		t.Errorf("heartbeats: ids %v sizes %v", f.ids, f.sizes)
	}
	if f.beats[1].RecorderVersion != "0.1.0-dev test" || f.beats[1].SpoolBacklog != 0 {
		t.Errorf("heartbeat = %+v", f.beats[1])
	}
	st, err := ReadStatus(home, time.Now())
	if err != nil || st.Backlog != 0 || st.LastDelivered.IsZero() || st.Pending != "" {
		t.Errorf("status = %+v %v", st, err)
	}
	walkNoSecret(t, home, cred, filepath.Join(Dir(home), "credential"))
}

func TestConnectHistory(t *testing.T) {
	f := newFake(t)
	home := t.TempDir()
	rec(t, home, "s-old", 3)
	o := opts(f)
	o.History = true
	if _, err := Connect(home, f.srv.URL, goodCode, o); err != nil {
		t.Fatal(err)
	}
	if r, err := Sync(home, opts(f)); err != nil || r.Sent != 3 {
		t.Errorf("--history sync = %+v %v", r, err)
	}
}

// What the checkpoints keep of private files stays here: a sync sends nothing of it, neither the content nor the names.
func TestSyncSendsNothingOfTheCheckpoints(t *testing.T) {
	f := newFake(t)
	home := t.TempDir()
	rec(t, home, "s1", 3)
	for name, text := range map[string]string{
		"checkpoint-files/ab/ab" + strings.Repeat("0", 62): "kept-content",
		"checkpoint-files/cd/cd" + strings.Repeat("0", 62): `{"files":[{"path":"kept-name","perm":384}]}`,
		"checkpoint-files/sessions/s1.jsonl":               "kept-lookalike",
		"checkpoints.jsonl":                                `{"session_id":"s1","worktree":"/kept-worktree","private_list":"cd"}` + "\n",
	} {
		p := filepath.Join(home, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	o := opts(f)
	o.History = true
	if _, err := Connect(home, f.srv.URL, goodCode, o); err != nil {
		t.Fatal(err)
	}
	if r, err := Sync(home, opts(f)); err != nil || r.Sent != 3 {
		t.Fatalf("sync = %+v %v", r, err)
	}
	for id, body := range f.bodies {
		if bytes.Contains(body, []byte("kept-")) {
			t.Errorf("batch %s holds something of the checkpoints: %s", id, body)
		}
	}
	for _, p := range f.paths {
		if p != "POST /agent-record/v1/enrol" && p != "POST /agent-record/v1/batches" {
			t.Errorf("the plane also got %s", p)
		}
	}
}

// Retries of a real batch reuse its id and its bytes; the backlog is reported meanwhile.
func TestSyncRetryKeepsBatchID(t *testing.T) {
	f := newFake(t)
	home := t.TempDir()
	Connect(home, f.srv.URL, goodCode, opts(f))
	rec(t, home, "s1", 5)
	f.next = []int{503}
	r, err := Sync(home, opts(f))
	if !errors.Is(err, ErrUnavailable) || r.Stored != 0 {
		t.Fatalf("503: %+v %v", r, err)
	}
	st, _ := ReadStatus(home, time.Now())
	if st.Pending == "" || st.Backlog != 5 || st.OldestUndelivered < 59*time.Minute || st.Attempts != 1 || st.NextAttempt.IsZero() {
		t.Errorf("status after 503 = %+v", st)
	}
	if Due(home, time.Now()) {
		t.Error("due again at once after a failure: no backoff")
	}
	if !Due(home, time.Now().Add(2*time.Hour)) {
		t.Error("never due again")
	}
	rec(t, home, "s1", 2) // new entries while a batch is pending go in a later batch
	r, err = Sync(home, opts(f))
	if err != nil || r.Stored != 7 || r.Batches != 2 {
		t.Fatalf("retry = %+v %v", r, err)
	}
	if f.ids[0] != f.ids[1] || f.ids[2] == f.ids[1] {
		t.Errorf("ids = %v", f.ids)
	}
	if f.sizes[0] != 5 || f.sizes[1] != 5 || f.sizes[2] != 2 {
		t.Errorf("sizes = %v", f.sizes)
	}
	st, _ = ReadStatus(home, time.Now())
	if st.Pending != "" || st.Attempts != 0 || st.LastError != "" {
		t.Errorf("status after the retry = %+v", st)
	}
}

// A crash after the plane stored a batch but before the kit noted it: the resend is all duplicates.
func TestSyncAtLeastOnce(t *testing.T) {
	f := newFake(t)
	home := t.TempDir()
	Connect(home, f.srv.URL, goodCode, opts(f))
	rec(t, home, "s1", 3)
	pending := filepath.Join(Dir(home), "pending.json")
	cursors := filepath.Join(Dir(home), "cursors.json")
	before, _ := os.ReadFile(cursors)
	var snap []byte
	f.onBatch = func() { snap, _ = os.ReadFile(pending) }
	if _, err := Sync(home, opts(f)); err != nil {
		t.Fatal(err)
	}
	f.onBatch = nil
	if len(snap) == 0 {
		t.Fatal("no batch was pending while it was sent: a crash would lose it")
	}
	// Put the kit back as it was before the 202 was noted: the batch pending, the cursor not moved.
	os.WriteFile(pending, snap, 0o600)
	os.WriteFile(cursors, before, 0o600)
	r, err := Sync(home, opts(f))
	if err != nil || r.Duplicates != 3 || r.Stored != 0 {
		t.Errorf("resend = %+v %v", r, err)
	}
	if f.storedCount() != 3 {
		t.Errorf("stored %d", f.storedCount())
	}
}

// 401: the credential is revoked or its member disabled. Delivery stops, the batch stays, and the
// automatic sync does not try again until `onedroid connect` is run again.
func TestSyncCredentialRefused(t *testing.T) {
	f := newFake(t)
	home := t.TempDir()
	Connect(home, f.srv.URL, goodCode, opts(f))
	rec(t, home, "s1", 2)
	os.WriteFile(filepath.Join(Dir(home), "credential"), []byte("odent_revoked\n"), 0o600)
	_, err := Sync(home, opts(f))
	if !errors.Is(err, ErrCredentialRefused) {
		t.Fatalf("err = %v", err)
	}
	st, _ := ReadStatus(home, time.Now())
	if st.Pending == "" || !st.CredentialRefused {
		t.Errorf("status = %+v", st)
	}
	if Due(home, time.Now().Add(24*time.Hour)) {
		t.Error("the automatic sync keeps knocking with a refused credential")
	}
	// Reconnecting clears it, and the pending batch goes.
	if _, err := Connect(home, f.srv.URL, goodCode, opts(f)); err != nil {
		t.Fatal(err)
	}
	if r, err := Sync(home, opts(f)); err != nil || r.Stored != 2 {
		t.Errorf("after reconnect = %+v %v", r, err)
	}
}

// 400 (the wire's rules or a conflict) and 409 missing chunks: sending the same bytes again cannot
// succeed, so the batch is set aside, said in the status, and delivery goes on.
func TestSyncRefusedBatchSetAside(t *testing.T) {
	for _, code := range []int{400, 409, 413} {
		t.Run(fmt.Sprint(code), func(t *testing.T) {
			f := newFake(t)
			home := t.TempDir()
			Connect(home, f.srv.URL, goodCode, opts(f))
			rec(t, home, "s1", 2)
			f.next = []int{code}
			r, err := Sync(home, opts(f))
			if err != nil || len(r.Refused) != 1 {
				t.Fatalf("%+v %v", r, err)
			}
			st, _ := ReadStatus(home, time.Now())
			if st.Pending != "" || len(st.Refused) != 1 || st.Refused[0].Status != code || st.Backlog != 0 {
				t.Errorf("status = %+v", st)
			}
			if _, err := os.Stat(filepath.Join(Dir(home), "refused", r.Refused[0]+".json")); err != nil {
				t.Errorf("refused batch not kept: %v", err)
			}
			rec(t, home, "s1", 1)
			if r, err := Sync(home, opts(f)); err != nil || r.Stored != 1 {
				t.Errorf("delivery stopped after a refusal: %+v %v", r, err)
			}
		})
	}
}

// Only whole lines are sent: a line still being written waits for the next sync.
func TestSyncWholeLinesOnly(t *testing.T) {
	f := newFake(t)
	home := t.TempDir()
	Connect(home, f.srv.URL, goodCode, opts(f))
	rec(t, home, "s1", 2)
	p := filepath.Join(home, "sessions", "s1.jsonl")
	fh, _ := os.OpenFile(p, os.O_APPEND|os.O_WRONLY, 0o600)
	fh.WriteString(`{"agent":"claude-code","session_id":"s1","kind":"prompt","summ`)
	if r, err := Sync(home, opts(f)); err != nil || r.Sent != 2 || r.Skipped != 0 {
		t.Errorf("sync = %+v %v", r, err)
	}
	if st, _ := ReadStatus(home, time.Now()); st.Backlog != 0 {
		t.Errorf("a half line counted as backlog: %+v", st)
	}
	// The writer finishes the line: the next sync sends exactly that entry.
	fh.WriteString(`ary":"hello","sequence":2,"ts_agent":"2026-11-11T00:00:00Z"}` + "\n")
	fh.Close()
	if r, err := Sync(home, opts(f)); err != nil || r.Sent != 1 || r.Skipped != 0 || !f.stored["s1|2"] {
		t.Errorf("the finished line: %+v %v", r, err)
	}
}

// A batch holds at most 500 entries (the wire's limit): more go in several batches.
func TestSyncSplitsBatches(t *testing.T) {
	f := newFake(t)
	home := t.TempDir()
	Connect(home, f.srv.URL, goodCode, opts(f))
	rec(t, home, "s1", 1203)
	r, err := Sync(home, opts(f))
	if err != nil || r.Stored != 1203 || r.Batches != 3 {
		t.Errorf("sync = %+v %v", r, err)
	}
	for _, n := range f.sizes {
		if n > record.MaxEntriesPerBatch {
			t.Errorf("a batch of %d", n)
		}
	}
}

// An entry the wire would refuse is never sent; it is set aside locally and counted.
func TestSyncSkipsInvalidEntry(t *testing.T) {
	f := newFake(t)
	home := t.TempDir()
	Connect(home, f.srv.URL, goodCode, opts(f))
	rec(t, home, "s1", 1)
	p := filepath.Join(home, "sessions", "s1.jsonl")
	fh, _ := os.OpenFile(p, os.O_APPEND|os.O_WRONLY, 0o600)
	fh.WriteString(`{"agent":"claude-code","session_id":"s1","kind":"no-such-kind","summary":"x","sequence":1,"ts_agent":"2026-11-11T00:00:00Z"}` + "\n")
	fh.WriteString("not json\n")
	fh.Close()
	rec(t, home, "s1", 1) // sequence 1 again from the recorder's .seq: fine for the test, a different key
	r, err := Sync(home, opts(f))
	if err != nil || r.Skipped != 2 {
		t.Errorf("sync = %+v %v", r, err)
	}
	if st, _ := ReadStatus(home, time.Now()); st.Skipped != 2 {
		t.Errorf("status = %+v", st)
	}
}

func TestDisconnect(t *testing.T) {
	f := newFake(t)
	home := t.TempDir()
	Connect(home, f.srv.URL, goodCode, opts(f))
	if err := Disconnect(home); err != nil {
		t.Fatal(err)
	}
	if _, ok, _ := Load(home); ok {
		t.Error("still connected")
	}
	if _, err := os.Stat(filepath.Join(Dir(home), "credential")); !os.IsNotExist(err) {
		t.Error("credential left behind")
	}
	if _, err := Sync(home, opts(f)); !errors.Is(err, ErrNotConnected) {
		t.Errorf("sync after disconnect: %v", err)
	}
}

// Two syncs at once (two hooks): one sends, the other finds the lock and leaves.
func TestSyncLocked(t *testing.T) {
	f := newFake(t)
	home := t.TempDir()
	Connect(home, f.srv.URL, goodCode, opts(f))
	unlock, err := lockSync(home)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Sync(home, opts(f)); !errors.Is(err, ErrBusy) {
		t.Errorf("err = %v", err)
	}
	unlock()
	if _, err := Sync(home, opts(f)); err != nil {
		t.Error(err)
	}
}
