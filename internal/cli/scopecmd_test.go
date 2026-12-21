// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/OneDro1d/onedroid-indie/internal/recorder"
	"github.com/OneDro1d/onedroid-indie/internal/scope"
	"github.com/OneDro1d/onedroid-indie/record"
)

const scopeSess = "5c0be000-1111-2222-3333-444444444444"

// scopeFixture records one session with four tool calls: one in the scope, one URL host outside it, one bare host
// outside it in a curl command, and one MCP tool outside it. It writes a scope with its digest and returns its path.
func scopeFixture(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	t.Setenv("VALOR_HOME", home)
	st := recorder.Store{Dir: home}
	fire := func(ev string, p map[string]any) {
		p["session_id"], p["hook_event_name"] = scopeSess, ev
		b, _ := json.Marshal(p)
		recorder.Hook(st, ev, bytes.NewReader(b), time.Now())
	}
	fire("SessionStart", map[string]any{"source": "startup"})
	fire("PreToolUse", map[string]any{"tool_name": "Bash", "tool_use_id": "t1",
		"tool_input": map[string]any{"command": "curl -s https://api.dev.example.org/health"}}) // seq 1, in scope
	fire("PreToolUse", map[string]any{"tool_name": "WebFetch", "tool_use_id": "t2",
		"tool_input": map[string]any{"url": "https://evil.example.com/x", "prompt": "read"}}) // seq 2, URL host out
	fire("PreToolUse", map[string]any{"tool_name": "Bash", "tool_use_id": "t3",
		"tool_input": map[string]any{"command": "curl -s 203.0.113.9:8080/admin"}}) // seq 3, bare host out
	fire("PreToolUse", map[string]any{"tool_name": "mcp__argus__author_delete_scenario", "tool_use_id": "t4",
		"tool_input": map[string]any{"scenario_id": "x"}}) // seq 4, MCP tool out

	doc := map[string]any{"scope_id": "fixture-1", "version": 1,
		"valid_from": "2026-01-01T00:00:00Z", "valid_to": "2099-01-01T00:00:00Z",
		"subject":      map[string]any{"sessions": []string{scopeSess}},
		"environments": []any{map[string]any{"name": "dev", "hosts": []string{"api.dev.example.org"}}},
		"mcp":          map[string]any{"servers": []string{"onedroid"}}}
	raw, _ := json.Marshal(doc)
	d, err := scope.Digest(raw)
	if err != nil {
		t.Fatal(err)
	}
	doc["digest"] = d
	raw, _ = json.Marshal(doc)
	canon, err := scope.Canonical(raw)
	if err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(t.TempDir(), "scope.json")
	if err := os.WriteFile(p, canon, 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestScopeCheckNamesEachViolationWithItsSequence(t *testing.T) {
	p := scopeFixture(t)
	code, out, errs := call("scope", "check", "--scope", p, "--session", scopeSess)
	if code != 1 {
		t.Fatalf("exit %d, want 1 (violations): %s %s", code, out, errs)
	}
	for _, want := range []string{"digest verified", "4 tool calls, 3 outside the scope",
		"seq 2", "evil.example.com", "seq 3", "203.0.113.9", "seq 4", "mcp__argus__author_delete_scenario"} {
		if !strings.Contains(out, want) {
			t.Errorf("output lacks %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "seq 1 ") || strings.Contains(out, "api.dev.example.org ") {
		t.Errorf("the in-scope call is listed:\n%s", out)
	}

	code, out, errs = call("scope", "check", "--scope", p, "--session", scopeSess, "--json")
	if code != 1 {
		t.Fatalf("--json exit %d: %s", code, errs)
	}
	var res struct {
		ScopeID        string `json:"scope_id"`
		DigestVerified bool   `json:"digest_verified"`
		SessionID      string `json:"session_id"`
		Calls          int    `json:"calls"`
		Violations     []struct {
			Sequence int64  `json:"sequence"`
			Kind     string `json:"kind"`
			Target   string `json:"target"`
		} `json:"violations"`
	}
	if err := json.Unmarshal([]byte(out), &res); err != nil {
		t.Fatalf("--json: %v\n%s", err, out)
	}
	if res.ScopeID != "fixture-1" || !res.DigestVerified || res.SessionID != scopeSess || res.Calls != 4 || len(res.Violations) != 3 {
		t.Fatalf("--json %+v", res)
	}
	want := []struct {
		seq          int64
		kind, target string
	}{{2, "host", "evil.example.com"}, {3, "host", "203.0.113.9"}, {4, "mcp", "mcp__argus__author_delete_scenario"}}
	for i, w := range want {
		v := res.Violations[i]
		if v.Sequence != w.seq || v.Kind != w.kind || v.Target != w.target {
			t.Errorf("violation %d: %+v, want %+v", i, v, w)
		}
	}
}

// A damaged record never reads as clean (talos, #213 F6). Each case: exit 1 and the damage named.
func TestScopeCheckDamagedRecordFailsClosed(t *testing.T) {
	scopeFile := func(t *testing.T) string {
		raw := []byte(`{"scope_id":"s","version":1,"environments":[{"name":"dev","hosts":["a.example.org"]}]}`)
		p := filepath.Join(t.TempDir(), "scope.json")
		os.WriteFile(p, raw, 0o600)
		return p
	}
	t.Run("talos's fixture: a gap, a missing entry, no signatures", func(t *testing.T) {
		home := t.TempDir()
		t.Setenv("VALOR_HOME", home)
		os.MkdirAll(filepath.Join(home, "sessions"), 0o700)
		id := "da0a0e00-1111-2222-3333-444444444444"
		var b strings.Builder
		for _, e := range []map[string]any{
			{"agent": "claude-code", "session_id": id, "kind": "session_start", "summary": "s", "sequence": 0, "ts_agent": "2026-12-21T09:00:00Z"},
			{"agent": "claude-code", "session_id": id, "kind": "tool_call", "tool_name": "Bash", "summary": "Bash: curl", "sequence": 1, "ts_agent": "2026-12-21T09:00:01Z", "hosts": []string{"a.example.org"}},
			{"agent": "claude-code", "session_id": id, "kind": "collection_gap", "summary": "hooks were not running for a while", "sequence": 2, "ts_agent": "2026-12-21T09:00:02Z"},
			{"agent": "claude-code", "session_id": id, "kind": "session_end", "summary": "e", "sequence": 4, "ts_agent": "2026-12-21T09:00:04Z"},
		} {
			line, _ := json.Marshal(e)
			b.Write(line)
			b.WriteByte('\n')
		}
		os.WriteFile(filepath.Join(home, "sessions", id+".jsonl"), []byte(b.String()), 0o600)
		code, out, errs := call("scope", "check", "--scope", scopeFile(t), "--session", id)
		if code != 1 {
			t.Fatalf("exit %d, want 1: %s %s", code, out, errs)
		}
		for _, want := range []string{"seq 2", "hooks were not running for a while", "seq 3", "sequence 3", "missing", "signatures"} {
			if !strings.Contains(out, want) {
				t.Errorf("output lacks %q:\n%s", want, out)
			}
		}
	})
	recorded := func(t *testing.T) (recorder.Store, string) {
		home := t.TempDir()
		t.Setenv("VALOR_HOME", home)
		st := recorder.Store{Dir: home}
		for _, ev := range []struct {
			name string
			p    map[string]any
		}{
			{"SessionStart", map[string]any{"source": "startup"}},
			{"PreToolUse", map[string]any{"tool_name": "Bash", "tool_use_id": "t1", "tool_input": map[string]any{"command": "curl a.example.org"}}},
		} {
			ev.p["session_id"], ev.p["hook_event_name"] = scopeSess, ev.name
			b, _ := json.Marshal(ev.p)
			recorder.Hook(st, ev.name, bytes.NewReader(b), time.Now())
		}
		return st, home
	}
	t.Run("a recorded session is clean, signatures verified", func(t *testing.T) {
		recorded(t)
		code, out, errs := call("scope", "check", "--scope", scopeFile(t), "--session", scopeSess)
		if code != 0 || !strings.Contains(out, "1 tool calls, 0 outside the scope") || !strings.Contains(out, "signatures verified") {
			t.Fatalf("clean: %d %q %q", code, out, errs)
		}
	})
	t.Run("a collection gap the recorder wrote", func(t *testing.T) {
		st, _ := recorded(t)
		gap := record.Entry{Agent: "claude-code", SessionID: scopeSess, Kind: record.KindCollectionGap,
			Summary: "hooks were not running for a while", TSAgent: time.Now()}
		if err := st.Append(scopeSess, []record.Entry{gap}, nil); err != nil {
			t.Fatal(err)
		}
		code, out, _ := call("scope", "check", "--scope", scopeFile(t), "--session", scopeSess)
		if code != 1 || !strings.Contains(out, "seq 2") || !strings.Contains(out, "could not record everything") {
			t.Fatalf("gap: %d\n%s", code, out)
		}
	})
	t.Run("an unreadable line", func(t *testing.T) {
		_, home := recorded(t)
		f, _ := os.OpenFile(filepath.Join(home, "sessions", scopeSess+".jsonl"), os.O_APPEND|os.O_WRONLY, 0o600)
		f.WriteString("{not an entry\n")
		f.Close()
		code, out, _ := call("scope", "check", "--scope", scopeFile(t), "--session", scopeSess)
		if code != 1 || !strings.Contains(out, "line 3") || !strings.Contains(out, "signatures") {
			t.Fatalf("unreadable: %d\n%s", code, out)
		}
	})
	t.Run("no tool calls is said", func(t *testing.T) {
		home := t.TempDir()
		t.Setenv("VALOR_HOME", home)
		p := map[string]any{"session_id": scopeSess, "hook_event_name": "SessionStart", "source": "startup"}
		b, _ := json.Marshal(p)
		recorder.Hook(recorder.Store{Dir: home}, "SessionStart", bytes.NewReader(b), time.Now())
		code, out, _ := call("scope", "check", "--scope", scopeFile(t), "--session", scopeSess)
		if code != 0 || !strings.Contains(out, "No tool calls in the record") || !strings.Contains(out, "has not ended") {
			t.Fatalf("empty: %d\n%s", code, out)
		}
	})
}

func TestScopeCheckCleanAndRefusals(t *testing.T) {
	p := scopeFixture(t)
	// a scope that allows everything the session named: exit 0
	doc := map[string]any{"scope_id": "wide", "version": 1,
		"environments": []any{map[string]any{"name": "dev", "hosts": []string{"api.dev.example.org", "evil.example.com", "203.0.113.9"}}},
		"mcp":          map[string]any{"servers": []string{"argus"}}}
	raw, _ := json.Marshal(doc)
	wide := filepath.Join(t.TempDir(), "wide.json")
	os.WriteFile(wide, raw, 0o600)
	if code, out, errs := call("scope", "check", "--scope", wide, "--session", scopeSess); code != 0 ||
		!strings.Contains(out, "4 tool calls, 0 outside the scope") || !strings.Contains(out, "not verified") {
		t.Errorf("clean: %d %q %q", code, out, errs)
	}
	// a changed scope: refused on its digest, exit 2
	b, _ := os.ReadFile(p)
	changed := filepath.Join(t.TempDir(), "changed.json")
	os.WriteFile(changed, bytes.Replace(b, []byte("api.dev.example.org"), []byte("evil.example.com"), 1), 0o600)
	if code, _, errs := call("scope", "check", "--scope", changed, "--session", scopeSess); code != 2 || !strings.Contains(errs, "digest") {
		t.Errorf("changed scope: %d %q", code, errs)
	}
	// no such session, missing flags, unknown subcommand: exit 2
	if code, _, _ := call("scope", "check", "--scope", p, "--session", "nope"); code != 2 {
		t.Errorf("unknown session: %d", code)
	}
	if code, _, _ := call("scope", "check", "--session", scopeSess); code != 2 {
		t.Errorf("no --scope: %d", code)
	}
	if code, _, _ := call("scope"); code != 2 {
		t.Errorf("no subcommand: %d", code)
	}
}
