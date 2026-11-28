// SPDX-License-Identifier: Apache-2.0

package recorder

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/OneDro1d/onedroid-indie/internal/claims"
	"github.com/OneDro1d/onedroid-indie/record"
)

const claimRows = `{"id":"C-001","text":"the tests pass","kind":"process","evidence":[{"command":"go test ./...","output_sha256":"0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"}]}
{"id":"C-002","text":"no credential is in the record","kind":"negative","evidence":[{"record":"s1#12"}]}
{"id":"C-003","text":"one more","kind":"other","evidence":[{"file":"a.go","line":3}]}`

func claimsLines(t *testing.T, s Store) []ClaimsLine {
	t.Helper()
	ls, err := Claims(s, sess)
	if err != nil {
		t.Fatal(err)
	}
	return ls
}

func lastStop(t *testing.T, s Store) record.Entry {
	t.Helper()
	es := entries(t, s, sess)
	for i := len(es) - 1; i >= 0; i-- {
		if es[i].Kind == record.KindAssistantMessage {
			return es[i]
		}
	}
	t.Fatal("no Stop entry")
	return record.Entry{}
}

func TestClaimsBlockKeptAsWritten(t *testing.T) {
	s := store(t)
	answer(t, s, "SessionStart", map[string]any{"source": "startup"})
	answer(t, s, "PreToolUse", map[string]any{"tool_name": "Edit", "tool_input": map[string]any{"file_path": "a.go"}})
	msg := "Done, the parser is in.\n\n```onedroid-claims\n" + claimRows + "\n```"
	if out := answer(t, s, "Stop", map[string]any{"last_assistant_message": msg}); len(out) != 0 {
		t.Fatalf("Stop with a block printed %q", out)
	}
	ls := claimsLines(t, s)
	if len(ls) != 1 {
		t.Fatalf("claims lines: %+v", ls)
	}
	l := ls[0]
	sum := sha256.Sum256([]byte(claimRows))
	if !l.Found || l.Block == nil || *l.Block != claimRows || l.SHA256 != hex.EncodeToString(sum[:]) || l.Rows != 3 || l.Valid != 3 || l.Asked {
		t.Fatalf("line %+v", l)
	}
	stop := lastStop(t, s)
	if l.Sequence != stop.Sequence {
		t.Fatalf("the line names sequence %d, the Stop entry is %d", l.Sequence, stop.Sequence)
	}
	if !strings.Contains(stop.Summary, "claims: 3 (3 valid) in the claims block, block "+l.SHA256[:12]) {
		t.Fatalf("Stop summary %q", stop.Summary)
	}
	fi, err := os.Stat(claimsPath(s, sess))
	if err != nil || fi.Mode().Perm() != 0o600 {
		t.Fatalf("claims file %v %v", fi, err)
	}
}

func TestNoBlockIsRecordedNotFilledIn(t *testing.T) {
	s := store(t)
	answer(t, s, "PreToolUse", map[string]any{"tool_name": "Edit", "tool_input": map[string]any{"file_path": "a.go"}})
	// ask is off by default: nothing is printed even after work
	if out := answer(t, s, "Stop", map[string]any{"last_assistant_message": "All tests pass."}); len(out) != 0 {
		t.Fatalf("ask off, Stop printed %q", out)
	}
	ls := claimsLines(t, s)
	if len(ls) != 1 || ls[0].Found || ls[0].Block != nil || ls[0].SHA256 != "" || ls[0].Asked {
		t.Fatalf("line %+v", ls)
	}
	if !strings.Contains(lastStop(t, s).Summary, "claims: none") {
		t.Fatalf("summary %q", lastStop(t, s).Summary)
	}
}

func TestAskOnceAfterWork(t *testing.T) {
	s := store(t)
	c := LoadConfig(s)
	c.ClaimsAsk = true
	if err := SaveConfig(s, c); err != nil {
		t.Fatal(err)
	}
	answer(t, s, "UserPromptSubmit", map[string]any{"prompt": "fix it"})
	answer(t, s, "PreToolUse", map[string]any{"tool_name": "Bash", "tool_input": map[string]any{"command": "go test ./..."}})
	out := answer(t, s, "Stop", map[string]any{"last_assistant_message": "Fixed."})
	var a struct {
		Decision string `json:"decision"`
		Reason   string `json:"reason"`
	}
	if err := json.Unmarshal(out, &a); err != nil || a.Decision != "block" || a.Reason != claims.AskText {
		t.Fatalf("the ask: %q %v", out, err)
	}
	// the turn goes on; it ends again, still without a block: recorded, never asked twice
	if out := answer(t, s, "Stop", map[string]any{"last_assistant_message": "Fixed.", "stop_hook_active": true}); len(out) != 0 {
		t.Fatalf("asked twice: %q", out)
	}
	ls := claimsLines(t, s)
	if len(ls) != 2 || !ls[0].Asked || ls[0].AfterAsk || ls[1].Asked || !ls[1].AfterAsk || ls[1].Found {
		t.Fatalf("lines %+v", ls)
	}
	if !strings.Contains(lastStop(t, s).Summary, "claims: none after the ask") {
		t.Fatalf("summary %q", lastStop(t, s).Summary)
	}
	// after the ask, a block: kept, nothing printed
	answer(t, s, "UserPromptSubmit", map[string]any{"prompt": "again"})
	answer(t, s, "PreToolUse", map[string]any{"tool_name": "Write", "tool_input": map[string]any{"file_path": "b.go"}})
	answer(t, s, "Stop", map[string]any{"last_assistant_message": "Done."})
	if out := answer(t, s, "Stop", map[string]any{"last_assistant_message": "```onedroid-claims\n" + claimRows + "\n```", "stop_hook_active": true}); len(out) != 0 {
		t.Fatalf("Stop with a block after the ask printed %q", out)
	}
	ls = claimsLines(t, s)
	if l := ls[len(ls)-1]; !l.Found || !l.AfterAsk || l.Block == nil || *l.Block != claimRows {
		t.Fatalf("last line %+v", l)
	}
}

// With the machine-wide ask off, a session that turned the ask on for itself is asked after work; another
// session doing the same work is not.
func TestAskOnlyInTheSessionThatTurnedItOn(t *testing.T) {
	s := store(t)
	const mission, other = "3f1c2a9e-0000-4000-8000-0000000000aa", "3f1c2a9e-0000-4000-8000-0000000000bb"
	if err := SetSessionAsk(s, mission, true); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{mission, other} {
		answer(t, s, "UserPromptSubmit", map[string]any{"session_id": id, "prompt": "fix it"})
		answer(t, s, "PreToolUse", map[string]any{"session_id": id, "tool_name": "Edit", "tool_input": map[string]any{"file_path": "a.go"}})
	}
	if out := answer(t, s, "Stop", map[string]any{"session_id": mission, "last_assistant_message": "Fixed."}); !strings.Contains(string(out), `"decision":"block"`) {
		t.Fatalf("the mission session was not asked: %q", out)
	}
	if out := answer(t, s, "Stop", map[string]any{"session_id": other, "last_assistant_message": "Fixed."}); len(out) != 0 {
		t.Fatalf("another session was asked: %q", out)
	}
	if err := SetSessionAsk(s, mission, false); err != nil {
		t.Fatal(err)
	}
	answer(t, s, "UserPromptSubmit", map[string]any{"session_id": mission, "prompt": "again"})
	answer(t, s, "PreToolUse", map[string]any{"session_id": mission, "tool_name": "Write", "tool_input": map[string]any{"file_path": "b.go"}})
	if out := answer(t, s, "Stop", map[string]any{"session_id": mission, "last_assistant_message": "Done."}); len(out) != 0 {
		t.Fatalf("asked after the session turned it off: %q", out)
	}
	if err := SetSessionAsk(s, "../config", true); err == nil {
		t.Fatal("a session id that is a path must be refused")
	}
}

func TestNoAskWithoutWork(t *testing.T) {
	s := store(t)
	SaveConfig(s, Config{ClaimsAsk: true})
	// work before the last prompt does not count; a read is not work
	answer(t, s, "UserPromptSubmit", map[string]any{"prompt": "change it"})
	answer(t, s, "PreToolUse", map[string]any{"tool_name": "Edit", "tool_input": map[string]any{"file_path": "a.go"}})
	answer(t, s, "UserPromptSubmit", map[string]any{"prompt": "what does it do?"})
	answer(t, s, "PreToolUse", map[string]any{"tool_name": "Read", "tool_input": map[string]any{"file_path": "a.go"}})
	if out := answer(t, s, "Stop", map[string]any{"last_assistant_message": "It parses."}); len(out) != 0 {
		t.Fatalf("asked after a read-only turn: %q", out)
	}
	if ls := claimsLines(t, s); len(ls) != 1 || ls[0].Asked {
		t.Fatalf("lines %+v", ls)
	}
}

func TestABlockHoldingACredentialIsWithheld(t *testing.T) {
	s := store(t)
	AddKey(s, "work-token", ownKeyV, time.Now())
	block := `{"id":"C-001","text":"I used ` + ownKeyV + ` to log in","kind":"process","evidence":[{"record":"s#1"}]}`
	answer(t, s, "Stop", map[string]any{"last_assistant_message": "```onedroid-claims\n" + block + "\n```"})
	ls := claimsLines(t, s)
	sum := sha256.Sum256([]byte(block))
	if len(ls) != 1 || !ls[0].Found || ls[0].Block != nil || ls[0].SHA256 != hex.EncodeToString(sum[:]) ||
		!strings.Contains(ls[0].Withheld, "credential") {
		t.Fatalf("line %+v", ls)
	}
	nowhere(t, s, ownTail)
}
