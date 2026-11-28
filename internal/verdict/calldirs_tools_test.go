// SPDX-License-Identifier: Apache-2.0

package verdict

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

// The 18th independent check (455571d): a tool other than Bash can change the session's folder too (EnterWorktree,
// ExitWorktree). In one message with a Bash call, the Bash line may carry the folder after the change, so that call
// proves no folder, even when it is the message's only Bash call. Tools known to leave the folder alone keep it.
func TestCallDirsAnotherToolThatMayMoveProvesNoFolder(t *testing.T) {
	sub := filepath.Join(t.TempDir(), "sub")
	line := func(msg, id, name string, input map[string]any) string {
		b, _ := json.Marshal(map[string]any{"type": "assistant", "cwd": sub, "message": map[string]any{
			"id": msg, "role": "assistant", "content": []map[string]any{
				{"type": "tool_use", "id": id, "name": name, "input": input}}}})
		return string(b) + "\n"
	}
	echo := func(msg, id string) string { return line(msg, id, "Bash", map[string]any{"command": "echo a"}) }
	for _, c := range []struct {
		tool  string
		keeps bool
	}{
		{"EnterWorktree", false}, {"ExitWorktree", false}, {"SomeFutureTool", false},
		{"Read", true}, {"Write", true}, {"Edit", true}, {"Grep", true}, {"Glob", true}, {"WebFetch", true},
		{"Skill", true}, {"Agent", true}, {"Task", true}, {"TodoWrite", true}, {"mcp__x__y", true},
	} {
		for _, before := range []bool{true, false} {
			other := line("msg_1", "toolu_o", c.tool, map[string]any{})
			body := echo("msg_1", "toolu_e") + other
			if before {
				body = other + echo("msg_1", "toolu_e")
			}
			body += echo("msg_2", "toolu_n") // a later message keeps its folder
			tp := filepath.Join(t.TempDir(), "t.jsonl")
			if err := os.WriteFile(tp, []byte(body), 0o600); err != nil {
				t.Fatal(err)
			}
			dirs, err := CallDirs(tp)
			if err != nil {
				t.Fatal(err)
			}
			want := ""
			if c.keeps {
				want = sub
			}
			if dirs["toolu_e"] != want {
				t.Errorf("%s (before=%v) in the message: echo a has folder %q, want %q", c.tool, before, dirs["toolu_e"], want)
			}
			if dirs["toolu_n"] != sub {
				t.Errorf("%s (before=%v): a later message's call has folder %q, want %q", c.tool, before, dirs["toolu_n"], sub)
			}
		}
	}
}
