// SPDX-License-Identifier: Apache-2.0

package recorder

// Follow-ups from the independent check, round 3, of PR #19.

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"
)

// B5: tool-input key names are redacted one by one, then joined, so a name after an assignment-shaped one is not
// swallowed into its marker.
func TestToolInputKeyNamesRedactedOneByOne(t *testing.T) {
	g := loadGuard(store(t))
	got := toolSummary("mcp__x__set", json.RawMessage(`{"api_key=Zq8vR2nWx7Lp4Ks9Tb3Hm":1,"zz":2}`), g.line)
	if !strings.HasSuffix(got, ", zz)") || strings.Contains(got, "Zq8vR2nWx7Lp4Ks9Tb3Hm") {
		t.Fatalf("toolSummary %q: want the second name kept after the first one's marker", got)
	}
}

// F6: the refusal a paused session's tool call gets shows the reason with the keys known now: an own key in a
// .paused file an older kit wrote (as typed), or a key registered after the pause, is hidden, and a raw credential
// too; a marker already in the reason keeps its name.
func TestPauseReasonHidesKeysKnownNow(t *testing.T) {
	s := store(t)
	if err := Pause(s, sess, "stop", time.Now()); err != nil {
		t.Fatal(err)
	}
	// what an older kit wrote: the reason as typed
	old := pauseState{PausedAt: time.Now().UTC(), PausedBy: "person",
		Reason: "key " + ownKeyV + " and AWS_ACCESS_KEY_ID=[REDACTED:aws-access-key-id] and token=" + fakeKey}
	b, _ := json.Marshal(old)
	if err := os.WriteFile(pausedPath(s, sess), b, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := AddKey(s, "work-token", ownKeyV, time.Now()); err != nil {
		t.Fatal(err)
	}
	out := string(answer(t, s, "PreToolUse", map[string]any{"tool_name": "Bash", "tool_input": map[string]any{"command": "ls"}}))
	if !strings.Contains(out, "paused") {
		t.Fatalf("not refused as paused: %s", out)
	}
	if strings.Contains(out, ownTail) || strings.Contains(out, fakeKey[4:]) {
		t.Fatalf("the refusal shows a secret: %s", out)
	}
	if !strings.Contains(out, "key [REDACTED:own-key] and AWS_ACCESS_KEY_ID=[REDACTED:aws-access-key-id]") {
		t.Fatalf("the refusal %s: want the own key hidden and the marker kept", out)
	}
}
