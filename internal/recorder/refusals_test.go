// SPDX-License-Identifier: Apache-2.0

package recorder

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/OneDro1d/onedroid-indie/record"
)

// Michal's d67 A (14 Dec): a refusal Claude Code tells no hook about (a deny rule, a "No" in the permission dialog,
// another hook's block) left the record with a call that started and never ended. Claude Code's transcript has it. At
// the turn's end (Stop) and at SessionEnd the kit reads it there and writes a permission_denied entry for it, marked as
// read from the transcript after the fact: once per call, and never for a call the record already has an answer for.

// tRefused is Claude Code's refusal line. kind "" leaves toolDenialKind out (older Claude Code); tur is the toolUseResult
// string Claude Code writes beside it.
func tRefused(id, kind, content, tur string, at time.Time) string {
	m := map[string]any{"type": "user", "timestamp": at.UTC().Format(time.RFC3339Nano), "toolUseResult": tur,
		"message": map[string]any{"role": "user", "content": []any{
			map[string]any{"type": "tool_result", "tool_use_id": id, "is_error": true, "content": content}}}}
	if kind != "" {
		m["toolDenialKind"] = kind
	}
	b, _ := json.Marshal(m)
	return string(b)
}

func deniedOf(es []record.Entry) []record.Entry {
	var out []record.Entry
	for _, e := range es {
		if e.Kind == record.KindPermissionDenied {
			out = append(out, e)
		}
	}
	return out
}

func TestRefusalsFromTheTranscriptAreRecordedAtStop(t *testing.T) {
	at := time.Date(2026, 12, 14, 22, 0, 0, 0, time.UTC)
	deny := "Permission to use Bash with command git push --force origin main has been denied."
	dialog := "The user doesn't want to proceed with this tool use. The tool use was rejected."
	hook := "PreToolUse:Bash hook error: blocked by the team's push policy"
	for _, c := range []struct {
		name, kind, content, tur, want string
	}{
		{"deny rule", "permission-rule", deny, "Error: " + deny, "permission-rule"},
		{"dialog No", "user-rejected", dialog, "User rejected tool use", "user-rejected"},
		{"older Claude Code, dialog No", "", dialog, "User rejected tool use", "dialog-no"},
		{"older Claude Code, other hook", "", hook, "Error: " + hook, "hook-block"},
	} {
		s := store(t)
		tp := writeTranscript(t, t.TempDir(), tUse("toolu_p", "Bash", false), tRefused("toolu_p", c.kind, c.content, c.tur, at))
		fire(t, s, "SessionStart", map[string]any{"source": "startup"})
		call(t, s, "toolu_p", "Bash")
		fire(t, s, "Stop", map[string]any{"last_assistant_message": "Pushed the fix to main.", "transcript_path": tp})
		ds := deniedOf(entries(t, s, "1111"))
		if len(ds) != 1 {
			t.Errorf("%s: want 1 permission_denied entry, got %d", c.name, len(ds))
			continue
		}
		d := ds[0]
		if d.ToolUseID != "toolu_p" || d.ToolName != "Bash" || !d.TSAgent.Equal(at) {
			t.Errorf("%s: entry %+v", c.name, d)
		}
		for _, w := range []string{"refused before it ran", "kind=" + c.want, "read from the transcript after the fact"} {
			if !strings.Contains(d.Summary, w) {
				t.Errorf("%s: summary %q lacks %q", c.name, d.Summary, w)
			}
		}
		if !strings.Contains(d.Summary, strings.SplitN(c.content, " ", 4)[0]) {
			t.Errorf("%s: summary %q lacks the reason", c.name, d.Summary)
		}
		// The turn-end check reads the same refusal: the push is contradicted, not "exit code not in the transcript".
		var stop string
		for _, e := range entries(t, s, "1111") {
			if strings.HasPrefix(e.Summary, "turn ended") {
				stop = e.Summary
			}
		}
		if !strings.Contains(stop, "1 contradicted") {
			t.Errorf("%s: Stop summary %q", c.name, stop)
		}
		// SessionEnd reads the transcript again: the refusal is not written twice.
		fire(t, s, "SessionEnd", map[string]any{"reason": "exit", "transcript_path": tp})
		if n := len(deniedOf(entries(t, s, "1111"))); n != 1 {
			t.Errorf("%s: after SessionEnd %d permission_denied entries", c.name, n)
		}
		if gs := gapsOf(entries(t, s, "1111")); len(gs) != 0 {
			t.Errorf("%s: gaps %q", c.name, gs)
		}
	}
}

// SessionEnd alone (the person quit mid-turn, so no Stop) records it too.
func TestRefusalsFromTheTranscriptAreRecordedAtSessionEnd(t *testing.T) {
	s := store(t)
	deny := "Permission to use Bash with command git push --force origin main has been denied."
	tp := writeTranscript(t, t.TempDir(), tUse("toolu_q", "Bash", false), tRefused("toolu_q", "permission-rule", deny, "Error: "+deny, time.Now()))
	fire(t, s, "SessionStart", map[string]any{"source": "startup"})
	call(t, s, "toolu_q", "Bash")
	fire(t, s, "SessionEnd", map[string]any{"reason": "exit", "transcript_path": tp})
	if ds := deniedOf(entries(t, s, "1111")); len(ds) != 1 || !strings.Contains(ds[0].Summary, "kind=permission-rule") {
		t.Fatalf("permission_denied entries %+v", ds)
	}
}

// Not refusals: a call that may have taken effect (interrupted, cancelled), Claude Code's own validation refusal (a
// <tool_use_error>: no hook fired, doctor already notes it), a call whose answer the record already has (auto mode's
// PermissionDenied, a PostToolUse), the kit's own refusal, and refusal words in a result Claude Code did not mark.
func TestWhatIsNotRecordedAsARefusal(t *testing.T) {
	at := time.Now()
	deny := "Permission to use Bash with command rm -rf build has been denied."
	ran := func(id, text string) string {
		b, _ := json.Marshal(map[string]any{"type": "user", "toolUseResult": map[string]any{"stdout": text},
			"message": map[string]any{"role": "user", "content": []any{
				map[string]any{"type": "tool_result", "tool_use_id": id, "is_error": true, "content": text}}}})
		return string(b)
	}
	s := store(t)
	tp := writeTranscript(t, t.TempDir(),
		tUse("toolu_i", "Bash", false), tRefused("toolu_i", "interrupted", "[Tool call interrupted: outcome unknown]", "[Tool call interrupted]", at),
		tUse("toolu_c", "Bash", false), tRefused("toolu_c", "cancelled", "Cancelled", "Cancelled", at),
		tUse("toolu_v", "Edit", false), tRefused("toolu_v", "", "<tool_use_error>String to replace not found in file.</tool_use_error>", "Error: String to replace not found in file.", at),
		tUse("toolu_a", "Bash", false), tRefused("toolu_a", "permission-rule", deny, "Error: "+deny, at),
		tUse("toolu_w", "Bash", false), ran("toolu_w", "PreToolUse:Bash hook error: quoted in a log"),
		tUse("toolu_s", "Bash", true), tRefused("toolu_s", "permission-rule", deny, "Error: "+deny, at))
	fire(t, s, "SessionStart", map[string]any{"source": "startup"})
	call(t, s, "toolu_i", "Bash")
	call(t, s, "toolu_c", "Bash")
	call(t, s, "toolu_a", "Bash")
	fire(t, s, "PermissionDenied", map[string]any{"tool_name": "Bash", "tool_use_id": "toolu_a", "reason": "auto mode"})
	call(t, s, "toolu_w", "Bash")
	result(t, s, "toolu_w", "Bash")
	fire(t, s, "Stop", map[string]any{"last_assistant_message": "done", "transcript_path": tp})
	fire(t, s, "SessionEnd", map[string]any{"reason": "exit", "transcript_path": tp})
	ds := deniedOf(entries(t, s, "1111"))
	if len(ds) != 1 || strings.Contains(ds[0].Summary, "transcript") {
		t.Fatalf("only auto mode's own PermissionDenied entry is wanted, got %+v", ds)
	}
}

// trilix's gate of #209 (mutants that no row caught).
const gateDeny = "Permission to use Bash with command git push origin main has been denied."

// Every hook payload carries transcript_path: only Stop and SessionEnd read the transcript for refusals, never a tool
// call's or a prompt's hook (that would read up to 64 MiB on every call).
func TestRefusalsAreReadOnlyAtStopAndSessionEnd(t *testing.T) {
	s := store(t)
	tp := writeTranscript(t, t.TempDir(), tUse("toolu_e", "Bash", false), tRefused("toolu_e", "permission-rule", gateDeny, "Error: "+gateDeny, time.Now()))
	fire(t, s, "SessionStart", map[string]any{"source": "startup", "transcript_path": tp})
	fire(t, s, "UserPromptSubmit", map[string]any{"prompt": "push it", "transcript_path": tp})
	fire(t, s, "PreToolUse", map[string]any{"tool_name": "Bash", "tool_use_id": "toolu_e", "tool_input": map[string]any{"command": "git push origin main"}, "transcript_path": tp})
	fire(t, s, "PreToolUse", map[string]any{"tool_name": "Read", "tool_use_id": "toolu_r", "tool_input": map[string]any{"file_path": "/x"}, "transcript_path": tp})
	fire(t, s, "PostToolUse", map[string]any{"tool_name": "Read", "tool_use_id": "toolu_r", "tool_response": map[string]any{"content": "x"}, "transcript_path": tp})
	if ds := deniedOf(entries(t, s, "1111")); len(ds) != 0 {
		t.Fatalf("a refusal was read before the turn's end: %+v", ds)
	}
	fire(t, s, "Stop", map[string]any{"last_assistant_message": "done", "transcript_path": tp})
	if ds := deniedOf(entries(t, s, "1111")); len(ds) != 1 {
		t.Fatalf("at Stop: %+v", ds)
	}
}

// A call the kit refused itself is in the record already (its tool_call "refused …"): Claude Code's hook-error line for
// it gets no second entry.
func TestTheKitsOwnRefusalIsNotRecordedAgain(t *testing.T) {
	s := store(t)
	hookErr := "PreToolUse:Bash hook error: onedroid: a person paused this session"
	tp := writeTranscript(t, t.TempDir(), tUse("toolu_k", "Bash", false), tRefused("toolu_k", "permission-rule", hookErr, "Error: "+hookErr, time.Now()))
	fire(t, s, "SessionStart", map[string]any{"source": "startup"})
	if err := Pause(s, hbSession, "checking", time.Now()); err != nil {
		t.Fatal(err)
	}
	call(t, s, "toolu_k", "Bash")
	var refused bool
	for _, e := range entries(t, s, "1111") {
		refused = refused || e.ToolUseID == "toolu_k" && e.Kind == record.KindToolCall && strings.HasPrefix(e.Summary, "refused")
	}
	if !refused {
		t.Fatal("the kit did not refuse the call: the row tests nothing")
	}
	fire(t, s, "Stop", map[string]any{"last_assistant_message": "done", "transcript_path": tp})
	if ds := deniedOf(entries(t, s, "1111")); len(ds) != 0 {
		t.Fatalf("the kit's own refusal was recorded again: %+v", ds)
	}
}

// A call the record already answered with a PostToolUse gets no entry, whatever its transcript line looks like.
func TestAnAnsweredCallGetsNoRefusalEntry(t *testing.T) {
	s := store(t)
	tp := writeTranscript(t, t.TempDir(), tUse("toolu_d", "Bash", false), tRefused("toolu_d", "permission-rule", gateDeny, "Error: "+gateDeny, time.Now()))
	fire(t, s, "SessionStart", map[string]any{"source": "startup"})
	call(t, s, "toolu_d", "Bash")
	result(t, s, "toolu_d", "Bash")
	fire(t, s, "Stop", map[string]any{"last_assistant_message": "done", "transcript_path": tp})
	if ds := deniedOf(entries(t, s, "1111")); len(ds) != 0 {
		t.Fatalf("an answered call got a refusal entry: %+v", ds)
	}
}

// The same refusal line twice in one transcript is one entry.
func TestARepeatedRefusalLineIsOneEntry(t *testing.T) {
	s := store(t)
	line := tRefused("toolu_2", "permission-rule", gateDeny, "Error: "+gateDeny, time.Now())
	tp := writeTranscript(t, t.TempDir(), tUse("toolu_2", "Bash", false), line, line)
	fire(t, s, "SessionStart", map[string]any{"source": "startup"})
	call(t, s, "toolu_2", "Bash")
	fire(t, s, "Stop", map[string]any{"last_assistant_message": "done", "transcript_path": tp})
	if ds := deniedOf(entries(t, s, "1111")); len(ds) != 1 {
		t.Fatalf("want 1 entry, got %d: %+v", len(ds), ds)
	}
}
