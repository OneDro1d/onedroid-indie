// SPDX-License-Identifier: Apache-2.0

package transcript

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeLines(t *testing.T, path string, lines ...string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(strings.Join(lines, "\n")+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
}

// Index finds each session's own transcript, not a sub-agent's, first root first.
func TestIndexFindsOwnTranscripts(t *testing.T) {
	a, b := t.TempDir(), t.TempDir()
	writeLines(t, filepath.Join(a, "-w-one", "s1.jsonl"), `{}`)
	writeLines(t, filepath.Join(a, "-w-one", "s1", "subagents", "agent-x.jsonl"), `{}`)
	writeLines(t, filepath.Join(a, "-w-two", "agent-y.jsonl"), `{}`)
	writeLines(t, filepath.Join(b, "-w-one", "s1.jsonl"), `{}`)
	writeLines(t, filepath.Join(b, "-w-three", "s2.jsonl"), `{}`)
	got := Index([]string{a, b, filepath.Join(a, "missing")})
	if got["s1"] != filepath.Join(a, "-w-one", "s1.jsonl") || got["s2"] != filepath.Join(b, "-w-three", "s2.jsonl") || len(got) != 2 {
		t.Fatalf("Index = %v", got)
	}
}

// Folder is the last cwd near the end; a session that moved shows where it is now.
func TestFolderIsTheLastCwd(t *testing.T) {
	p := filepath.Join(t.TempDir(), "s.jsonl")
	writeLines(t, p,
		`{"type":"user","cwd":"/work/first","message":{"content":"hi"}}`,
		`{"type":"assistant","message":{"content":[]}}`,
		`{"type":"user","cwd":"/work/second","message":{"content":"next"}}`,
		`not json at all "cwd"`,
		`{"type":"summary"}`)
	if got := Folder(p); got != "/work/second" {
		t.Fatalf("Folder = %q, want /work/second", got)
	}
}

// A transcript longer than the tail window whose end names no folder: the start is read. A line cut
// by the window's start is not decoded.
func TestFolderFallsBackToTheStart(t *testing.T) {
	p := filepath.Join(t.TempDir(), "s.jsonl")
	big := `{"type":"assistant","message":{"content":"` + strings.Repeat("x", folderTail) + `"},"cwd":"/cut/line"}`
	writeLines(t, p, `{"type":"user","cwd":"/at/start"}`, big, `{"type":"assistant"}`)
	if got := Folder(p); got != "/at/start" {
		t.Fatalf("Folder = %q, want /at/start", got)
	}
}

// The tail window starts exactly on a line's first byte: that line is read, not skipped.
func TestFolderWindowOnALineStart(t *testing.T) {
	p := filepath.Join(t.TempDir(), "s.jsonl")
	last := `{"type":"user","cwd":"/on/the/boundary"}`
	pad := `{"type":"assistant","message":{"content":"` + strings.Repeat("y", folderTail) + `"}}`
	writeLines(t, p, `{"type":"user","cwd":"/at/start"}`, pad)
	// append filler lines so that the window starts exactly at `last`
	fi, err := os.Stat(p)
	if err != nil {
		t.Fatal(err)
	}
	filler := folderTail - len(last) - 1
	tail := last + "\n" + strings.Repeat(" ", filler-1) + "\n"
	if len(tail) != folderTail {
		t.Fatalf("tail is %d bytes", len(tail))
	}
	f, err := os.OpenFile(p, os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	f.WriteString(tail)
	f.Close()
	if fi2, _ := os.Stat(p); fi2.Size()-int64(folderTail) != fi.Size() {
		t.Fatalf("window does not start at the line: %d vs %d", fi2.Size()-int64(folderTail), fi.Size())
	}
	if got := Folder(p); got != "/on/the/boundary" {
		t.Fatalf("Folder = %q, want /on/the/boundary", got)
	}
}

func TestFolderNoneOrMissing(t *testing.T) {
	p := filepath.Join(t.TempDir(), "s.jsonl")
	writeLines(t, p, `{"type":"user"}`)
	if got := Folder(p); got != "" {
		t.Fatalf("Folder = %q, want none", got)
	}
	if got := Folder(filepath.Join(t.TempDir(), "gone.jsonl")); got != "" {
		t.Fatalf("Folder of a missing file = %q", got)
	}
}
