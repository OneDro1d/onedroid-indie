// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The ninth check of #28, N7: when claims/ (under VALOR_HOME) is not a folder of the record store, `onedroid claims
// submit` says NOT received, naming that cause, before the rows' own problems (claimssubmit.go, r.Why ==
// recorder.NotFolder): nothing can be received until the folder is fixed, so fixing the rows alone would not help. A
// mutant that dropped that block survived every suite, because each test with such a claims/ submitted rows without
// problems; with a row that has a problem it printed only "1 claim(s) NOT received, 0 valid. Fix and submit again:
// line 1: no evidence pointer ...". Here claims/ is a link (outside the store, inside it) or a file, and the row has
// no evidence: the command must name the claims folder that is not a folder of the store, in both forms.
func TestClaimsSubmitNamesTheClaimsFolderBeforeTheRowsProblems(t *testing.T) {
	row := `{"id":"C-001","text":"Reverse is defined","kind":"rule"}` // no evidence pointer: a problem of the row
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
	for _, where := range []string{"a link to a folder outside the store", "a link to a folder inside the store", "a file"} {
		for _, f := range forms {
			t.Run("claims/ "+where+", "+f.name, func(t *testing.T) {
				dir, _ := auditSession(t, nil)
				home := os.Getenv("VALOR_HOME")
				claimsDir := filepath.Join(home, "claims")
				if err := os.RemoveAll(claimsDir); err != nil {
					t.Fatal(err)
				}
				switch where {
				case "a file":
					if err := os.WriteFile(claimsDir, []byte("not a folder\n"), 0o600); err != nil {
						t.Fatal(err)
					}
				default:
					target := t.TempDir()
					if strings.Contains(where, "inside") {
						target = filepath.Join(home, "elsewhere")
						if err := os.MkdirAll(target, 0o700); err != nil {
							t.Fatal(err)
						}
					}
					if err := os.Symlink(target, claimsDir); err != nil {
						t.Skipf("no symlinks here: %v", err)
					}
				}

				code, said := f.submit(t, dir)

				if code == 0 || !strings.Contains(said, "NOT received") {
					t.Errorf("claims/ %s and a row with a problem: %d %q, want NOT received", where, code, said)
				}
				if !strings.Contains(said, "is not a folder of its record store") || !strings.Contains(said, claimsDir) {
					t.Errorf("claims/ %s and a row with a problem: the command does not name the claims folder %s as not a folder of the store: %q",
						where, claimsDir, said)
				}
				if f.name == "the file form" {
					if b, err := os.ReadFile(filepath.Join(dir, "onedroid-claims.jsonl")); err != nil || string(b) != row+"\n" {
						t.Errorf("the project's claims file was removed or changed on NOT received: %v", err)
					}
				}
			})
		}
	}
}
