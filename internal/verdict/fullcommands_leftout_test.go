// SPDX-License-Identifier: Apache-2.0

package verdict

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// FullCommandsLeftOut says when it did not keep a Bash command whole, and only then: a folder is not shown on it.
func TestFullCommandsLeftOutSaysWhatIsNotKept(t *testing.T) {
	old := MaxTranscriptBytes
	defer func() { MaxTranscriptBytes = old }()
	other := func(id string) string {
		return fmt.Sprintf(`{"type":"assistant","message":{"role":"assistant","content":[{"type":"tool_use","id":%q,"name":"Read","input":{}}]}}`+"\n", id)
	}
	long := strings.Repeat("x", maxFullCommand+1)
	for _, c := range []struct {
		name, text string
		max        int64
		leftOut    bool
	}{
		{"plain", g11eLine("a", "echo a") + g11eLine("b", "echo b") + other("c"), 1 << 20, false},
		{"the same line twice", g11eLine("a", "echo a") + g11eLine("a", "echo a"), 1 << 20, false},
		{"as long as is kept", g11eLine("a", long[1:]), 1 << 20, false},
		{"longer than is kept", g11eLine("a", long), 1 << 20, true},
		{"an id with two texts", g11eLine("a", "echo a") + g11eLine("a", "echo b"), 1 << 20, true},
		{"an id of another tool, then of Bash", other("a") + g11eLine("a", "echo a"), 1 << 20, true},
		{"an id of Bash, then of another tool", g11eLine("a", "echo a") + other("a"), 1 << 20, true},
		{"longer than is read", g11eLine("a", "echo a") + g11eLine("b", "echo b"), 80, true},
		{"a line cut short", g11eLine("a", "echo a")[:30] + "\n" + g11eLine("b", "echo b"), 1 << 20, true},
		{"two lines glued", strings.TrimSuffix(g11eLine("a", "echo a"), "\n") + g11eLine("b", "echo b"), 1 << 20, true},
		{"text before a line", "x" + g11eLine("a", "echo a"), 1 << 20, true},
		{"an assistant line whose message is a string", `{"type":"assistant","message":"x"}` + "\n", 1 << 20, true},
		{"an assistant line with no message", `{"type":"assistant"}` + "\n", 1 << 20, true},
		{"content that is a string", `{"type":"assistant","message":{"role":"assistant","content":"x"}}` + "\n", 1 << 20, true},
		{"a block of another shape", `{"type":"assistant","message":{"role":"assistant","content":[{"type":5}]}}` + "\n", 1 << 20, true},
		{"a cwd that is a number", `{"type":"assistant","cwd":5,"message":{"role":"assistant","content":[]}}` + "\n", 1 << 20, true},
		{"a Bash call whose command is a list", `{"type":"assistant","message":{"role":"assistant","content":[{"type":"tool_use","id":"a","name":"Bash","input":{"command":["x"]}}]}}` + "\n", 1 << 20, true},
		{"a Bash call with no command", `{"type":"assistant","message":{"role":"assistant","content":[{"type":"tool_use","id":"a","name":"Bash","input":{}}]}}` + "\n", 1 << 20, true},
		{"a person's own command", `{"type":"user","message":{"role":"user","content":"<bash-input>cd x</bash-input>"}}` + "\n", 1 << 20, true},
		{"a person's own command in a block", `{"type":"user","message":{"role":"user","content":[{"type":"text","text":"<bash-input>cd x</bash-input>"}]}}` + "\n", 1 << 20, true},
		{"a tool result that holds the word", `{"type":"user","message":{"role":"user","content":[{"type":"tool_result","content":"<bash-input>"}]}}` + "\n", 1 << 20, false},
		{"a prompt", `{"type":"user","message":{"role":"user","content":"do it"}}` + "\n", 1 << 20, false},
		{"a line that is not JSON of a kind that holds no call", `{"type":"system","message":"x","timestamp":5}` + "\n", 1 << 20, false},
		{"a line with no type that does not read", `{"message":"x"}` + "\n", 1 << 20, true},
		{"empty lines", "\n\n" + g11eLine("a", "echo a") + " \n", 1 << 20, false},
		{"read whole, at the limit", g11eLine("a", "echo a"), int64(len(g11eLine("a", "echo a"))), false},
	} {
		MaxTranscriptBytes = c.max
		p := filepath.Join(t.TempDir(), "t.jsonl")
		os.WriteFile(p, []byte(c.text), 0o600)
		got, leftOut, err := FullCommandsLeftOut(p)
		if err != nil || leftOut != c.leftOut {
			t.Errorf("%s: left out %v, want %v (%d commands, err %v)", c.name, leftOut, c.leftOut, len(got), err)
		}
	}
}
