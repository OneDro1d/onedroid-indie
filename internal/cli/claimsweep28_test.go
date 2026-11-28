// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// cliHookAs is cliHook for another session (cliHook always speaks for session aaaa…).
func cliHookAs(t *testing.T, session, event string, p map[string]any) string {
	t.Helper()
	p["session_id"] = session
	p["hook_event_name"] = event
	b, _ := json.Marshal(p)
	var out, errb bytes.Buffer
	if code := run([]string{"hook", "claude", event}, bytes.NewReader(b), &out, &errb); code != 0 {
		t.Fatalf("hook %s: %d %s", event, code, errb.String())
	}
	return out.String()
}

// The check of #28, F1: received rows and claims Writes of a session still running were removed by another session's
// start once their own file times were over an hour old, so the turn's Stop recorded nothing. They now stay while the
// session's record is fresh, and a compaction of the same session never sweeps its own.
func TestSessionStartKeepsALiveSessionsClaimsCalls(t *testing.T) {
	dir, _ := auditSession(t, nil)
	path := fuWrite(t, dir, "w1", fuRow+"\n")
	fuSubmitCall(t, dir, "s1", path)
	if code, got := fuRun(t, path); code != 0 {
		t.Fatalf("setup: submit = %d %q", code, got)
	}
	cd := filepath.Join(os.Getenv("VALOR_HOME"), "claims")
	kept, _ := filepath.Glob(filepath.Join(cd, "*.submitted"))
	if len(kept) == 0 {
		t.Fatalf("setup: no received rows")
	}
	old := time.Now().Add(-2 * time.Hour)
	for _, p := range kept {
		os.Chtimes(p, old, old)
	}
	// the turn goes on: one more tool call of the session, then another session starts, then this one compacts
	cliHook(t, "PreToolUse", map[string]any{"tool_name": "Read", "tool_use_id": "r1", "cwd": dir, "tool_input": map[string]any{"file_path": filepath.Join(dir, "reverse.go")}})
	cliHookAs(t, "bbbbbbbb-1111-2222-3333-444444444444", "SessionStart", map[string]any{"cwd": dir, "source": "startup"})
	cliHook(t, "SessionStart", map[string]any{"cwd": dir, "source": "compact"})
	for _, p := range kept {
		if _, err := os.Stat(p); err != nil {
			t.Errorf("a live session's received rows were removed: %s", p)
		}
	}
}

// The second check of #28, F3: the starting session's id (hook.go) was never exercised end to end. A session resumed
// two hours after its last event keeps the pending call and claims Write it left, though another session's start
// would remove them.
func TestSessionStartOfTheSameSessionKeepsItsOwn(t *testing.T) {
	dir, _ := auditSession(t, nil)
	path := fuWrite(t, dir, "w1", fuRow+"\n")
	fuSubmitCall(t, dir, "s1", path)
	home := os.Getenv("VALOR_HOME")
	left, _ := filepath.Glob(filepath.Join(home, "claims", "*.pending"))
	w, _ := filepath.Glob(filepath.Join(home, "claims", "*.written"))
	records, _ := filepath.Glob(filepath.Join(home, "sessions", "*.jsonl"))
	left = append(left, w...)
	if len(left) < 2 || len(records) == 0 {
		t.Fatalf("setup: leftovers %v, records %v", left, records)
	}
	old := time.Now().Add(-2 * time.Hour)
	for _, p := range append(append([]string{}, left...), records...) {
		os.Chtimes(p, old, old)
	}
	cliHook(t, "SessionStart", map[string]any{"cwd": dir, "source": "resume"})
	for _, p := range left {
		if _, err := os.Stat(p); err != nil {
			t.Errorf("the resumed session's own claims call was removed: %s", p)
		}
	}
}
