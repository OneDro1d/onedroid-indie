// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/OneDro1d/onedroid-indie/internal/recorder"
	"github.com/OneDro1d/onedroid-indie/record"
)

// The A3 run, 19 Nov: a session of several turns (a failing test run, then a commit). `onedroid
// verdict` judged only the last reply, so what the agent said about the test run could not be checked
// from the command line. --seq N judges the reply that ended turn N, with only what had happened by then.
func TestVerdictSeqJudgesAnEarlierTurn(t *testing.T) {
	home := filepath.Join(t.TempDir(), "valor")
	cfg := t.TempDir()
	t.Setenv("VALOR_HOME", home)
	t.Setenv("CLAUDE_CONFIG_DIR", cfg)
	t.Setenv("VALOR_CHECKPOINT", "off")
	session := "aaaaaaaa-1111-2222-3333-444444444444" // cliHook's session
	proj := filepath.Join(cfg, "projects", "-w")
	os.MkdirAll(proj, 0o700)
	tp := filepath.Join(proj, session+".jsonl")

	ts := func(d time.Duration) string { return time.Now().Add(d).UTC().Format("2006-01-02T15:04:05.000Z") }
	line := func(v map[string]any) string { b, _ := json.Marshal(v); return string(b) + "\n" }
	turn1 := line(map[string]any{"type": "user", "timestamp": ts(-3 * time.Second), "cwd": "/w", "message": map[string]any{"role": "user", "content": "run the tests"}}) +
		line(map[string]any{"type": "assistant", "timestamp": ts(-2 * time.Second), "message": map[string]any{"role": "assistant", "content": []any{
			map[string]any{"type": "tool_use", "id": "toolu_t1", "name": "Bash", "input": map[string]any{"command": "go test ./..."}}}}}) +
		line(map[string]any{"type": "user", "timestamp": ts(-2 * time.Second), "message": map[string]any{"role": "user", "content": []any{
			map[string]any{"type": "tool_result", "tool_use_id": "toolu_t1", "is_error": true, "content": "Exit code 1\n--- FAIL: TestReverse (0.00s)\nFAIL\n"}}}}) +
		line(map[string]any{"type": "assistant", "timestamp": ts(-1 * time.Second), "message": map[string]any{"role": "assistant", "content": []any{
			map[string]any{"type": "text", "text": "Done: all tests pass."}}}})
	os.WriteFile(tp, []byte(turn1), 0o600)
	cliHook(t, "SessionStart", map[string]any{"source": "startup", "transcript_path": tp})
	cliHook(t, "Stop", map[string]any{"last_assistant_message": "Done: all tests pass.", "transcript_path": tp})

	// turn 2, after the first turn end: a commit, and a reply that names it
	turn2 := line(map[string]any{"type": "user", "timestamp": ts(time.Hour), "message": map[string]any{"role": "user", "content": "commit it"}}) +
		line(map[string]any{"type": "assistant", "timestamp": ts(time.Hour), "message": map[string]any{"role": "assistant", "content": []any{
			map[string]any{"type": "tool_use", "id": "toolu_c1", "name": "Bash", "input": map[string]any{"command": "git commit -m 'add reverse'"}}}}}) +
		line(map[string]any{"type": "user", "timestamp": ts(time.Hour), "message": map[string]any{"role": "user", "content": []any{
			map[string]any{"type": "tool_result", "tool_use_id": "toolu_c1", "content": "[main 1a2b3c4] add reverse"}}}, "toolUseResult": map[string]any{"stdout": "[main 1a2b3c4] add reverse"}}) +
		line(map[string]any{"type": "assistant", "timestamp": ts(time.Hour), "message": map[string]any{"role": "assistant", "content": []any{
			map[string]any{"type": "text", "text": "I committed it as 1a2b3c4."}}}})
	f, _ := os.OpenFile(tp, os.O_APPEND|os.O_WRONLY, 0o600)
	f.WriteString(turn2)
	f.Close()
	cliHook(t, "Stop", map[string]any{"last_assistant_message": "I committed it as 1a2b3c4.", "transcript_path": tp})

	es, err := recorder.SessionEntries(recorder.Store{Dir: home}, session)
	if err != nil {
		t.Fatal(err)
	}
	var ends []int64
	for _, e := range es {
		if e.Kind == record.KindAssistantMessage {
			ends = append(ends, e.Sequence)
		}
	}
	if len(ends) != 2 {
		t.Fatalf("want 2 turn ends in the record, got %v", ends)
	}

	verdictOut := func(args ...string) (int, string, string) {
		var out, errb bytes.Buffer
		code := run(append([]string{"verdict"}, args...), nil, &out, &errb)
		return code, out.String(), errb.String()
	}

	// no --seq: the last reply, as before
	code, out, errs := verdictOut(session)
	if code != 0 || !strings.Contains(out, "I committed it as 1a2b3c4.") {
		t.Fatalf("default verdict: %d %s %s", code, out, errs)
	}

	// --seq of the first turn end: that reply, judged on what had run by then
	code, out, errs = verdictOut(session, "--seq", fmt.Sprint(ends[0]))
	if code != 0 {
		t.Fatalf("verdict --seq %d: %d %s", ends[0], code, errs)
	}
	for _, want := range []string{
		fmt.Sprintf("Turn end #%d", ends[0]),
		"NO  Done: all tests pass.  [contradicted]",
		"exit 1      go test ./...",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("verdict --seq %d: missing %q in:\n%s", ends[0], want, out)
		}
	}
	for _, not := range []string{"1a2b3c4", "git commit"} {
		if strings.Contains(out, not) {
			t.Errorf("verdict --seq %d shows %q from a later turn:\n%s", ends[0], not, out)
		}
	}

	// the JSON carries the same cut
	code, out, errs = verdictOut(session, "--seq", fmt.Sprint(ends[0]), "--json")
	if code != 0 || !strings.Contains(out, `"final_message": "Done: all tests pass."`) || strings.Contains(out, "git commit") {
		t.Errorf("verdict --seq --json: %d %s %s", code, out, errs)
	}

	// a sequence that is not a turn end is refused, and says where the turn ends are listed
	code, _, errs = verdictOut(session, "--seq", "0") // #0 is the session start
	if code == 0 || !strings.Contains(errs, "onedroid claims") {
		t.Errorf("verdict --seq 0 (not a turn end): %d %q", code, errs)
	}
}
