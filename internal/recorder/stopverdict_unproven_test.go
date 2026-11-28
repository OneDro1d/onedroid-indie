// SPDX-License-Identifier: Apache-2.0

package recorder

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A claim backed only by a command that may not have run as claimed (here: behind nice, behind timeout a call that exited 0 is proven) is neither supported nor
// plainly "not checkable": the Stop summary tallies it apart.
func TestStopSummaryTalliesUnprovenClaimsApart(t *testing.T) {
	s := store(t)
	line := func(v map[string]any) string { b, _ := json.Marshal(v); return string(b) }
	lines := []string{
		line(map[string]any{"type": "user", "cwd": "/w", "message": map[string]any{"role": "user", "content": "run the tests"}}),
		line(map[string]any{"type": "assistant", "message": map[string]any{"role": "assistant", "content": []any{
			map[string]any{"type": "tool_use", "id": "toolu_t", "name": "Bash", "input": map[string]any{"command": "nice -n 5 go test ./..."}}}}}),
		line(map[string]any{"type": "user", "toolUseResult": map[string]any{"stdout": "ok", "stderr": "", "interrupted": false}, "message": map[string]any{"role": "user", "content": []any{
			map[string]any{"type": "tool_result", "tool_use_id": "toolu_t", "is_error": false, "content": "ok"}}}}),
	}
	tp := filepath.Join(t.TempDir(), hbSession+".jsonl")
	os.WriteFile(tp, []byte(strings.Join(lines, "\n")+"\n"), 0o600)
	fire(t, s, "SessionStart", map[string]any{"source": "startup"})
	fire(t, s, "Stop", map[string]any{"last_assistant_message": "All tests pass.", "transcript_path": tp})
	es := entries(t, s, "1111")
	sum := es[len(es)-1].Summary
	if !strings.Contains(sum, "verdict: 1 prose claim(s), 0 contradicted, 0 not checkable, 1 unproven") {
		t.Fatalf("Stop summary %q", sum)
	}
}
