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
