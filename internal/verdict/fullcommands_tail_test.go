// SPDX-License-Identifier: Apache-2.0

package verdict

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func g11eLine(id, cmd string) string {
	return fmt.Sprintf(`{"type":"assistant","message":{"role":"assistant","content":[{"type":"tool_use","id":%q,"name":"Bash","input":{"command":%q}}]}}`+"\n", id, cmd)
}

// The window is exactly the last MaxTranscriptBytes: a line that starts exactly at the window start is whole and must
// be kept; a line the window splits must be dropped (not parsed as garbage, not kept); the last line is kept.
func TestG11eFullCommandsTailBoundaries(t *testing.T) {
	old := MaxTranscriptBytes
	defer func() { MaxTranscriptBytes = old }()
	var lines []string
	for i := 0; i < 40; i++ {
		lines = append(lines, g11eLine(fmt.Sprintf("toolu_%02d", i), fmt.Sprintf("echo command-number-%02d", i)))
	}
	all := strings.Join(lines, "")
	for start := 0; start < len(lines[0])*3; start++ {
		// make the window begin at byte offset `start` into the file (size - Max = start)
		MaxTranscriptBytes = int64(len(all) - start)
		p := filepath.Join(t.TempDir(), "t.jsonl")
		os.WriteFile(p, []byte(all), 0o600)
		got, err := FullCommands(p)
		if err != nil {
			t.Fatalf("start=%d: %v", start, err)
		}
		// expected: every line that begins at or after `start`
		off, want := 0, map[string]bool{}
		for i, l := range lines {
			if off >= start {
				want[fmt.Sprintf("toolu_%02d", i)] = true
			}
			off += len(l)
		}
		for id := range want {
			if _, ok := got[id]; !ok {
				t.Errorf("start=%d: whole line %s lost", start, id)
			}
		}
		for id := range got {
			if !want[id] {
				t.Errorf("start=%d: line %s kept though the window cut it or it is before the window", start, id)
			}
		}
	}
}

// Under the cap nothing changes; exactly at the cap nothing is cut.
func TestG11eFullCommandsUnderAndAtCap(t *testing.T) {
	old := MaxTranscriptBytes
	defer func() { MaxTranscriptBytes = old }()
	all := g11eLine("toolu_a", "echo a") + g11eLine("toolu_b", "echo b")
	p := filepath.Join(t.TempDir(), "t.jsonl")
	os.WriteFile(p, []byte(all), 0o600)
	for _, max := range []int64{int64(len(all)), int64(len(all)) + 1, 1 << 20} {
		MaxTranscriptBytes = max
		got, err := FullCommands(p)
		if err != nil || len(got) != 2 {
			t.Errorf("max=%d: got %v err %v", max, got, err)
		}
	}
	// a file with no trailing newline
	os.WriteFile(p, []byte(strings.TrimSuffix(all, "\n")), 0o600)
	MaxTranscriptBytes = 1 << 20
	if got, err := FullCommands(p); err != nil || len(got) != 2 {
		t.Errorf("no trailing newline: %v %v", got, err)
	}
}

// A window of one byte, and a single huge line in the window.
func TestG11eFullCommandsTinyWindow(t *testing.T) {
	old := MaxTranscriptBytes
	defer func() { MaxTranscriptBytes = old }()
	all := g11eLine("toolu_a", "echo a") + g11eLine("toolu_b", "echo b")
	p := filepath.Join(t.TempDir(), "t.jsonl")
	os.WriteFile(p, []byte(all), 0o600)
	for _, max := range []int64{1, 2, 5} {
		MaxTranscriptBytes = max
		got, err := FullCommands(p)
		t.Logf("max=%d got=%v err=%v", max, got, err)
		if err != nil {
			t.Errorf("max=%d: error %v", max, err)
		}
	}
}
