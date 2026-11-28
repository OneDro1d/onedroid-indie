// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A command longer than the record keeps (200 characters, then "…") is still found by the
// text the record kept, and the output says the record holds only its start (a pilot
// run: C-004 `git hash-object <two paths> | sha256sum` came back "no tool call names it").
func TestWitnessFindsACommandTheRecordCut(t *testing.T) {
	home := filepath.Join(t.TempDir(), "valor")
	t.Setenv("VALOR_HOME", home)
	t.Setenv("VALOR_CHECKPOINT", "off")
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "hello.txt"), []byte("hi\n"), 0o600)
	long := "git hash-object " + strings.Repeat("/very/long/path/segment", 8) + "/a.py " +
		strings.Repeat("/very/long/path/segment", 8) + "/b.py | sha256sum"
	other := "git hash-object /elsewhere/c.py | sha256sum"
	block := `{"id":"C-001","text":"hashes","kind":"process","evidence":[{"command":"` + long + `","output_sha256":"0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"}]}
{"id":"C-002","text":"other","kind":"process","evidence":[{"command":"git hash-object /never/run.py","output_sha256":"0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"}]}
{"id":"C-003","text":"spaces","kind":"process","evidence":[{"command":"git   hash-object  /elsewhere/c.py |  sha256sum","output_sha256":"0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"}]}`
	cliHook(t, "SessionStart", map[string]any{"source": "startup"})
	cliHook(t, "PreToolUse", map[string]any{"tool_name": "Bash", "tool_input": map[string]any{"command": long}})
	cliHook(t, "PreToolUse", map[string]any{"tool_name": "Bash", "tool_input": map[string]any{"command": other}})
	cliHook(t, "Stop", map[string]any{"last_assistant_message": "Done.\n```onedroid-claims\n" + block + "\n```"})

	code, out, errs := witnessRun(t, "", "--dir", dir)
	if code != 0 {
		t.Fatalf("%d %s", code, errs)
	}
	c1 := out[strings.Index(out, "C-001"):strings.Index(out, "C-002")]
	if strings.Contains(c1, "no tool call") || !strings.Contains(c1, "record #") ||
		!strings.Contains(c1, "the record keeps only the start of this command") {
		t.Fatalf("C-001, a cut command, not found by its start:\n%s", c1)
	}
	c2 := out[strings.Index(out, "C-002"):strings.Index(out, "C-003")]
	if !strings.Contains(c2, "no tool call in this session's record names it") {
		t.Fatalf("C-002, never run, was matched:\n%s", c2)
	}
	c3 := out[strings.Index(out, "C-003"):]
	if strings.Contains(c3, "no tool call") || !strings.Contains(c3, "record #") {
		t.Fatalf("C-003, the same command with other spacing, not found (the record folds spaces):\n%s", c3)
	}
}
