// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/OneDro1d/onedroid-indie/internal/claims"
)

// The eighth check of #28, F1: with claims/ (under VALOR_HOME) a link, to a folder outside the store or to one inside
// it, `onedroid claims submit` said "1 claim(s) received" (exit 0) and removed the project's onedroid-claims.jsonl,
// but the Stop recorded nothing submitted: the Stop's read refused the link, while the hooks and the command wrote
// and read through it. With the claims ask on, the Stop then asked for the claims the command had just received, and
// the link's target kept the rows for good. Now nothing of the claims calls goes through such a claims/, and the
// command says NOT received, so the command, the record and the Stop's answer agree.

// claimsLinesNow returns every claims line of the session (none when there is no file).
func claimsLinesNow(t *testing.T) []map[string]any {
	t.Helper()
	b, _ := os.ReadFile(filepath.Join(os.Getenv("VALOR_HOME"), "claims", "aaaaaaaa-1111-2222-3333-444444444444.jsonl"))
	var out []map[string]any
	for _, l := range strings.Split(strings.TrimSpace(string(b)), "\n") {
		var m map[string]any
		if json.Unmarshal([]byte(l), &m) == nil {
			out = append(out, m)
		}
	}
	return out
}

// entriesBut lists everything under dir (paths relative to dir), but the session's claims line
// (aaaaaaaa-….jsonl): the Stop appends the turn's claims line to claims/ by its path (appendClaims), and the test reads
// the record there. Every other entry is a claims call's: a pending call, received rows, a claims Write's content or a
// temp file of one of them.
func entriesBut(dir string) []string {
	var out []string
	filepath.Walk(dir, func(p string, _ os.FileInfo, err error) error {
		if err == nil && p != dir {
			r, _ := filepath.Rel(dir, p)
			if r != "aaaaaaaa-1111-2222-3333-444444444444.jsonl" {
				out = append(out, r)
			}
		}
		return nil
	})
	sort.Strings(out)
	return out
}

func TestClaimsSubmitAndTheRecordAgreeThroughAClaimsLink(t *testing.T) {
	row := `{"id":"C-001","text":"Reverse is defined","kind":"rule","evidence":[{"file":"reverse.go","line":4}]}`
	type form struct {
		name   string
		submit func(t *testing.T, dir string) (int, string)
	}
	forms := []form{
		{"the file form", func(t *testing.T, dir string) (int, string) {
			path := filepath.Join(dir, "onedroid-claims.jsonl")
			in := map[string]any{"file_path": path, "content": row + "\n"}
			cliHook(t, "PreToolUse", map[string]any{"tool_name": "Write", "tool_use_id": "toolu_w1", "cwd": dir, "tool_input": in})
			if err := os.WriteFile(path, []byte(row+"\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			cliHook(t, "PostToolUse", map[string]any{"tool_name": "Write", "tool_use_id": "toolu_w1", "cwd": dir, "tool_input": in,
				"tool_response": map[string]any{"type": "create", "filePath": path}})
			cliHook(t, "PreToolUse", map[string]any{"tool_name": "Bash", "tool_use_id": "toolu_s1", "cwd": dir,
				"tool_input": map[string]any{"command": "onedroid claims submit " + path}})
			var out, errb bytes.Buffer
			code := run([]string{"claims", "submit", path}, nil, &out, &errb)
			return code, out.String() + errb.String()
		}},
		{"the heredoc form", func(t *testing.T, dir string) (int, string) {
			cliHook(t, "PreToolUse", map[string]any{"tool_name": "Bash", "tool_use_id": "toolu_s1", "cwd": dir,
				"tool_input": map[string]any{"command": "onedroid claims submit <<'EOF'\n" + row + "\nEOF\n"}})
			var out, errb bytes.Buffer
			code := run([]string{"claims", "submit"}, strings.NewReader(row+"\n"), &out, &errb)
			return code, out.String() + errb.String()
		}},
	}
	for _, ask := range []bool{false, true} {
		for _, where := range []string{"a real folder, the control", "a link to a folder outside the store", "a link to a folder inside the store"} {
			for _, f := range forms {
				name := "claims/ " + where + ", " + f.name
				if ask {
					name += ", the claims ask on"
				}
				t.Run(name, func(t *testing.T) {
					dir, tp := auditSession(t, nil)
					home := os.Getenv("VALOR_HOME")
					if ask {
						var o, e bytes.Buffer
						if code := run([]string{"claims", "ask", "on"}, nil, &o, &e); code != 0 {
							t.Fatalf("claims ask on: %d %s", code, e.String())
						}
					}
					link := where != "a real folder, the control"
					target := ""
					if link {
						target = t.TempDir()
						if strings.Contains(where, "inside") {
							target = filepath.Join(home, "elsewhere")
							if err := os.MkdirAll(target, 0o700); err != nil {
								t.Fatal(err)
							}
						}
						if err := os.RemoveAll(filepath.Join(home, "claims")); err != nil {
							t.Fatal(err)
						}
						if err := os.Symlink(target, filepath.Join(home, "claims")); err != nil {
							t.Skipf("no symlinks here: %v", err)
						}
					}
					var before []string
					if link {
						before = entriesBut(target)
					}
					// the turn changes a file, so the claims ask (when on) applies to it
					work := map[string]any{"file_path": filepath.Join(dir, "b.go"), "content": "package b\n"}
					cliHook(t, "PreToolUse", map[string]any{"tool_name": "Write", "tool_use_id": "toolu_b", "cwd": dir, "tool_input": work})
					cliHook(t, "PostToolUse", map[string]any{"tool_name": "Write", "tool_use_id": "toolu_b", "cwd": dir, "tool_input": work,
						"tool_response": map[string]any{"type": "create", "filePath": work["file_path"]}})

					code, said := f.submit(t, dir)
					received := code == 0 && strings.Contains(said, "received;")
					notReceived := code != 0 && strings.Contains(said, "NOT received")
					if received == notReceived {
						t.Fatalf("the command said neither received nor NOT received plainly: %d %q", code, said)
					}
					ans := stopWith(t, dir, tp, "Done.")
					asked := ans["decision"] == "block" && ans["reason"] == claims.AskText
					m := lastClaimsLine(t)
					sub, _ := m["submitted"].(bool)
					if received != sub {
						t.Errorf("the command said received=%t (%d %q), the record says submitted=%t (%v)", received, code, said, sub, m)
					}
					if ask && received == asked {
						t.Errorf("the command said received=%t, and the Stop asked for claims=%t (%v)", received, asked, ans)
					}
					file := filepath.Join(dir, "onedroid-claims.jsonl")
					if !link {
						if !received || !sub || recordedBlock(m) != row {
							t.Errorf("control: received=%t, submitted=%t, block %q; want the row received and recorded", received, sub, recordedBlock(m))
						}
						if f.name == "the file form" {
							if _, err := os.Lstat(file); err == nil {
								t.Errorf("control: the received claims file is still in the project")
							}
						}
						stopWith(t, dir, tp, "Done.")
						n := 0
						for _, l := range claimsLinesNow(t) {
							if s, _ := l["submitted"].(bool); s {
								n++
							}
						}
						if n != 1 {
							t.Errorf("control: %d claims lines say submitted, want exactly 1", n)
						}
						return
					}
					if !notReceived || !strings.Contains(said, "not a folder of") {
						t.Errorf("the command must say NOT received, naming the claims folder that is not a folder of the store: %d %q", code, said)
					}
					if f.name == "the file form" {
						if b, err := os.ReadFile(file); err != nil || string(b) != row+"\n" {
							t.Errorf("the project's claims file was removed or changed on NOT received: %v", err)
						}
					}
					if now := entriesBut(target); strings.Join(now, ",") != strings.Join(before, ",") {
						t.Errorf("the link's target holds new claims calls' entries: was %v, now %v", before, now)
					}
				})
			}
		}
	}
}
