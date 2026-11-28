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

// lastClaimsLine is the claims line the session's last Stop wrote.
func lastClaimsLine(t *testing.T) map[string]any {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(os.Getenv("VALOR_HOME"), "claims", "aaaaaaaa-1111-2222-3333-444444444444.jsonl"))
	if err != nil {
		t.Fatalf("no claims line: %v", err)
	}
	ls := strings.Split(strings.TrimSpace(string(b)), "\n")
	var m map[string]any
	if err := json.Unmarshal([]byte(ls[len(ls)-1]), &m); err != nil {
		t.Fatalf("claims line is not JSON: %v", err)
	}
	return m
}

func recordedBlock(m map[string]any) string {
	if b, ok := m["block"].(string); ok {
		return b
	}
	return ""
}

// Found by the first independent check of #25 (F1, N1, N3): the recorder kept a claims-file Write at its PreToolUse,
// before the person allowed it or it ran, and a submit's rows at the submit's PreToolUse, whatever the command then
// found. So a refused or failed Write, and a submit the command answered "NOT received", still reached the record as
// submitted. Now a Write counts only once it ran (PostToolUse), and the rows count only when the command received them.
func TestClaimsSubmitRecordsOnlyWhatWasWrittenAndReceived(t *testing.T) {
	r1 := `{"id":"C-001","text":"Reverse is defined","kind":"rule","evidence":[{"file":"reverse.go","line":4}]}`
	r2 := strings.Replace(r1, "C-001", "C-002", 1)
	type step func(t *testing.T, dir string)
	write := func(id, content string, outcome string) step {
		return func(t *testing.T, dir string) {
			path := filepath.Join(dir, "onedroid-claims.jsonl")
			in := map[string]any{"file_path": path, "content": content}
			cliHook(t, "PreToolUse", map[string]any{"tool_name": "Write", "tool_use_id": id, "cwd": dir, "tool_input": in})
			switch outcome {
			case "ran":
				os.WriteFile(path, []byte(content), 0o600)
				cliHook(t, "PostToolUse", map[string]any{"tool_name": "Write", "tool_use_id": id, "cwd": dir, "tool_input": in,
					"tool_response": map[string]any{"type": "create", "filePath": path}})
			case "denied":
				cliHook(t, "PermissionDenied", map[string]any{"tool_name": "Write", "tool_use_id": id, "cwd": dir, "tool_input": in,
					"reason": "user rejected"})
			case "failed":
				cliHook(t, "PostToolUseFailure", map[string]any{"tool_name": "Write", "tool_use_id": id, "cwd": dir, "tool_input": in,
					"error": "EACCES"})
			}
		}
	}
	submit := func(id, path string, wantReceived bool) step {
		return func(t *testing.T, dir string) {
			if path == "" {
				path = filepath.Join(dir, "onedroid-claims.jsonl")
			}
			cliHook(t, "PreToolUse", map[string]any{"tool_name": "Bash", "tool_use_id": id, "cwd": dir,
				"tool_input": map[string]any{"command": "onedroid claims submit " + path}})
			var out, errb bytes.Buffer
			code := run([]string{"claims", "submit", path}, nil, &out, &errb)
			got := out.String() + errb.String()
			if received := code == 0 && strings.Contains(got, "received;"); received != wantReceived {
				t.Fatalf("submit %s: received=%v, want %v (%d %q)", path, received, wantReceived, code, got)
			}
		}
	}
	edit := func(to string) step {
		return func(t *testing.T, dir string) {
			os.WriteFile(filepath.Join(dir, "onedroid-claims.jsonl"), []byte(to), 0o600)
		}
	}
	for _, c := range []struct {
		name  string
		steps []step
		want  string // the block the Stop records as submitted; "" for none
	}{
		{"the documented call", []step{write("w1", r1+"\n", "ran"), submit("s1", "", true)}, "C-001"},
		{"a refused Write", []step{write("w1", r1+"\n", "denied"), submit("s1", "", false)}, ""},
		{"a failed Write", []step{write("w1", r1+"\n", "failed"), submit("s1", "", false)}, ""},
		{"a second Write refused: the file holds the first", []step{write("w1", r1+"\n", "ran"), write("w2", r2+"\n", "denied"),
			submit("s1", "", true)}, "C-001"},
		{"an edit after the Write (NOT received)", []step{write("w1", r1+"\n", "ran"), edit(r2 + "\n"), submit("s1", "", false)}, ""},
		{"a refused Write, then the shell made the file", []step{write("w1", r1+"\n", "denied"), edit(r1 + "\n"),
			submit("s1", "", false)}, ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			dir, tp := auditSession(t, nil)
			for _, st := range c.steps {
				st(t, dir)
			}
			stopWith(t, dir, tp, "Done.")
			m := lastClaimsLine(t)
			sub, _ := m["submitted"].(bool)
			blk := recordedBlock(m)
			switch {
			case c.want == "" && (sub || blk != ""):
				t.Errorf("recorded as submitted (%v) with block %q; want nothing", sub, blk)
			case c.want != "" && (!sub || blk != r1 || m["valid"] != float64(1)):
				t.Errorf("recorded submitted=%v block %q valid %v; want exactly the row %s, valid", sub, blk, m["valid"], c.want)
			case c.want == "C-001" && strings.Contains(blk, "C-002"):
				t.Errorf("rows no Write put in the file reached the record: %q", blk)
			}
		})
	}
}

// N3 of the same check: a file in another folder, with the very rows the turn's submit carries, was received and
// deleted. The rows count only from the file the recorder saw named.
func TestClaimsSubmitOnlyTheNamedFile(t *testing.T) {
	dir, _ := auditSession(t, nil)
	r1 := `{"id":"C-001","text":"Reverse is defined","kind":"rule","evidence":[{"file":"reverse.go","line":4}]}`
	path := filepath.Join(dir, "onedroid-claims.jsonl")
	in := map[string]any{"file_path": path, "content": r1 + "\n"}
	cliHook(t, "PreToolUse", map[string]any{"tool_name": "Write", "tool_use_id": "w1", "cwd": dir, "tool_input": in})
	os.WriteFile(path, []byte(r1+"\n"), 0o600)
	cliHook(t, "PostToolUse", map[string]any{"tool_name": "Write", "tool_use_id": "w1", "cwd": dir, "tool_input": in,
		"tool_response": map[string]any{"type": "create"}})
	cliHook(t, "PreToolUse", map[string]any{"tool_name": "Bash", "tool_use_id": "s1", "cwd": dir,
		"tool_input": map[string]any{"command": "onedroid claims submit " + path}})
	other := filepath.Join(t.TempDir(), "onedroid-claims.jsonl")
	os.WriteFile(other, []byte(r1+"\n"), 0o600)
	var out, errb bytes.Buffer
	if code := run([]string{"claims", "submit", other}, nil, &out, &errb); code == 0 {
		t.Fatalf("a file the recorder did not see named was received: %q", out.String())
	}
	if _, err := os.Stat(other); err != nil {
		t.Errorf("the other file was removed: %v", err)
	}
}

// The same flaw on the heredoc route (older than #25): a submit Claude Code refused never ran, yet its rows were
// recorded as submitted.
func TestRefusedHeredocSubmitIsNotRecorded(t *testing.T) {
	dir, tp := auditSession(t, nil)
	r1 := `{"id":"C-001","text":"Reverse is defined","kind":"rule","evidence":[{"file":"reverse.go","line":4}]}`
	cmd := "onedroid claims submit <<'EOF'\n" + r1 + "\nEOF"
	cliHook(t, "PreToolUse", map[string]any{"tool_name": "Bash", "tool_use_id": "s1", "cwd": dir, "tool_input": map[string]any{"command": cmd}})
	cliHook(t, "PermissionDenied", map[string]any{"tool_name": "Bash", "tool_use_id": "s1", "cwd": dir,
		"tool_input": map[string]any{"command": cmd}, "reason": "Contains brace with quote character"})
	stopWith(t, dir, tp, "Done.")
	if m := lastClaimsLine(t); m["submitted"] == true || recordedBlock(m) != "" {
		t.Errorf("a refused submit was recorded: %v", m)
	}
}

// N2 of the same check: the raw content of a claims Write stayed in the store after the turn ended.
func TestClaimsWriteIsNotKeptAfterTheTurn(t *testing.T) {
	dir, tp := auditSession(t, nil)
	r1 := `{"id":"C-001","text":"Reverse is defined","kind":"rule","evidence":[{"file":"reverse.go","line":4}]}`
	path := filepath.Join(dir, "onedroid-claims.jsonl")
	in := map[string]any{"file_path": path, "content": r1 + "\n"}
	cliHook(t, "PreToolUse", map[string]any{"tool_name": "Write", "tool_use_id": "w1", "cwd": dir, "tool_input": in})
	os.WriteFile(path, []byte(r1+"\n"), 0o600)
	cliHook(t, "PostToolUse", map[string]any{"tool_name": "Write", "tool_use_id": "w1", "cwd": dir, "tool_input": in,
		"tool_response": map[string]any{"type": "create"}})
	stopWith(t, dir, tp, "Done.")
	ms, _ := filepath.Glob(filepath.Join(os.Getenv("VALOR_HOME"), "claims", "*.written", "*"))
	if len(ms) > 0 {
		t.Errorf("a claims Write is still kept after the turn ended: %v", ms)
	}
}
