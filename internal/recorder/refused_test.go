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

// tResultText is a user tool_result line with the given content (a string, or a list of content blocks).
func tResultText(id string, isErr bool, content any) string {
	b, _ := json.Marshal(map[string]any{"type": "user", "message": map[string]any{
		"role": "user", "content": []any{map[string]any{"type": "tool_result", "tool_use_id": id, "content": content, "is_error": isErr}}}})
	return string(b)
}

const editRefusal = "<tool_use_error>String to replace not found in file.\nString: foo</tool_use_error>"

// A call Claude Code refused before it ran (its result is a <tool_use_error>) has no hook event because nothing ran:
// counted apart, not a gap, and nothing is written into the record for it.
func TestHeartbeatRefusedCallIsNotAGap(t *testing.T) {
	for name, content := range map[string]any{
		"string": editRefusal,
		"blocks": []any{map[string]any{"type": "text", "text": editRefusal}},
		// an MCP tool that is not loaded, in the shape Claude Code writes it
		"mcp": "<tool_use_error>Error: No such tool available: mcp__example__tool</tool_use_error>",
	} {
		t.Run(name, func(t *testing.T) {
			s, settings, _ := doctorEnv(t)
			proj := filepath.Join(os.Getenv("CLAUDE_CONFIG_DIR"), "projects", "-x")
			os.MkdirAll(proj, 0o700)
			writeTranscript(t, proj, tUse("toolu_e", "Edit", false), tResultText("toolu_e", true, content))
			fire(t, s, "SessionStart", map[string]any{"source": "startup"})
			fire(t, s, "SessionEnd", map[string]any{"reason": "exit"})
			before := len(entries(t, s, "1111"))
			out := texts(Doctor(s, settings, "", time.Now()))
			es := entries(t, s, "1111")
			if len(es) != before {
				t.Errorf("doctor wrote %d entr(ies) into the record for a refused call", len(es)-before)
			}
			if gs := gapsOf(es); len(gs) != 0 {
				t.Fatalf("gaps %q", gs)
			}
			if !strings.Contains(out, "1 tool call(s) refused by Claude Code before they ran (not gaps)") {
				t.Fatalf("doctor did not show the refused call apart:\n%s", out)
			}
			if strings.Contains(out, "never reached") || strings.Contains(out, "gap(s) in the record") {
				t.Fatalf("doctor reported a gap:\n%s", out)
			}
		})
	}
}

// The same call with an ordinary result and no hook event ran, so it is still a gap. An ordinary error result that is
// not a <tool_use_error>, or one that only mentions the tag, is not a refusal either.
func TestHeartbeatRanCallWithoutHookIsStillAGap(t *testing.T) {
	for name, res := range map[string]string{
		"ok":            tResultText("toolu_e", false, "The file has been updated."),
		"ordinaryError": tResultText("toolu_e", true, "Error: exit status 1"),
		"mentions":      tResultText("toolu_e", false, "grep found: <tool_use_error> in a log"),
	} {
		t.Run(name, func(t *testing.T) {
			s, settings, _ := doctorEnv(t)
			proj := filepath.Join(os.Getenv("CLAUDE_CONFIG_DIR"), "projects", "-x")
			os.MkdirAll(proj, 0o700)
			writeTranscript(t, proj, tUse("toolu_e", "Edit", false), res)
			fire(t, s, "SessionStart", map[string]any{"source": "startup"})
			fire(t, s, "SessionEnd", map[string]any{"reason": "exit"})
			out := texts(Doctor(s, settings, "", time.Now()))
			if !strings.Contains(out, "1 of 1 tool calls") {
				t.Fatalf("a call that ran with no hook event was not reported as a gap:\n%s", out)
			}
			if gs := gapsOf(entries(t, s, "1111")); len(gs) != 2 {
				t.Errorf("gaps in the record %q (want the calls gap and the results gap, as before)", gs)
			}
			if strings.Contains(out, "refused by Claude Code") {
				t.Fatalf("a call that ran was shown as refused:\n%s", out)
			}
		})
	}
}

// A refused call that did get a PreToolUse event is not special-cased: its missing result is judged as before.
func TestHeartbeatRefusedCallWithHookEventIsNotSpecial(t *testing.T) {
	s := store(t)
	tp := writeTranscript(t, t.TempDir(), tUse("toolu_e", "Edit", false), tResultText("toolu_e", true, editRefusal))
	fire(t, s, "SessionStart", map[string]any{"source": "startup"})
	call(t, s, "toolu_e", "Edit")
	fire(t, s, "SessionEnd", map[string]any{"reason": "exit", "transcript_path": tp})
	gs := gapsOf(entries(t, s, "1111"))
	if len(gs) != 1 || !strings.Contains(gs[0], "1 of 1 tool results") {
		t.Fatalf("gaps %q (want the missing PostToolUse, as before)", gs)
	}
}
