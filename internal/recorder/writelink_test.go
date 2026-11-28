// SPDX-License-Identifier: Apache-2.0

package recorder

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

// A file in the store never follows a link: a link planted at a store path is replaced, and its
// target is left as it was, so nothing can point the recorder's writes outside the store. Only
// Claude Code's settings.json, a user file a dotfile manager may link, is written through its link.
func TestStoreWritesNeverFollowALink(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symlinks need privileges on Windows")
	}
	dir := t.TempDir()
	outside := filepath.Join(t.TempDir(), "outside.txt")
	os.WriteFile(outside, []byte("untouched\n"), 0o644)
	p := filepath.Join(dir, "x.seq")
	if err := os.Symlink(outside, p); err != nil {
		t.Fatal(err)
	}
	if err := writeAtomic(p, []byte("7\n")); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(outside); string(b) != "untouched\n" {
		t.Errorf("writeAtomic wrote through the link: outside.txt = %q", b)
	}
	fi, err := os.Lstat(p)
	if err != nil || fi.Mode()&os.ModeSymlink != 0 || fi.Mode().Perm() != 0o600 {
		t.Errorf("x.seq should now be a regular 0600 file: %v, %v", fi.Mode(), err)
	}

	// A link at the old fixed temp name "<path>.tmp" was followed and truncated,
	// and a link at a .jsonl was appended through. Neither may touch the outside file.
	tmpVictim := filepath.Join(t.TempDir(), "victim.seq.tmp")
	os.WriteFile(tmpVictim, []byte("UNTOUCHED\n"), 0o644)
	q := filepath.Join(dir, "s.seq")
	if err := os.Symlink(tmpVictim, q+".tmp"); err != nil {
		t.Fatal(err)
	}
	if err := writeAtomic(q, []byte("1\n")); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(tmpVictim); string(b) != "UNTOUCHED\n" {
		t.Errorf("writeAtomic wrote through a link at the temp name: %q", b)
	}
	if b, _ := os.ReadFile(q); string(b) != "1\n" {
		t.Errorf("s.seq = %q", b)
	}
	jsonlVictim := filepath.Join(t.TempDir(), "victim.jsonl")
	os.WriteFile(jsonlVictim, []byte("UNTOUCHED\n"), 0o644)
	j := filepath.Join(dir, "s.jsonl")
	if err := os.Symlink(jsonlVictim, j); err != nil {
		t.Fatal(err)
	}
	if err := appendFile(j, []byte("{}\n")); err == nil {
		t.Error("appendFile wrote to a link without an error")
	}
	if b, _ := os.ReadFile(jsonlVictim); string(b) != "UNTOUCHED\n" {
		t.Errorf("appendFile appended through the link: %q", b)
	}
	if err := appendFile(filepath.Join(dir, "new.jsonl"), []byte("a\n")); err != nil {
		t.Fatal(err)
	}
	if err := appendFile(filepath.Join(dir, "new.jsonl"), []byte("b\n")); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "new.jsonl")); string(b) != "a\nb\n" {
		t.Errorf("new.jsonl = %q", b)
	}

	// settings.json through its link: the link stays, the target gets the bytes, its mode is kept.
	target := filepath.Join(t.TempDir(), "settings.json")
	os.WriteFile(target, []byte("{}\n"), 0o644)
	os.Chmod(target, 0o644) // past the umask
	link := filepath.Join(dir, "settings.json")
	os.Symlink(target, link)
	if err := writeThroughLink(link, []byte("{\"a\":1}\n")); err != nil {
		t.Fatal(err)
	}
	if fi, _ := os.Lstat(link); fi.Mode()&os.ModeSymlink == 0 {
		t.Error("writeThroughLink replaced the link")
	}
	if b, _ := os.ReadFile(target); string(b) != "{\"a\":1}\n" {
		t.Errorf("target = %q", b)
	}
	if fi, _ := os.Stat(target); fi.Mode().Perm() != 0o644 {
		t.Errorf("target mode %v, want 0644 kept", fi.Mode().Perm())
	}
}
