// SPDX-License-Identifier: Apache-2.0

package recorder

import (
	"path/filepath"
	"runtime"
	"testing"
)

func TestSubmittedRows(t *testing.T) {
	row := `{"id":"C-001","text":"t","kind":"rule","evidence":[{"file":"a.go","line":1}]}`
	for _, c := range []struct {
		cmd, rows string
		ok        bool
	}{
		{"onedroid claims submit <<'EOF'\n" + row + "\nEOF", row, true},
		{"onedroid claims submit <<EOF\n" + row + "\nEOF\n", row, true},
		{"/home/x/bin/onedroid claims submit <<\"END\"\n" + row + "\n" + row + "\nEND", row + "\n" + row, true},
		{"  onedroid claims submit <<-'EOF'\n" + row + "\n\tEOF", row, true},
		{"onedroid claims submit <<'EOF'\n" + row, row, true}, // no closing delimiter: the rest
		{"echo onedroid claims submit <<'EOF'\n" + row + "\nEOF", "", false},
		{"onedroid claims <<'EOF'\n" + row + "\nEOF", "", false},
		{"onedroid claims submit", "", false},
	} {
		rows, ok := submittedRows(c.cmd)
		if ok != c.ok || rows != c.rows {
			t.Errorf("submittedRows(%q) = %q, %v; want %q, %v", c.cmd, rows, ok, c.rows, c.ok)
		}
	}
}

func TestSubmittedFile(t *testing.T) {
	for _, c := range []struct {
		cmd, cwd, path string
		ok             bool
	}{
		{"onedroid claims submit onedroid-claims.jsonl", "/w", "/w/onedroid-claims.jsonl", true},
		{"  /home/x/bin/onedroid claims submit /tmp/onedroid-claims-1.jsonl  ", "/w", "/tmp/onedroid-claims-1.jsonl", true},
		{"onedroid claims submit 'sub dir/onedroid-claims.jsonl'", "/w", "/w/sub dir/onedroid-claims.jsonl", true},
		{"onedroid claims submit \"onedroid-claims.jsonl\"", "/w", "/w/onedroid-claims.jsonl", true},
		{"onedroid claims submit ../onedroid-claims.jsonl", "/w/a", "/w/onedroid-claims.jsonl", true},
		{"onedroid claims submit notes.txt", "/w", "", false},                                       // only onedroid-claims*.jsonl
		{"onedroid claims submit onedroid-claims.jsonl; rm -rf x", "/w", "", false},                 // the submit alone
		{"onedroid claims submit onedroid-claims.jsonl && echo", "/w", "", false},                   // the submit alone
		{"onedroid claims submit $F", "/w", "", false},                                              // nothing the shell fills in
		{"echo x; onedroid claims submit onedroid-claims.jsonl", "/w", "", false},                   // first and only
		{"onedroid claims submit onedroid-claims.jsonl\nrm onedroid-claims.jsonl", "/w", "", false}, // one line
		{"onedroid claims submit onedroid-claims.jsonl", "", "", false},                             // relative, no cwd
	} {
		path, ok := submittedFile(c.cmd, c.cwd)
		if want := filepath.FromSlash(c.path); ok != c.ok || path != want {
			t.Errorf("submittedFile(%q, %q) = %q, %v; want %q, %v", c.cmd, c.cwd, path, ok, want, c.ok)
		}
	}
	if runtime.GOOS == "windows" { // a Git Bash path is never inside the session's folder
		if path, ok := submittedFile("onedroid claims submit /c/src/onedroid-claims.jsonl", `C:\p`); !ok || path != `C:\src\onedroid-claims.jsonl` {
			t.Errorf("a /c path is read as %q, %v", path, ok)
		}
	}
}
