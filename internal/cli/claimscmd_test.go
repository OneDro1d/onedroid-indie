// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const cliClaims = `{"id":"C-001","text":"the tests pass","kind":"process","evidence":[{"command":"go test ./...","output_sha256":"0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"}]}
{"id":"C-002","text":"the parser never edits a block","kind":"rule","evidence":[{"file":"internal/claims/claims.go","line":40}]}`

func cliHook(t *testing.T, event string, p map[string]any) string {
	t.Helper()
	p["session_id"] = "aaaaaaaa-1111-2222-3333-444444444444"
	p["hook_event_name"] = event
	b, _ := json.Marshal(p)
	var out, errb bytes.Buffer
	if code := run([]string{"hook", "claude", event}, bytes.NewReader(b), &out, &errb); code != 0 {
		t.Fatalf("hook %s: %d %s", event, code, errb.String())
	}
	return out.String()
}

func TestClaimsCommand(t *testing.T) {
	home := filepath.Join(t.TempDir(), "valor")
	t.Setenv("VALOR_HOME", home)
	t.Setenv("VALOR_CHECKPOINT", "off")
	cliHook(t, "SessionStart", map[string]any{"source": "startup"})
	cliHook(t, "UserPromptSubmit", map[string]any{"prompt": "add the parser"})
	cliHook(t, "PreToolUse", map[string]any{"tool_name": "Edit", "tool_input": map[string]any{"file_path": "a.go"}})
	if out := cliHook(t, "Stop", map[string]any{"last_assistant_message": "Done."}); out != "" {
		t.Fatalf("ask is off by default, Stop printed %q", out)
	}
	// turn the ask on: the next work turn without a block is sent back once
	var out, errb bytes.Buffer
	if code := run([]string{"claims", "ask", "on"}, nil, &out, &errb); code != 0 || !strings.Contains(out.String(), "Claims ask: on") {
		t.Fatalf("claims ask on: %d %s %s", code, out.String(), errb.String())
	}
	cliHook(t, "UserPromptSubmit", map[string]any{"prompt": "again"})
	cliHook(t, "PreToolUse", map[string]any{"tool_name": "Write", "tool_input": map[string]any{"file_path": "b.go"}})
	if ask := cliHook(t, "Stop", map[string]any{"last_assistant_message": "Done."}); !strings.Contains(ask, `"decision":"block"`) {
		t.Fatalf("no ask printed: %q", ask)
	}
	// The block's evidence points at a file and a command this test session does not have: with the fix off, the turn
	// audit only reports them (🔴 🟠) at the end of the turn, it does not send the turn back.
	if code := run([]string{"claims", "fix", "off"}, nil, &out, &errb); code != 0 {
		t.Fatalf("claims fix off: %d %s", code, errb.String())
	}
	if out := cliHook(t, "Stop", map[string]any{"last_assistant_message": "Done.\n```onedroid-claims\n" + cliClaims + "\n```",
		"stop_hook_active": true}); strings.Contains(out, `"decision"`) || !strings.Contains(out, `"systemMessage"`) || !strings.Contains(out, "C-001") {
		t.Fatalf("a Stop with a block after the ask, fix off: want only the audit message, got %q", out)
	}

	out.Reset()
	if code := run([]string{"claims", "--json"}, nil, &out, &errb); code != 0 {
		t.Fatalf("claims --json: %d %s", code, errb.String())
	}
	var ls []struct {
		Found    bool    `json:"found"`
		Block    *string `json:"block"`
		Asked    bool    `json:"asked"`
		AfterAsk bool    `json:"after_ask"`
		Changed  bool    `json:"changed_since_recorded"`
	}
	if err := json.Unmarshal(out.Bytes(), &ls); err != nil || len(ls) != 3 {
		t.Fatalf("claims --json: %v %s", err, out.String())
	}
	if ls[0].Found || ls[0].Asked || !ls[1].Asked || !ls[2].Found || !ls[2].AfterAsk || ls[2].Block == nil || *ls[2].Block != cliClaims || ls[2].Changed {
		t.Fatalf("lines %+v", ls)
	}

	// VR-I10: a planted edit of the stored block is shown, and the command exits 1
	files, _ := filepath.Glob(filepath.Join(home, "claims", "*.jsonl"))
	if len(files) != 1 {
		t.Fatalf("claims files %v", files)
	}
	b, _ := os.ReadFile(files[0])
	planted := bytes.Replace(b, []byte("the tests pass"), []byte("the tests PASS"), 1)
	if bytes.Equal(planted, b) {
		t.Fatal("the planted edit did not apply")
	}
	os.WriteFile(files[0], planted, 0o600)
	out.Reset()
	if code := run([]string{"claims"}, nil, &out, &errb); code != 1 || !strings.Contains(out.String(), "CHANGED: the stored block no longer matches") {
		t.Fatalf("a planted edit: %d\n%s", code, out.String())
	}
}
