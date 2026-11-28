// SPDX-License-Identifier: Apache-2.0

package recorder

import (
	"bytes"
	"encoding/json"
	"path/filepath"
	"testing"
	"time"
)

// The sessions table shows the last prompt and the last reply (product decision, 22 Nov 2026). The reply
// is read back from the turn end's summary, so it must survive a message with ": " and " | " in
// it, and a turn end with no message must not blank the one before.
func TestSessionKeepsLastPromptAndReply(t *testing.T) {
	s := Store{Dir: filepath.Join(t.TempDir(), "valor")}
	const id = "cccccccc-0000-4000-8000-00000000000c"
	at := time.Date(2026, 11, 22, 9, 0, 0, 0, time.UTC)
	fire := func(event string, p map[string]any) {
		p["session_id"], p["hook_event_name"] = id, event
		b, _ := json.Marshal(p)
		at = at.Add(time.Minute)
		Hook(s, event, bytes.NewReader(b), at)
	}
	fire("SessionStart", map[string]any{"source": "startup"})
	fire("UserPromptSubmit", map[string]any{"prompt": "first"})
	fire("Stop", map[string]any{"last_assistant_message": "Result: ok | next: deploy"})
	fire("UserPromptSubmit", map[string]any{"prompt": "second: with a colon"})
	fire("Stop", map[string]any{})
	ss, err := Find(s, id)
	if err != nil {
		t.Fatal(err)
	}
	if ss.LastPrompt != "second: with a colon" {
		t.Errorf("LastPrompt = %q", ss.LastPrompt)
	}
	if ss.LastReply != "Result: ok | next: deploy" {
		t.Errorf("LastReply = %q", ss.LastReply)
	}
}

func TestReplyOf(t *testing.T) {
	for in, want := range map[string]string{
		"turn ended | verdict: 1 claim(s), 0 contradicted, 0 not checkable | claims: none: Done: all good": "Done: all good",
		"turn ended | verdict: 1 claim(s), 0 contradicted: hi":                                             "hi",
		"turn ended: plain": "plain",
		"turn ended":        "",
		"turn ended | verdict: 0 claim(s), 0 contradicted":       "",
		"prompt: not a turn end":                                 "",
		"turn ended | claims: 2 🟢 1 🟠: line one\nline two: more": "line one\nline two: more",
	} {
		if got := replyOf(in); got != want {
			t.Errorf("replyOf(%q) = %q, want %q", in, got, want)
		}
	}
}
