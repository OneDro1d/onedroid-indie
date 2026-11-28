// SPDX-License-Identifier: Apache-2.0

package verdict

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

// The 15th independent check (87a9eb6): when the transcript is longer than MaxTranscriptBytes, the window may start
// inside a message, after the line of its call that changed folder. The calls of that message still in the window carry
// the folder after the cd, and nothing in the window says so. The first message of a cut window proves no folder.
func TestCallDirsCutWindowFirstMessageProvesNoFolder(t *testing.T) {
	sub := filepath.Join(t.TempDir(), "sub")
	call := func(id, cmd string) string {
		b, _ := json.Marshal(map[string]any{"type": "assistant", "cwd": sub, "message": map[string]any{
			"id": "msg_same", "role": "assistant", "content": []map[string]any{
				{"type": "tool_use", "id": id, "name": "Bash", "input": map[string]any{"command": cmd}}}}})
		return string(b) + "\n"
	}
	later := func(id, cmd string) string {
		b, _ := json.Marshal(map[string]any{"type": "assistant", "cwd": sub, "message": map[string]any{
			"id": "msg_later", "role": "assistant", "content": []map[string]any{
				{"type": "tool_use", "id": id, "name": "Bash", "input": map[string]any{"command": cmd}}}}})
		return string(b) + "\n"
	}
	cd, echo, next := call("toolu_c", "cd sub"), call("toolu_e", "echo a"), later("toolu_n", "echo n")
	tp := filepath.Join(t.TempDir(), "t.jsonl")
	if err := os.WriteFile(tp, []byte(cd+echo+next), 0o600); err != nil {
		t.Fatal(err)
	}
	old := MaxTranscriptBytes
	defer func() { MaxTranscriptBytes = old }()

	// the whole transcript: the cd is seen, the call beside it proves no folder
	dirs, err := CallDirs(tp)
	if err != nil {
		t.Fatal(err)
	}
	if dirs["toolu_e"] != "" {
		t.Errorf("whole transcript: the call beside a cd has folder %q", dirs["toolu_e"])
	}
	// the window starts exactly at the line after the cd: that line is whole, the cd is not seen
	MaxTranscriptBytes = int64(len(echo + next))
	dirs, err = CallDirs(tp)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := dirs["toolu_c"]; ok {
		t.Fatalf("the window was meant to leave out the cd line: %v", dirs)
	}
	if dirs["toolu_e"] != "" {
		t.Errorf("cut window: the first message's call has folder %q, though its other lines are not read", dirs["toolu_e"])
	}
	// a later message, wholly in the window, keeps its folder
	if dirs["toolu_n"] != sub {
		t.Errorf("cut window: a later message's call has folder %q, want %q", dirs["toolu_n"], sub)
	}
	// a window that is not cut keeps the first message's folder when nothing in it moves
	if err := os.WriteFile(tp, []byte(echo+next), 0o600); err != nil {
		t.Fatal(err)
	}
	MaxTranscriptBytes = old
	dirs, _ = CallDirs(tp)
	if dirs["toolu_e"] != sub {
		t.Errorf("whole transcript without a cd: folder %q, want %q", dirs["toolu_e"], sub)
	}
}
