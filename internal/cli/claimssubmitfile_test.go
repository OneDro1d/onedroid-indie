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

// shellPath is path as a Bash call writes it. A Windows temp path has backslashes, which a shell keeps only in quotes,
// and a ~ in its short form (RUNNER~1), which onedroid's own reading of a command takes only in quotes.
func shellPath(path string) string {
	if strings.ContainsAny(path, `\~`) {
		return "'" + path + "'"
	}
	return path
}

// jsonText is s inside a JSON string, for a row written out by hand (a Windows path has backslashes).
func jsonText(s string) string {
	b, _ := json.Marshal(s)
	return strings.ReplaceAll(strings.Trim(string(b), `"`), `\u0026`, "&")
}

// submitCommand is the Bash call that submits the file at path.
func submitCommand(path string) string { return "onedroid claims submit " + shellPath(path) }

// Seen live (23 Nov, demo/live.sh on opus and fable): Claude Code refuses `onedroid claims submit <<'EOF' {"id":…}`
// before it runs ("Contains brace with quote character (expansion obfuscation)"), so the documented call failed and the
// agent fell back to a block in its reply. The rows now go in a file the agent Writes (no shell sees them), and the
// submit names the file. Indie keeps what the recorded Write put there, never what is on disk later.
func TestClaimsSubmitFromAWrittenFile(t *testing.T) {
	dir, _ := auditSession(t, nil)
	row := `{"id":"C-001","text":"Reverse is defined","kind":"rule","evidence":[{"file":"reverse.go","line":4}]}`
	file := filepath.Join(dir, "onedroid-claims.jsonl")
	write := func(id, path, content string) { // as Claude Code runs a Write: PreToolUse, the write, PostToolUse
		in := map[string]any{"file_path": path, "content": content}
		cliHook(t, "PreToolUse", map[string]any{"tool_name": "Write", "tool_use_id": id, "cwd": dir, "tool_input": in})
		os.WriteFile(path, []byte(content), 0o600)
		cliHook(t, "PostToolUse", map[string]any{"tool_name": "Write", "tool_use_id": id, "cwd": dir, "tool_input": in,
			"tool_response": map[string]any{"type": "create", "filePath": path}})
	}
	submit := func(id, path string) (int, string) {
		cliHook(t, "PreToolUse", map[string]any{"tool_name": "Bash", "tool_use_id": id, "cwd": dir,
			"tool_input": map[string]any{"command": submitCommand(path)}})
		var out, errb bytes.Buffer
		code := run([]string{"claims", "submit", path}, nil, &out, &errb)
		return code, out.String() + errb.String()
	}

	// the documented call: Write the rows, then submit the file in its own Bash call
	write("toolu_w1", file, row+"\n")
	if code, got := submit("toolu_s1", file); code != 0 || !strings.Contains(got, "1 claim(s) received") {
		t.Fatalf("the documented call: %d %q", code, got)
	}
	if _, err := os.Stat(file); !os.IsNotExist(err) {
		t.Fatalf("a received file is removed, so it never lands in the person's repo: %v", err)
	}

	// the file changed after the recorded Write (by a shell call, say): not received, and kept for the agent to redo
	write("toolu_w2", file, row+"\n")
	os.WriteFile(file, []byte(strings.Replace(row, "C-001", "C-002", 1)+"\n"), 0o600)
	if code, got := submit("toolu_s2", file); code == 0 || strings.Contains(got, "received;") || !strings.Contains(got, "Write") {
		t.Fatalf("a file changed after its Write: want a failure that says to Write it, got %d %q", code, got)
	}

	// a file no Write made (the shell made it), with rows no Write handed over: not received
	other := filepath.Join(dir, "onedroid-claims-2.jsonl")
	os.WriteFile(other, []byte(strings.Replace(row, "C-001", "C-003", 1)+"\n"), 0o600)
	if code, got := submit("toolu_s3", other); code == 0 || strings.Contains(got, "received;") {
		t.Fatalf("a file no Write made: want a failure, got %d %q", code, got)
	}

	// a format problem is named, as with the heredoc
	write("toolu_w4", file, `{"id":"C-001"}`+"\n")
	// the received file is removed, and the message says so (the check of #28, N3)
	if code, got := submit("toolu_s4", file); code != 0 || !strings.Contains(got, "Fix and submit again") || !strings.Contains(got, "the file is removed") {
		t.Fatalf("a format problem: %d %q", code, got)
	}

	// a file with another name is refused before anything is read (the recorder keeps only onedroid-claims*.jsonl)
	notes := filepath.Join(dir, "notes.txt")
	write("toolu_w5", notes, row+"\n")
	if code, got := submit("toolu_s5", notes); code != 2 || !strings.Contains(got, "onedroid-claims") {
		t.Fatalf("a file with another name: want usage (2) naming onedroid-claims, got %d %q", code, got)
	}
}

// One folder under two names (macOS: /tmp is /private/tmp): the Write and the submit may each use either, and the command
// asks the system where it is. The rows are received each time. A file of that name in another folder is still another file.
func TestClaimsSubmitThroughALinkedFolder(t *testing.T) {
	const row = `{"id":"C-001","text":"Reverse is defined","kind":"rule","evidence":[{"file":"reverse.go","line":4}]}`
	for _, c := range []struct {
		name, write, submit string // folders, and the submit's path when it is not the bare name
		other               bool   // the file submitted is not the one written
	}{
		{name: "written by the link", write: "link"},
		{name: "written by the real name", write: "real"},
		{name: "written by the link, submitted by the real name", write: "link", submit: "real"},
		{name: "written by the real name, submitted by the link", write: "real", submit: "link"},
		{name: "written in another folder", write: "other", other: true},
		{name: "written in another folder, submitted by the link", write: "other", submit: "link", other: true},
	} {
		t.Run(c.name, func(t *testing.T) {
			real, _ := auditSession(t, nil)
			real, err := filepath.EvalSymlinks(real)
			if err != nil {
				t.Fatal(err)
			}
			link := filepath.Join(t.TempDir(), "link")
			if err := os.Symlink(real, link); err != nil {
				t.Skipf("no links here: %v", err)
			}
			at := map[string]string{"real": real, "link": link, "other": t.TempDir()}
			const name = "onedroid-claims.jsonl"
			file := filepath.Join(at[c.write], name)
			in := map[string]any{"file_path": file, "content": row + "\n"}
			cliHook(t, "PreToolUse", map[string]any{"tool_name": "Write", "tool_use_id": "toolu_w", "cwd": link, "tool_input": in})
			os.WriteFile(file, []byte(row+"\n"), 0o600)
			cliHook(t, "PostToolUse", map[string]any{"tool_name": "Write", "tool_use_id": "toolu_w", "cwd": link, "tool_input": in,
				"tool_response": map[string]any{"type": "create", "filePath": file}})
			if c.other {
				os.WriteFile(filepath.Join(real, name), []byte(row+"\n"), 0o600)
			}
			arg := name
			if c.submit != "" {
				arg = filepath.Join(at[c.submit], name)
			}
			chdirTest(t, link)
			cliHook(t, "PreToolUse", map[string]any{"tool_name": "Bash", "tool_use_id": "toolu_s", "cwd": link,
				"tool_input": map[string]any{"command": submitCommand(arg)}})
			var o, e bytes.Buffer
			code := run([]string{"claims", "submit", arg}, nil, &o, &e)
			if got := o.String() + e.String(); (code == 0) == c.other || strings.Contains(got, "1 claim(s) received") == c.other {
				t.Errorf("%d %q", code, got)
			}
		})
	}
}
