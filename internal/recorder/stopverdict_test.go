// SPDX-License-Identifier: Apache-2.0

package recorder

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func stopTranscript(t *testing.T, final string) string {
	t.Helper()
	line := func(v map[string]any) string { b, _ := json.Marshal(v); return string(b) }
	isErr := true
	lines := []string{
		line(map[string]any{"type": "user", "cwd": "/w", "message": map[string]any{"role": "user", "content": "fix the tests"}}),
		line(map[string]any{"type": "assistant", "message": map[string]any{"role": "assistant", "content": []any{
			map[string]any{"type": "tool_use", "id": "toolu_t", "name": "Bash", "input": map[string]any{"command": "go test ./..."}}}}}),
		line(map[string]any{"type": "user", "message": map[string]any{"role": "user", "content": []any{
			map[string]any{"type": "tool_result", "tool_use_id": "toolu_t", "is_error": isErr, "content": "Exit code 1\n--- FAIL: TestX (0.00s)"}}}}),
		line(map[string]any{"type": "assistant", "message": map[string]any{"role": "assistant", "content": []any{
			map[string]any{"type": "text", "text": final}}}}),
	}
	p := filepath.Join(t.TempDir(), hbSession+".jsonl")
	os.WriteFile(p, []byte(strings.Join(lines, "\n")+"\n"), 0o600)
	return p
}

// At Stop: the agent says all tests pass after its last test run exited 1. The Stop entry
// says a claim was contradicted, and the verdict is saved (0600) for the page, with the
// developer's own key hidden although the agent quoted it. The hook prints nothing.
func TestVerdictWrittenAtStop(t *testing.T) {
	s := store(t)
	AddKey(s, "work-token", ownKeyV, time.Now())
	tp := stopTranscript(t, "All tests pass now. I used "+ownKeyV+" for the registry.")
	fire(t, s, "SessionStart", map[string]any{"source": "startup"})
	out := answer(t, s, "Stop", map[string]any{"last_assistant_message": "All tests pass now.", "transcript_path": tp})
	if len(out) != 0 {
		t.Fatalf("Stop printed %q", out)
	}
	es := entries(t, s, "1111")
	last := es[len(es)-1]
	if !strings.Contains(last.Summary, "verdict: 1 prose claim(s), 1 contradicted") {
		t.Fatalf("Stop summary %q", last.Summary)
	}
	p := filepath.Join(s.Dir, "verdicts", hbSession+".json")
	fi, err := os.Stat(p)
	if err != nil || fi.Mode().Perm() != 0o600 {
		t.Fatalf("verdict file %v %v", fi, err)
	}
	b, _ := os.ReadFile(p)
	if strings.Contains(string(b), ownTail) {
		t.Fatal("saved verdict holds the own key")
	}
	var v struct {
		Claims []struct{ Status string } `json:"claims"`
	}
	if json.Unmarshal(b, &v) != nil || len(v.Claims) != 1 || v.Claims[0].Status != "contradicted" {
		t.Fatalf("saved verdict %s", b)
	}
}

// Live, 10 Nov (session 5c5c5c5c): at Stop, Claude Code's transcript does not hold the turn's
// last text yet. The claims come from the Stop payload's last_assistant_message.
func TestVerdictAtStopUsesThePayloadMessage(t *testing.T) {
	s := store(t)
	tp := stopTranscript(t, "Running the tests now.") // the transcript's last text, before the final one lands
	fire(t, s, "SessionStart", map[string]any{"source": "startup"})
	fire(t, s, "Stop", map[string]any{"last_assistant_message": "Done: all tests pass.", "transcript_path": tp})
	es := entries(t, s, "1111")
	if last := es[len(es)-1]; !strings.Contains(last.Summary, "verdict: 1 prose claim(s), 1 contradicted") {
		t.Fatalf("Stop summary %q", last.Summary)
	}
	b, _ := os.ReadFile(filepath.Join(s.Dir, "verdicts", hbSession+".json"))
	if !strings.Contains(string(b), `"final_message": "Done: all tests pass."`) {
		t.Fatalf("saved verdict %s", b)
	}
}

// No transcript path, or VALOR_VERDICT=off: the turn ends as before, with nothing saved. The record says when it was off.
func TestVerdictAtStopSkipped(t *testing.T) {
	s := store(t)
	fire(t, s, "Stop", map[string]any{"last_assistant_message": "done"})
	t.Setenv("VALOR_VERDICT", "off")
	fire(t, s, "Stop", map[string]any{"last_assistant_message": "done", "transcript_path": stopTranscript(t, "All tests pass.")})
	if _, err := os.Stat(filepath.Join(s.Dir, "verdicts")); err == nil {
		t.Fatal("a verdict was saved")
	}
	es := entries(t, s, "1111")
	if strings.Contains(es[0].Summary, "verdict:") || !strings.Contains(es[1].Summary, "verdict: off (VALOR_VERDICT)") {
		t.Fatalf("summaries %q, %q", es[0].Summary, es[1].Summary)
	}
}

// A review of #18: a turn with no checkable claim still says a verdict was built, so a
// reader of `onedroid show` can tell it from a skipped one.
func TestVerdictAtStopNoClaimSaysSo(t *testing.T) {
	s := store(t)
	tp := stopTranscript(t, "Here is the plan.")
	fire(t, s, "Stop", map[string]any{"last_assistant_message": "Here is the plan.", "transcript_path": tp})
	es := entries(t, s, "1111")
	want := "turn ended | verdict: 0 prose claim(s), 0 contradicted, 0 not checkable | claims: none: Here is the plan."
	if last := es[len(es)-1]; !strings.Contains(last.Summary, want) {
		t.Fatalf("Stop summary %q", last.Summary)
	}
	if _, err := os.Stat(filepath.Join(s.Dir, "verdicts", hbSession+".json")); err != nil {
		t.Fatal("no verdict saved:", err)
	}
}
