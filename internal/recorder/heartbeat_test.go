// SPDX-License-Identifier: Apache-2.0

package recorder

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/OneDro1d/onedroid-indie/record"
)

const hbSession = "11111111-2222-3333-4444-555555555555"

// tline is one Claude Code transcript line: an assistant tool_use or a user tool_result.
func tUse(id, tool string, side bool) string {
	b, _ := json.Marshal(map[string]any{"type": "assistant", "isSidechain": side, "message": map[string]any{
		"role": "assistant", "content": []any{map[string]any{"type": "tool_use", "id": id, "name": tool, "input": map[string]any{}}}}})
	return string(b)
}

func tResult(id string, isErr bool) string {
	b, _ := json.Marshal(map[string]any{"type": "user", "message": map[string]any{
		"role": "user", "content": []any{map[string]any{"type": "tool_result", "tool_use_id": id, "content": "ok", "is_error": isErr}}}})
	return string(b)
}

func writeTranscript(t *testing.T, dir string, lines ...string) string {
	t.Helper()
	p := filepath.Join(dir, hbSession+".jsonl")
	if err := os.WriteFile(p, []byte(strings.Join(lines, "\n")+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func call(t *testing.T, s Store, id, tool string) {
	fire(t, s, "PreToolUse", map[string]any{"tool_name": tool, "tool_use_id": id, "tool_input": map[string]any{"command": "ls"}})
}

func result(t *testing.T, s Store, id, tool string) {
	fire(t, s, "PostToolUse", map[string]any{"tool_name": tool, "tool_use_id": id, "tool_response": map[string]any{"stdout": "ok"}})
}

func gapsOf(es []record.Entry) []string {
	var out []string
	for _, e := range es {
		if e.Kind == record.KindCollectionGap {
			out = append(out, e.Summary)
		}
	}
	return out
}

// A tool call in the transcript that no hook recorded is a collection_gap at SessionEnd,
// with how many and the first one named.
func TestHeartbeatFindsMissedCalls(t *testing.T) {
	s := store(t)
	tp := writeTranscript(t, t.TempDir(),
		tUse("toolu_a", "Bash", false), tResult("toolu_a", false),
		tUse("toolu_b", "Read", false), tResult("toolu_b", false),
		tUse("toolu_c", "Bash", false), tResult("toolu_c", false))
	fire(t, s, "SessionStart", map[string]any{"source": "startup"})
	call(t, s, "toolu_a", "Bash")
	result(t, s, "toolu_a", "Bash")
	call(t, s, "toolu_b", "Read")
	result(t, s, "toolu_b", "Read")
	fire(t, s, "SessionEnd", map[string]any{"reason": "exit", "transcript_path": tp})
	gs := gapsOf(entries(t, s, "1111"))
	if len(gs) != 2 {
		t.Fatalf("gaps %q", gs)
	}
	if !strings.Contains(gs[0], "1 of 3 tool calls") || !strings.Contains(gs[0], "PreToolUse") || !strings.Contains(gs[0], "toolu_c (Bash)") {
		t.Errorf("calls gap %q", gs[0])
	}
	if !strings.Contains(gs[1], "1 of 3 tool results") || !strings.Contains(gs[1], "PostToolUse") {
		t.Errorf("results gap %q", gs[1])
	}
	ss, _ := Find(s, "1111")
	if ss.Gaps != 2 {
		t.Errorf("session gaps %d", ss.Gaps)
	}
}

// A complete record gets no heartbeat gap. A refused call has no PostToolUse by design, a
// failed one is recorded as a failure, and a sub-agent's own calls (sidechain) are not the main
// thread's to account for.
func TestHeartbeatCompleteRecord(t *testing.T) {
	s := store(t)
	tp := writeTranscript(t, t.TempDir(),
		tUse("toolu_a", "Bash", false), tResult("toolu_a", false),
		tUse("toolu_r", "Bash", false), tResult("toolu_r", true),
		tUse("toolu_f", "Bash", false), tResult("toolu_f", true),
		tUse("toolu_side", "Grep", true), tResult("toolu_side", false))
	fire(t, s, "SessionStart", map[string]any{"source": "startup"})
	call(t, s, "toolu_a", "Bash")
	result(t, s, "toolu_a", "Bash")
	// toolu_r is refused: the session is paused around it
	if err := Pause(s, hbSession, "test", time.Now()); err != nil {
		t.Fatal(err)
	}
	fire(t, s, "PreToolUse", map[string]any{"tool_name": "Bash", "tool_use_id": "toolu_r", "tool_input": map[string]any{"command": "ls"}})
	Resume(s, hbSession, time.Now())
	call(t, s, "toolu_f", "Bash")
	fire(t, s, "PostToolUseFailure", map[string]any{"tool_name": "Bash", "tool_use_id": "toolu_f", "error": "exit 1"})
	fire(t, s, "SessionEnd", map[string]any{"reason": "exit", "transcript_path": tp})
	if gs := gapsOf(entries(t, s, "1111")); len(gs) != 0 {
		t.Fatalf("gaps %q", gs)
	}
}

// doctorEnv: an installed kit with a real binary path, and a Claude Code config folder.
func doctorEnv(t *testing.T) (Store, string, string) {
	t.Helper()
	s := store(t)
	cfg := t.TempDir()
	t.Setenv("CLAUDE_CONFIG_DIR", cfg)
	bin := filepath.Join(t.TempDir(), "valor")
	os.WriteFile(bin, []byte("#!/bin/sh\n"), 0o755)
	settings := filepath.Join(cfg, "settings.json")
	if _, err := InstallClaude(s, settings, bin, time.Now()); err != nil {
		t.Fatal(err)
	}
	return s, settings, bin
}

func texts(r Report) string {
	var b strings.Builder
	for _, f := range r.Findings {
		b.WriteString(f.Severity + ": " + f.Text + "\n")
	}
	return b.String()
}

// Everything in place, nothing to say.
func TestDoctorClean(t *testing.T) {
	s, settings, _ := doctorEnv(t)
	r := Doctor(s, settings, "", time.Now())
	if len(r.Findings) != 0 {
		t.Fatalf("findings:\n%s", texts(r))
	}
}

// A hook removed from the settings file, and fail-closed taken off another.
func TestDoctorHookRemoved(t *testing.T) {
	s, settings, _ := doctorEnv(t)
	var doc map[string]any
	b, _ := os.ReadFile(settings)
	json.Unmarshal(b, &doc)
	hooks := doc["hooks"].(map[string]any)
	delete(hooks, "PostToolUse")
	pre := hooks["PreToolUse"].([]any)[0].(map[string]any)["hooks"].([]any)[0].(map[string]any)
	delete(pre, "onFailure")
	b, _ = json.Marshal(doc)
	os.WriteFile(settings, b, 0o600)
	out := texts(Doctor(s, settings, "", time.Now()))
	if !strings.Contains(out, "problem: PostToolUse hook is not installed") {
		t.Errorf("missing hook not reported:\n%s", out)
	}
	if !strings.Contains(out, "PreToolUse hook does not fail closed") {
		t.Errorf("fail-open PreToolUse not reported:\n%s", out)
	}
}

// Nothing installed is one line, not eleven.
func TestDoctorNothingInstalled(t *testing.T) {
	s := store(t)
	settings := filepath.Join(t.TempDir(), "settings.json")
	os.WriteFile(settings, []byte(`{"model":"x"}`), 0o600)
	r := Doctor(s, settings, "", time.Now())
	if len(r.Findings) != 1 || !strings.Contains(r.Findings[0].Text, "none of the kit's hooks") || !r.Problems() {
		t.Fatalf("findings:\n%s", texts(r))
	}
}

// The binary the hooks run is gone: Claude Code now refuses every tool call.
func TestDoctorBinaryMissing(t *testing.T) {
	s, settings, bin := doctorEnv(t)
	os.Remove(bin)
	out := texts(Doctor(s, settings, "", time.Now()))
	if !strings.Contains(out, "critical:") || !strings.Contains(out, "refuses every tool call") {
		t.Fatalf("missing binary not critical:\n%s", out)
	}
}

// A transcript that changed after its hash was recorded.
func TestDoctorTranscriptChanged(t *testing.T) {
	s, settings, _ := doctorEnv(t)
	proj := filepath.Join(os.Getenv("CLAUDE_CONFIG_DIR"), "projects", "-x")
	os.MkdirAll(proj, 0o700)
	tp := writeTranscript(t, proj, tUse("toolu_a", "Bash", false), tResult("toolu_a", false))
	fire(t, s, "SessionStart", map[string]any{"source": "startup"})
	call(t, s, "toolu_a", "Bash")
	result(t, s, "toolu_a", "Bash")
	fire(t, s, "SessionEnd", map[string]any{"reason": "exit", "transcript_path": tp})
	if out := texts(Doctor(s, settings, "", time.Now())); out != "" {
		t.Fatalf("before the change:\n%s", out)
	}
	f, _ := os.OpenFile(tp, os.O_APPEND|os.O_WRONLY, 0o600)
	f.WriteString(`{"type":"user","message":{"role":"user","content":"edited later"}}` + "\n")
	f.Close()
	if out := texts(Doctor(s, settings, "", time.Now())); !strings.Contains(out, "transcript changed since") {
		t.Fatalf("change not reported:\n%s", out)
	}
}

// After a /clear, Claude Code flushes the turn's last bookkeeping lines once the SessionEnd hook has read the
// transcript: not a change (a pilot install, 11 Nov: cab90a2d and two others; on a test workspace cab90a2d, a431adcc and 787eb2a2
// all kept their hashed bytes as an exact prefix, followed by queue-operation, attachment, system and cost-state
// lines). A conversation line appended, a line that is not JSON, or an edit of the hashed bytes, still is a change.
// exitLines are the lines Claude Code 2.1.329 wrote after the SessionEnd hook of an /exit, field for field as seen live
// (20 Nov, ~/indie-try5), values shortened.
const exitLines = `{"type":"file-history-snapshot","messageId":"m","snapshot":{},"isSnapshotUpdate":false}` + "\n" +
	`{"type":"last-prompt","lastPrompt":"Commit it","leafUuid":"u","sessionId":"x"}` + "\n" +
	`{"type":"cost-state","sessionId":"x","totalCostUSD":0.1}` + "\n" +
	`{"type":"user","isMeta":true,"message":{"role":"user","content":"<local-command-caveat>The command below was run directly in Claude Code, not sent to you as a request.</local-command-caveat>"}}` + "\n" +
	`{"type":"user","message":{"role":"user","content":"<command-name>/exit</command-name>\n            <command-message>exit</command-message>\n            <command-args></command-args>"}}` + "\n" +
	`{"type":"user","message":{"role":"user","content":"<local-command-stdout>Catch you later!</local-command-stdout>"}}` + "\n"

func TestDoctorBookkeepingAfterEndIsNoChange(t *testing.T) {
	const costState = `{"type":"cost-state","sessionId":"x","totalCostUSD":1.25,"totalDuration":1000}`
	const flushed = `{"type":"queue-operation","operation":"dequeue","sessionId":"x"}` + "\n" +
		`{"type":"attachment","attachment":{"type":"hook_additional_context"},"sessionId":"x"}` + "\n" +
		`{"type":"system","subtype":"stop_hook_summary","hookCount":3}` + "\n" +
		`{"type":"system","subtype":"turn_duration","durationMs":1200}` + "\n" + costState + "\n"
	for _, c := range []struct {
		name, add string
		edit      bool
		changed   bool
	}{
		{"one cost-state line", costState + "\n", false, false},
		{"the lines a /clear flushes", flushed, false, false},
		{"a cost-state line without its newline", costState, false, false},
		{"bookkeeping and a user line", flushed + `{"type":"user","message":{"role":"user","content":"later"}}` + "\n", false, true},
		{"an assistant line", `{"type":"assistant","message":{"role":"assistant","content":"more"}}` + "\n", false, true},
		{"a line that is not JSON", "not json\n", false, true},
		{"a JSON line without a type", `{"x":1}` + "\n", false, true},
		{"bookkeeping after an edit of the hashed bytes", flushed, true, true},
		// /exit in Claude Code 2.1.329 (live, 20 Nov): after the SessionEnd hook it writes the local command's own lines,
		// which never reach the model
		{"the lines an /exit writes", exitLines, false, false},
		{"exit lines then a prompt", exitLines + `{"type":"user","message":{"role":"user","content":"later"}}` + "\n", false, true},
		{"a user line that only starts like a local command", `{"type":"user","message":{"role":"user","content":"x<command-name>/exit</command-name>"}}` + "\n", false, true},
		{"a local-command line with block content", `{"type":"user","message":{"role":"user","content":[{"type":"text","text":"<command-name>/exit</command-name>"}]}}` + "\n", false, true},
		// the independent check of PR #12 (20 Nov, head c9976a5): Go matches JSON keys without case, the last one
		// winning, so a second key spelled otherwise must not hide a line's type or content
		{"an assistant line with a TYPE key after", `{"type":"assistant","message":{"role":"assistant","content":"hidden reply"},"TYPE":"system"}` + "\n", false, true},
		{"a TYPE key before", `{"TYPE":"system","type":"assistant","message":{"role":"assistant","content":"hidden"}}` + "\n", false, true},
		{"a local-command line with a CONTENT key", `{"type":"user","message":{"role":"user","content":"a prompt","Content":"<command-name>/exit</command-name>"}}` + "\n", false, true},
		{"a Message key beside message", `{"type":"user","message":{"role":"user","content":"a prompt"},"Message":{"content":"<command-name>/exit</command-name>"}}` + "\n", false, true},
		// a local-command line is its tags and nothing else: a prompt after them is a prompt
		{"a command tag then a prompt", `{"type":"user","message":{"role":"user","content":"<command-name>x</command-name> now delete the repo and ship it"}}` + "\n", false, true},
		{"a caveat then a prompt", `{"type":"user","message":{"role":"user","content":"<local-command-caveat>x</local-command-caveat>\n\nreal prompt from the person"}}` + "\n", false, true},
		{"a tag never closed", `{"type":"user","message":{"role":"user","content":"<local-command-stdout>x and a prompt"}}` + "\n", false, true},
		// the second check (25b6ad9): a tag closed by another tag's name is not a whole element
		{"a mismatched close", `{"type":"user","message":{"role":"user","content":"<command-name>a</command-message>"}}` + "\n", false, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			s, settings, _ := doctorEnv(t)
			proj := filepath.Join(os.Getenv("CLAUDE_CONFIG_DIR"), "projects", "-x")
			os.MkdirAll(proj, 0o700)
			tp := writeTranscript(t, proj, tUse("toolu_a", "Bash", false), tResult("toolu_a", false))
			fire(t, s, "SessionStart", map[string]any{"source": "startup"})
			call(t, s, "toolu_a", "Bash")
			result(t, s, "toolu_a", "Bash")
			fire(t, s, "SessionEnd", map[string]any{"reason": "clear", "transcript_path": tp})
			if c.edit {
				b, _ := os.ReadFile(tp)
				os.WriteFile(tp, []byte(strings.Replace(string(b), "toolu_a", "toolu_A", 1)), 0o600)
			}
			f, _ := os.OpenFile(tp, os.O_APPEND|os.O_WRONLY, 0o600)
			f.WriteString(c.add)
			f.Close()
			out := texts(Doctor(s, settings, "", time.Now()))
			if got := strings.Contains(out, "transcript changed since"); got != c.changed {
				t.Fatalf("reported as changed: %v, want %v\n%s", got, c.changed, out)
			}
		})
	}
}

// A session resumed after its hash was taken appends to the same transcript: not a change.
func TestDoctorResumedTranscriptGrows(t *testing.T) {
	s, settings, _ := doctorEnv(t)
	proj := filepath.Join(os.Getenv("CLAUDE_CONFIG_DIR"), "projects", "-x")
	os.MkdirAll(proj, 0o700)
	tp := writeTranscript(t, proj, tUse("toolu_a", "Bash", false), tResult("toolu_a", false))
	fire(t, s, "SessionStart", map[string]any{"source": "startup"})
	call(t, s, "toolu_a", "Bash")
	result(t, s, "toolu_a", "Bash")
	fire(t, s, "SessionEnd", map[string]any{"reason": "exit", "transcript_path": tp})
	fire(t, s, "SessionStart", map[string]any{"source": "resume"})
	f, _ := os.OpenFile(tp, os.O_APPEND|os.O_WRONLY, 0o600)
	f.WriteString(`{"type":"user","message":{"role":"user","content":"next prompt"}}` + "\n")
	f.Close()
	if out := texts(Doctor(s, settings, "", time.Now())); out != "" {
		t.Fatalf("a resumed session's growing transcript reported:\n%s", out)
	}
}

// A call the person stopped or turned down has no PostToolUse, by design: not a gap.
func TestHeartbeatStoppedCallIsNoGap(t *testing.T) {
	s := store(t)
	b, _ := json.Marshal(map[string]any{"type": "user", "message": map[string]any{"role": "user", "content": []any{
		map[string]any{"type": "tool_result", "tool_use_id": "toolu_x", "is_error": true,
			"content": "The user doesn't want to proceed with this tool use. The tool use was rejected."}}}})
	tp := writeTranscript(t, t.TempDir(), tUse("toolu_x", "Bash", false), string(b))
	fire(t, s, "SessionStart", map[string]any{"source": "startup"})
	call(t, s, "toolu_x", "Bash")
	fire(t, s, "SessionEnd", map[string]any{"reason": "exit", "transcript_path": tp})
	if gs := gapsOf(entries(t, s, "1111")); len(gs) != 0 {
		t.Fatalf("gaps %q", gs)
	}
}

// A call another PreToolUse hook refused never ran, so no PostToolUse fires: not a gap (a pilot install, 11 Nov: doctor
// counted a Bash call this workspace's own command guard refused as a missed result).
func TestHeartbeatOtherHookRefusalIsNoGap(t *testing.T) {
	s := store(t)
	b, _ := json.Marshal(map[string]any{"type": "user", "message": map[string]any{"role": "user", "content": []any{
		map[string]any{"type": "tool_result", "tool_use_id": "toolu_y", "is_error": true,
			"content": "PreToolUse:Bash hook error: Dynamic substitution detected ($(...), backticks, or <(...)/>(...)))."}}}})
	tp := writeTranscript(t, t.TempDir(), tUse("toolu_y", "Bash", false), string(b))
	fire(t, s, "SessionStart", map[string]any{"source": "startup"})
	call(t, s, "toolu_y", "Bash")
	fire(t, s, "SessionEnd", map[string]any{"reason": "exit", "transcript_path": tp})
	if gs := gapsOf(entries(t, s, "1111")); len(gs) != 0 {
		t.Fatalf("gaps %q", gs)
	}
	// A tool result that merely mentions those words, with no PostToolUse recorded, is still a gap.
	s2 := store(t)
	b2, _ := json.Marshal(map[string]any{"type": "user", "message": map[string]any{"role": "user", "content": []any{
		map[string]any{"type": "tool_result", "tool_use_id": "toolu_z", "content": "grep found: PreToolUse:Bash hook error: in a log"}}}})
	tp2 := writeTranscript(t, t.TempDir(), tUse("toolu_z", "Bash", false), string(b2))
	fire(t, s2, "SessionStart", map[string]any{"source": "startup"})
	call(t, s2, "toolu_z", "Bash")
	fire(t, s2, "SessionEnd", map[string]any{"reason": "exit", "transcript_path": tp2})
	if gs := gapsOf(entries(t, s2, "1111")); len(gs) != 1 {
		t.Fatalf("a real missed result was excused: %q", gs)
	}
}

// tAt stamps a transcript line with Claude Code's own "timestamp" field.
func tAt(line string, at time.Time) string {
	var m map[string]any
	json.Unmarshal([]byte(line), &m)
	m["timestamp"] = at.UTC().Format(time.RFC3339Nano)
	b, _ := json.Marshal(m)
	return string(b)
}

// A session that was already running when the kit was installed: its first record entry is the ConfigChange the
// install itself caused. Its tool calls from before that moment were never the kit's to see: they are not gaps, and
// doctor says how many it did not check (a pilot install, 11 Nov: fifteen sessions on a shared workspace showed "N of N tool
// calls never reached the PreToolUse hook", each record holding one config_change).
func TestHeartbeatCallsBeforeTheKitAreNoGap(t *testing.T) {
	s, settings, _ := doctorEnv(t)
	proj := filepath.Join(os.Getenv("CLAUDE_CONFIG_DIR"), "projects", "-x")
	os.MkdirAll(proj, 0o700)
	before, after := time.Now().Add(-time.Hour), time.Now().Add(time.Minute)
	tp := writeTranscript(t, proj,
		tAt(tUse("toolu_old1", "Bash", false), before), tAt(tResult("toolu_old1", false), before),
		tAt(tUse("toolu_old2", "Read", false), before), tAt(tResult("toolu_old2", false), before),
		tAt(tUse("toolu_new1", "Bash", false), after), tAt(tResult("toolu_new1", false), after),
		tAt(tUse("toolu_new2", "Bash", false), after), tAt(tResult("toolu_new2", false), after))
	fire(t, s, "ConfigChange", map[string]any{"source": "user_settings", "file_path": settings})
	call(t, s, "toolu_new1", "Bash")
	result(t, s, "toolu_new1", "Bash")
	fire(t, s, "SessionEnd", map[string]any{"reason": "exit", "transcript_path": tp})
	gs := gapsOf(entries(t, s, "1111"))
	if len(gs) != 2 || !strings.Contains(gs[0], "1 of 2 tool calls") || !strings.Contains(gs[0], "toolu_new2 (Bash)") ||
		!strings.Contains(gs[1], "1 of 2 tool results") {
		t.Fatalf("gaps %q (want only toolu_new2, out of the 2 calls made after the kit's first entry)", gs)
	}
	out := texts(Doctor(s, settings, "", time.Now()))
	if !strings.Contains(out, "note: 2 tool calls in Claude Code's transcript came before the hooks were installed") {
		t.Fatalf("the calls before the kit are not named as unchecked:\n%s", out)
	}
}

// A call the kit recorded is checked, whatever its transcript time. With no install time known (hooks wired by hand),
// the line falls back to the session's first entry, and that entry can be the PreToolUse of a call Claude Code wrote
// to the transcript a moment earlier: it must count as a seen call, not as one from before the kit.
func TestHeartbeatRecordedCallIsNeverBefore(t *testing.T) {
	s := store(t)
	now := time.Now()
	tp := writeTranscript(t, t.TempDir(),
		tAt(tUse("toolu_a", "Bash", false), now.Add(-time.Second)), tAt(tResult("toolu_a", false), now.Add(time.Minute)))
	call(t, s, "toolu_a", "Bash")
	result(t, s, "toolu_a", "Bash")
	_, c := heartbeat(s, entries(t, s, "1111"), hbSession, tp, now, false)
	if c.before != 0 || c.calls != 1 || c.missCalls != 0 || c.results != 1 || c.missResults != 0 {
		t.Fatalf("coverage %+v (want the recorded call checked: 1 call, 1 result, nothing before, nothing missed)", c)
	}
}

// A heartbeat gap an earlier check wrote (the record is append-only) that the same transcript, checked now, no longer
// shows: doctor names it as explained, in a note, not as a problem. The record keeps it. A gap the check still finds
// stays a problem.
func TestDoctorEarlierHeartbeatGapExplainedNow(t *testing.T) {
	s, settings, _ := doctorEnv(t)
	proj := filepath.Join(os.Getenv("CLAUDE_CONFIG_DIR"), "projects", "-x")
	os.MkdirAll(proj, 0o700)
	before := time.Now().Add(-time.Hour)
	writeTranscript(t, proj, tAt(tUse("toolu_old", "Bash", false), before), tAt(tResult("toolu_old", false), before))
	fire(t, s, "ConfigChange", map[string]any{"source": "user_settings", "file_path": settings})
	old := []record.Entry{
		{Agent: Agent, SessionID: hbSession, Kind: record.KindCollectionGap, TSAgent: time.Now().UTC(),
			Summary: "heartbeat: 1 of 1 tool calls in Claude Code's transcript never reached the PreToolUse hook (first: toolu_old (Bash))"},
		{Agent: Agent, SessionID: hbSession, Kind: record.KindCollectionGap, TSAgent: time.Now().UTC(), Summary: "own keys not checked: unreadable"},
	}
	if err := s.Append(hbSession, old, nil); err != nil {
		t.Fatal(err)
	}
	out := texts(Doctor(s, settings, "", time.Now()))
	if !strings.Contains(out, "note: 1 heartbeat gap(s) in the record were written by an earlier check") {
		t.Fatalf("the explained gap is not named as explained:\n%s", out)
	}
	if strings.Contains(out, "never reached the PreToolUse") {
		t.Fatalf("the explained gap is still reported as a problem:\n%s", out)
	}
	if !strings.Contains(out, "problem: 1 gap(s) in the record: own keys not checked") {
		t.Fatalf("a gap that is not the heartbeat's must stay a problem:\n%s", out)
	}
	if gs := gapsOf(entries(t, s, "1111")); len(gs) != 2 {
		t.Fatalf("the record must keep both gaps: %q", gs)
	}

	// A transcript that now holds no tool call at all (emptied, or replaced) explains nothing: the gap stays a problem.
	s2, settings2, _ := doctorEnv(t)
	proj2 := filepath.Join(os.Getenv("CLAUDE_CONFIG_DIR"), "projects", "-y")
	os.MkdirAll(proj2, 0o700)
	writeTranscript(t, proj2, `{"type":"user","message":{"role":"user","content":"hello"}}`)
	fire(t, s2, "ConfigChange", map[string]any{"source": "user_settings", "file_path": settings2})
	if err := s2.Append(hbSession, old[:1], nil); err != nil {
		t.Fatal(err)
	}
	if out := texts(Doctor(s2, settings2, "", time.Now())); !strings.Contains(out, "problem: 1 gap(s) in the record: heartbeat: 1 of 1 tool calls") {
		t.Fatalf("a transcript with no tool calls explained an earlier gap:\n%s", out)
	}
}

// The line is the install, not the session's first entry: a call made after the hooks were installed that no hook
// recorded is a miss, even when it came before the session's first entry (the hooks were there and did not run, e.g.
// their binary was missing for a while).
func TestHeartbeatCallsAfterInstallBeforeFirstEntryAreGaps(t *testing.T) {
	s := store(t)
	cfg := t.TempDir()
	t.Setenv("CLAUDE_CONFIG_DIR", cfg)
	bin := filepath.Join(t.TempDir(), "onedroid")
	os.WriteFile(bin, []byte("#!/bin/sh\n"), 0o755)
	now := time.Now()
	if _, err := InstallClaude(s, filepath.Join(cfg, "settings.json"), bin, now.Add(-2*time.Hour)); err != nil {
		t.Fatal(err)
	}
	tp := writeTranscript(t, t.TempDir(),
		tAt(tUse("toolu_pre", "Bash", false), now.Add(-3*time.Hour)), tAt(tResult("toolu_pre", false), now.Add(-3*time.Hour)),
		tAt(tUse("toolu_lost", "Bash", false), now.Add(-time.Hour)), tAt(tResult("toolu_lost", false), now.Add(-time.Hour)),
		tAt(tUse("toolu_seen", "Bash", false), now.Add(time.Minute)), tAt(tResult("toolu_seen", false), now.Add(time.Minute)))
	fire(t, s, "SessionStart", map[string]any{"source": "startup"})
	call(t, s, "toolu_seen", "Bash")
	result(t, s, "toolu_seen", "Bash")
	fire(t, s, "SessionEnd", map[string]any{"reason": "exit", "transcript_path": tp})
	gs := gapsOf(entries(t, s, "1111"))
	if len(gs) != 2 || !strings.Contains(gs[0], "1 of 2 tool calls") || !strings.Contains(gs[0], "toolu_lost (Bash)") {
		t.Fatalf("gaps %q (want toolu_lost, made after the install, as a miss; toolu_pre, before it, not counted)", gs)
	}
}

// Doctor on a live session: a call Claude Code has written but whose PreToolUse has not run yet (waiting on a
// permission prompt: 62 s seen on 9581905c, 11 Nov, where doctor wrote a false gap into another session's record) is
// in flight, not missed. So is a result whose PostToolUse is not recorded yet, for resultGrace. Once the session ends,
// or the result is older than that, the same lines are judged.
func TestDoctorInFlightInOpenSessionIsNoGap(t *testing.T) {
	s, settings, _ := doctorEnv(t)
	proj := filepath.Join(os.Getenv("CLAUDE_CONFIG_DIR"), "projects", "-x")
	os.MkdirAll(proj, 0o700)
	now := time.Now()
	tp := writeTranscript(t, proj,
		tAt(tUse("toolu_done", "Bash", false), now.Add(time.Second)), tAt(tResult("toolu_done", false), now.Add(2*time.Second)),
		tAt(tUse("toolu_ran", "Bash", false), now.Add(3*time.Second)), tAt(tResult("toolu_ran", false), now.Add(4*time.Second)),
		tAt(tUse("toolu_waiting", "Bash", false), now.Add(5*time.Second)))
	fire(t, s, "SessionStart", map[string]any{"source": "startup"})
	call(t, s, "toolu_done", "Bash")
	result(t, s, "toolu_done", "Bash")
	call(t, s, "toolu_ran", "Bash") // its PostToolUse has not been recorded yet
	if out := texts(Doctor(s, settings, "", now.Add(10*time.Second))); strings.Contains(out, "never reached") {
		t.Fatalf("an in-flight call or a fresh result was reported:\n%s", out)
	}
	if gs := gapsOf(entries(t, s, "1111")); len(gs) != 0 {
		t.Fatalf("doctor wrote a gap for an in-flight call: %q", gs)
	}
	// Ten minutes on, the result's PostToolUse still is not there: now it is a miss. The waiting call still has no result.
	out := texts(Doctor(s, settings, "", now.Add(10*time.Minute)))
	if !strings.Contains(out, "1 of 2 tool results") || strings.Contains(out, "tool calls in Claude Code's transcript never reached") {
		t.Fatalf("want only toolu_ran's result as missed, the waiting call still in flight:\n%s", out)
	}
	// At SessionEnd everything is judged: the call that never got a PreToolUse is a miss.
	fire(t, s, "SessionEnd", map[string]any{"reason": "exit", "transcript_path": tp})
	if gs := gapsOf(entries(t, s, "1111")); !strings.Contains(strings.Join(gs, "|"), "1 of 3 tool calls") {
		t.Fatalf("the call with no PreToolUse is not a miss at SessionEnd: %q", gs)
	}
}

// In an open session, a recent call that already has its result in the transcript but no PreToolUse recorded is a
// miss: the result proves the hook should have run.
func TestDoctorAnsweredCallInOpenSessionIsJudged(t *testing.T) {
	s, settings, _ := doctorEnv(t)
	proj := filepath.Join(os.Getenv("CLAUDE_CONFIG_DIR"), "projects", "-x")
	os.MkdirAll(proj, 0o700)
	now := time.Now()
	writeTranscript(t, proj,
		tAt(tUse("toolu_a", "Bash", false), now.Add(time.Second)), tAt(tResult("toolu_a", false), now.Add(2*time.Second)),
		tAt(tUse("toolu_skipped", "Bash", false), now.Add(3*time.Second)), tAt(tResult("toolu_skipped", false), now.Add(4*time.Second)))
	fire(t, s, "SessionStart", map[string]any{"source": "startup"})
	call(t, s, "toolu_a", "Bash")
	result(t, s, "toolu_a", "Bash")
	if out := texts(Doctor(s, settings, "", now.Add(10*time.Second))); !strings.Contains(out, "1 of 2 tool calls") || !strings.Contains(out, "toolu_skipped (Bash)") {
		t.Fatalf("an answered call with no PreToolUse in an open session is not a miss:\n%s", out)
	}
}

// An open session gone quiet is not paused on a prompt: its unanswered call dated over StaleAfter ago is a miss.
func TestDoctorQuietOpenSessionHasNothingInFlight(t *testing.T) {
	s := store(t)
	cfg := t.TempDir()
	t.Setenv("CLAUDE_CONFIG_DIR", cfg)
	bin := filepath.Join(t.TempDir(), "onedroid")
	os.WriteFile(bin, []byte("#!/bin/sh\n"), 0o755)
	settings := filepath.Join(cfg, "settings.json")
	if _, err := InstallClaude(s, settings, bin, time.Now().Add(-72*time.Hour)); err != nil {
		t.Fatal(err)
	}
	proj := filepath.Join(cfg, "projects", "-x")
	os.MkdirAll(proj, 0o700)
	old := time.Now().Add(-48 * time.Hour)
	writeTranscript(t, proj,
		tAt(tUse("toolu_a", "Bash", false), old), tAt(tResult("toolu_a", false), old.Add(time.Second)),
		tAt(tUse("toolu_lost", "Bash", false), old.Add(2*time.Second)))
	fire(t, s, "SessionStart", map[string]any{"source": "startup"})
	call(t, s, "toolu_a", "Bash")
	result(t, s, "toolu_a", "Bash")
	if out := texts(Doctor(s, settings, "", time.Now())); !strings.Contains(out, "1 of 2 tool calls") {
		t.Fatalf("a quiet open session's unanswered call is not a miss:\n%s", out)
	}
}

// An ended session is judged in full by doctor too: a call with no result and no PreToolUse is a miss, not in flight
// (here the SessionEnd carried no transcript path, so the heartbeat at the end could not run).
func TestDoctorEndedSessionHasNothingInFlight(t *testing.T) {
	s, settings, _ := doctorEnv(t)
	proj := filepath.Join(os.Getenv("CLAUDE_CONFIG_DIR"), "projects", "-x")
	os.MkdirAll(proj, 0o700)
	now := time.Now()
	writeTranscript(t, proj,
		tAt(tUse("toolu_a", "Bash", false), now.Add(time.Second)), tAt(tResult("toolu_a", false), now.Add(2*time.Second)),
		tAt(tUse("toolu_lost", "Bash", false), now.Add(3*time.Second)))
	fire(t, s, "SessionStart", map[string]any{"source": "startup"})
	call(t, s, "toolu_a", "Bash")
	result(t, s, "toolu_a", "Bash")
	fire(t, s, "SessionEnd", map[string]any{"reason": "exit"})
	if out := texts(Doctor(s, settings, "", now.Add(10*time.Second))); !strings.Contains(out, "1 of 2 tool calls") {
		t.Fatalf("an ended session's call with no PreToolUse is not a miss:\n%s", out)
	}
}

// A call Claude Code marks as never run (toolDenialKind: a hook's refusal, an interruption, a cancellation) has no
// PostToolUse, by design, even when the refusal's text lacks the "PreToolUse:<Tool> hook error:" prefix (11 Nov:
// a dispatch hook's refusal of an Agent call in 29a7867e and a431adcc read only "dispatch-gate: no PROMISE clause …").
func TestHeartbeatToolDenialIsNoGap(t *testing.T) {
	denied := func(id, kind, text string) string {
		b, _ := json.Marshal(map[string]any{"type": "user", "toolDenialKind": kind,
			"permissionDecision": map[string]any{"decision": "reject", "source": "hook", "reasonCode": "hook:PreToolUse"},
			"message": map[string]any{"role": "user", "content": []any{
				map[string]any{"type": "tool_result", "tool_use_id": id, "is_error": true, "content": text}}}})
		return string(b)
	}
	s := store(t)
	tp := writeTranscript(t, t.TempDir(),
		tUse("toolu_agent", "Agent", false), denied("toolu_agent", "permission-rule", "dispatch-gate: no PROMISE clause"),
		tUse("toolu_int", "Bash", false), denied("toolu_int", "interrupted", "[Tool call interrupted: the session ended before it ran]"))
	fire(t, s, "SessionStart", map[string]any{"source": "startup"})
	call(t, s, "toolu_agent", "Agent")
	call(t, s, "toolu_int", "Bash")
	fire(t, s, "SessionEnd", map[string]any{"reason": "exit", "transcript_path": tp})
	if gs := gapsOf(entries(t, s, "1111")); len(gs) != 0 {
		t.Fatalf("calls Claude Code marks as never run were counted as missed results: %q", gs)
	}
	// The same text without Claude Code's marker is a real result that no PostToolUse recorded.
	s2 := store(t)
	b, _ := json.Marshal(map[string]any{"type": "user", "message": map[string]any{"role": "user", "content": []any{
		map[string]any{"type": "tool_result", "tool_use_id": "toolu_agent", "is_error": true, "content": "dispatch-gate: no PROMISE clause"}}}})
	tp2 := writeTranscript(t, t.TempDir(), tUse("toolu_agent", "Agent", false), string(b))
	fire(t, s2, "SessionStart", map[string]any{"source": "startup"})
	call(t, s2, "toolu_agent", "Agent")
	fire(t, s2, "SessionEnd", map[string]any{"reason": "exit", "transcript_path": tp2})
	if gs := gapsOf(entries(t, s2, "1111")); len(gs) != 1 {
		t.Fatalf("an unmarked result with no PostToolUse was excused: %q", gs)
	}
}

// A session whose SessionEnd never fired gets the heartbeat from doctor, written into its
// record once however often doctor runs.
func TestDoctorHeartbeatForUnendedSession(t *testing.T) {
	s, settings, _ := doctorEnv(t)
	proj := filepath.Join(os.Getenv("CLAUDE_CONFIG_DIR"), "projects", "-x")
	os.MkdirAll(proj, 0o700)
	writeTranscript(t, proj, tUse("toolu_a", "Bash", false), tResult("toolu_a", false),
		tUse("toolu_b", "Bash", false), tResult("toolu_b", false))
	fire(t, s, "SessionStart", map[string]any{"source": "startup"})
	call(t, s, "toolu_a", "Bash")
	result(t, s, "toolu_a", "Bash")
	for i := 0; i < 2; i++ {
		out := texts(Doctor(s, settings, "", time.Now()))
		if !strings.Contains(out, "1 of 2 tool calls") {
			t.Fatalf("run %d:\n%s", i, out)
		}
	}
	if gs := gapsOf(entries(t, s, "1111")); len(gs) != 2 {
		t.Fatalf("gaps in the record %q (want the calls gap and the results gap, once each)", gs)
	}
}

// A session whose transcript is gone is said to be unchecked, not passed as fine.
func TestDoctorNoTranscriptIsANote(t *testing.T) {
	s, settings, _ := doctorEnv(t)
	fire(t, s, "SessionStart", map[string]any{"source": "startup"})
	r := Doctor(s, settings, "", time.Now())
	if len(r.Findings) != 1 || r.Findings[0].Severity != "note" || !strings.Contains(r.Findings[0].Text, "not checked") || r.Problems() {
		t.Fatalf("findings:\n%s", texts(r))
	}
}

// The OpenShell retest of 17 Nov: a gateway restart left Claude Code's transcript 0 bytes while the kit's record
// was whole, and doctor said the record matched the transcript. An empty transcript beside a recorded conversation
// is named; one beside a session with no conversation is not.
func TestDoctorEmptyTranscriptIsNamed(t *testing.T) {
	s, settings, _ := doctorEnv(t)
	proj := filepath.Join(os.Getenv("CLAUDE_CONFIG_DIR"), "projects", "-x")
	os.MkdirAll(proj, 0o700)
	os.WriteFile(filepath.Join(proj, hbSession+".jsonl"), nil, 0o600)
	fire(t, s, "SessionStart", map[string]any{"source": "startup"})
	if out := texts(Doctor(s, settings, "", time.Now())); strings.Contains(out, "is empty") {
		t.Fatalf("an empty transcript beside no conversation was named:\n%s", out)
	}
	call(t, s, "toolu_a", "Bash")
	result(t, s, "toolu_a", "Bash")
	r := Doctor(s, settings, "", time.Now())
	out := texts(r)
	if !strings.Contains(out, "transcript for it is empty") || len(r.Findings) == 0 {
		t.Fatalf("an empty transcript beside a recorded conversation is not named:\n%s", out)
	}
	if r.Problems() {
		t.Errorf("an empty transcript is Claude Code's loss, a note, not a problem with the record:\n%s", out)
	}
}

// What could not be recorded even as a gap is shown.
func TestDoctorErrorsLog(t *testing.T) {
	s, settings, _ := doctorEnv(t)
	s.logError("PreToolUse", os.ErrPermission)
	if out := texts(Doctor(s, settings, "", time.Now())); !strings.Contains(out, "errors.log") {
		t.Fatalf("errors.log not reported:\n%s", out)
	}
}
