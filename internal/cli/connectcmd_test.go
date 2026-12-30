// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/OneDro1d/onedroid-indie/internal/egress"
	"github.com/OneDro1d/onedroid-indie/internal/plane"
	"github.com/OneDro1d/onedroid-indie/internal/recorder"
	"github.com/OneDro1d/onedroid-indie/record"
)

const testCred = "odent_cli-secret-credential"

// cliPlane is a minimal plane edge: enrol with "odenr_ok", batches with the credential.
type cliPlane struct {
	mu      sync.Mutex
	entries int
	batches int
	slow    time.Duration // how late a counted batch is answered
	srv     *httptest.Server
}

func newCLIPlane(t *testing.T) *cliPlane {
	p := &cliPlane{}
	p.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/agent-record/v1/enrol":
			var req map[string]string
			json.Unmarshal(body, &req)
			if req["code"] != "odenr_ok" {
				w.WriteHeader(403)
				w.Write([]byte(`{"error":"enrol code refused"}`))
				return
			}
			json.NewEncoder(w).Encode(map[string]any{"credential": testCred, "org_id": "org-7", "team_id": "team-7",
				"environment_id": "env-7", "user_id": "user-7", "machine_id": req["machine_id"], "notice": "Recorded by Example Org."})
		case "/agent-record/v1/batches":
			if r.Header.Get("Authorization") != "Bearer "+testCred {
				w.WriteHeader(401)
				return
			}
			var b record.Batch
			json.Unmarshal(body, &b)
			p.mu.Lock()
			p.batches++
			p.entries += len(b.Entries)
			p.mu.Unlock()
			time.Sleep(p.slow)
			w.WriteHeader(202)
			json.NewEncoder(w).Encode(map[string]any{"accepted": len(b.Entries), "stored": len(b.Entries), "duplicates": 0, "batch_id": b.BatchID})
		default:
			w.WriteHeader(404)
		}
	}))
	t.Cleanup(p.srv.Close)
	return p
}

func (p *cliPlane) counts() (int, int) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.batches, p.entries
}

// The enrol code given as "-" is read from stdin, so it is never in the process's arguments, which other processes
// can read.
func TestConnectReadsTheCodeFromStdin(t *testing.T) {
	t.Setenv("VALOR_HOME", filepath.Join(t.TempDir(), "valor"))
	p := newCLIPlane(t)
	var o, e bytes.Buffer
	if code := run([]string{"connect", p.srv.URL, "-"}, strings.NewReader(""), &o, &e); code != 2 || !strings.Contains(e.String(), "no enrol code on stdin") {
		t.Errorf("empty stdin: %d %q", code, e.String())
	}
	o.Reset()
	e.Reset()
	if code := run([]string{"connect", p.srv.URL, "-"}, strings.NewReader("odenr_ok\n"), &o, &e); code != 0 || !strings.Contains(o.String(), "env-7") {
		t.Fatalf("code from stdin: %d %q %q", code, o.String(), e.String())
	}
	if strings.Contains(o.String()+e.String(), "odenr_ok") || strings.Contains(o.String()+e.String(), testCred) {
		t.Error("connect printed the enrol code or the credential")
	}
}

func TestConnectCommands(t *testing.T) {
	home := filepath.Join(t.TempDir(), "valor")
	t.Setenv("VALOR_HOME", home)
	p := newCLIPlane(t)

	code, out, _ := call("connect")
	if code != 1 || !strings.Contains(out, "Not connected") {
		t.Errorf("status, not connected: %d %q", code, out)
	}
	code, _, errs := call("connect", p.srv.URL, "odenr_wrong")
	if code != 1 || !strings.Contains(errs, "ask for a new one") {
		t.Errorf("wrong code: %d %q", code, errs)
	}
	code, out, errs = call("connect", p.srv.URL, "odenr_ok")
	if code != 0 || !strings.Contains(out, "env-7") || !strings.Contains(out, "Recorded by Example Org.") || !strings.Contains(out, "from now on") {
		t.Fatalf("connect: %d %q %q", code, out, errs)
	}
	if strings.Contains(out+errs, testCred) {
		t.Error("connect printed the credential")
	}
	code, out, _ = call("connect")
	if code != 0 || !strings.Contains(out, p.srv.URL) || !strings.Contains(out, "env-7") || !strings.Contains(out, "Not delivered yet: 0") {
		t.Errorf("status: %d %q", code, out)
	}
	code, out, errs = call("sync")
	if code != 0 || !strings.Contains(out, "heartbeat") {
		t.Errorf("sync: %d %q %q", code, out, errs)
	}
	code, out, _ = call("connect", "--json")
	var st map[string]any
	if code != 0 || json.Unmarshal([]byte(out), &st) != nil || st["environment_id"] != "env-7" || strings.Contains(out, testCred) {
		t.Errorf("status --json: %d %q", code, out)
	}
	code, out, _ = call("disconnect")
	if code != 0 || !strings.Contains(out, "revoked on the plane") {
		t.Errorf("disconnect: %d %q", code, out)
	}
	if cs, err := recorder.Changes(store()); err != nil || len(cs) != 2 || !strings.HasPrefix(cs[0].What, "connected to http") || !strings.HasPrefix(cs[1].What, "disconnected from http") || !cs[1].Loosens {
		t.Errorf("the log of changes: %+v %v", cs, err)
	}
	before, _ := egress.Read(home)
	code, _, errs = call("sync")
	if code != 1 || !strings.Contains(errs, "not connected") {
		t.Errorf("sync after disconnect: %d %q", code, errs)
	}
	if after, _ := egress.Read(home); len(after) != len(before) {
		t.Error("a connection after disconnect")
	}
	// The egress listing names the plane's connections.
	if _, out, _ := call("egress"); !strings.Contains(out, "/agent-record/v1/enrol") {
		t.Errorf("egress: %q", out)
	}
}

// After a Claude Code turn (the Stop hook), a connected kit syncs in the background; the hook
// itself prints nothing. Not connected, the hook opens no connection.
func TestAutoSyncAfterTurn(t *testing.T) {
	home := filepath.Join(t.TempDir(), "valor")
	t.Setenv("VALOR_HOME", home)
	t.Setenv("CLAUDE_CONFIG_DIR", t.TempDir())
	p := newCLIPlane(t)
	p.slow = 350 * time.Millisecond // a sync outlives the count of its batch, as on a slow machine
	hook := func(event, payload string) string {
		t.Helper()
		cmd := exec.Command(valorBin, "hook", "claude", event)
		cmd.Stdin = strings.NewReader(payload)
		var o bytes.Buffer
		cmd.Stdout = &o
		if err := cmd.Run(); err != nil {
			t.Fatalf("hook %s: %v", event, err)
		}
		return o.String()
	}
	s := `{"session_id":"auto-1","cwd":"/tmp"}`
	hook("SessionStart", s)
	if out := hook("Stop", s); out != "" {
		t.Errorf("the Stop hook printed %q", out)
	}
	time.Sleep(300 * time.Millisecond)
	if conns, _ := egress.Read(home); len(conns) != 0 {
		t.Fatalf("not connected, yet a connection: %+v", conns)
	}

	if code, out, errs := call("connect", "--history", p.srv.URL, "odenr_ok"); code != 0 {
		t.Fatalf("connect: %d %q %q", code, out, errs)
	}
	hook("UserPromptSubmit", `{"session_id":"auto-1","cwd":"/tmp","prompt":"hello"}`)
	hook("Stop", s)
	deadline := time.Now().Add(10 * time.Second)
	for {
		if b, n := p.counts(); b > 0 && n >= 4 {
			break
		}
		if time.Now().After(deadline) {
			b, n := p.counts()
			st, _ := os.ReadFile(filepath.Join(home, "plane", "state.json"))
			t.Fatalf("no background sync after the turn: %d batches, %d entries; state %s", b, n, st)
		}
		time.Sleep(100 * time.Millisecond)
	}
	// A running sync looks for new entries again after each answer, so it would deliver the next turn's too: wait
	// until it is over, not only until its batch is counted.
	idle := func() {
		t.Helper()
		for deadline := time.Now().Add(10 * time.Second); ; time.Sleep(20 * time.Millisecond) {
			if _, err := os.Lstat(filepath.Join(plane.Dir(home), "sync.lock")); os.IsNotExist(err) {
				return
			}
			if time.Now().After(deadline) {
				t.Fatal("the sync did not end")
			}
		}
	}
	idle()
	// The next turn within two minutes does not sync again.
	b0, _ := p.counts()
	hook("Stop", s)
	time.Sleep(500 * time.Millisecond)
	if b, _ := p.counts(); b != b0 {
		t.Errorf("synced again within the interval: %d batches, was %d", b, b0)
	}
	// The session's end, still within the interval, delivers what the last turns left (a session's last events stayed spooled until `onedroid sync`).
	_, n0 := p.counts()
	hook("SessionEnd", `{"session_id":"auto-1","cwd":"/tmp","reason":"exit"}`)
	deadline = time.Now().Add(10 * time.Second)
	for {
		if b, n := p.counts(); b > b0 && n > n0 {
			break
		}
		if time.Now().After(deadline) {
			b, n := p.counts()
			t.Fatalf("the session's end did not deliver: %d batches (was %d), %d entries (was %d)", b, b0, n, n0)
		}
		time.Sleep(100 * time.Millisecond)
	}
	idle()
	if backlog, _ := plane.Backlog(home, time.Now()); backlog != 0 {
		t.Errorf("not delivered after the session's end: %d", backlog)
	}
}

// --end is the SessionEnd hook's flag for --auto; alone it would be a manual sync that ignores it.
func TestSyncEndWithoutAutoIsRefused(t *testing.T) {
	t.Setenv("VALOR_HOME", filepath.Join(t.TempDir(), "valor"))
	if code, _, errs := call("sync", "--end"); code != 2 || !strings.Contains(errs, "--end goes with --auto") {
		t.Errorf("sync --end: %d %q", code, errs)
	}
}

// At a session's end the spacing does not apply; the backoff after a failure still does.
func TestDueAtEnd(t *testing.T) {
	home := filepath.Join(t.TempDir(), "valor")
	t.Setenv("VALOR_HOME", home)
	p := newCLIPlane(t)
	if plane.DueAtEnd(home, time.Now()) {
		t.Error("due at the end while not connected")
	}
	if code, out, errs := call("connect", p.srv.URL, "odenr_ok"); code != 0 {
		t.Fatalf("connect: %d %q %q", code, out, errs)
	}
	if code, _, errs := call("sync"); code != 0 {
		t.Fatalf("sync: %d %q", code, errs)
	}
	now := time.Now()
	if plane.Due(home, now) || !plane.DueAtEnd(home, now) {
		t.Errorf("right after a sync: Due %v (want false), DueAtEnd %v (want true)", plane.Due(home, now), plane.DueAtEnd(home, now))
	}
	p.srv.Close() // the plane is gone: the next sync fails and backs off
	call("sync")
	if plane.DueAtEnd(home, time.Now()) {
		t.Error("due at the end during the backoff after a failed sync")
	}
}
