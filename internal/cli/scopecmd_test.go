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
