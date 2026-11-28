// SPDX-License-Identifier: Apache-2.0

package claimrecord

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

// --dir is the real folder and the pointer an absolute path through a symlink to it. It is inside in
// reality, so Resolve accepts it; a pointer through a link that leaves --dir is still refused when read (ReadInside).
func TestResolvePointerThroughALinkedParent(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symlinks need privileges on Windows")
	}
	top := t.TempDir()
	real := filepath.Join(top, "real-repo")
	secrets := filepath.Join(top, "secrets")
	os.MkdirAll(real, 0o755)
	os.MkdirAll(secrets, 0o755)
	os.WriteFile(filepath.Join(real, "ok.txt"), []byte("ok\n"), 0o644)
	os.WriteFile(filepath.Join(secrets, "key.txt"), []byte("s3cret\n"), 0o644)
	if err := os.Symlink(real, filepath.Join(top, "repo-link")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(secrets, filepath.Join(real, "escape")); err != nil {
		t.Fatal(err)
	}

	rel, ok := Resolve(real, filepath.Join(top, "repo-link", "ok.txt"))
	if !ok || rel != "ok.txt" {
		t.Fatalf("through repo-link: %q %v", rel, ok)
	}
	if b, err := ReadInside(real, rel); err != nil || string(b) != "ok\n" {
		t.Fatalf("read: %q %v", b, err)
	}
	// a pointer through the link that leaves --dir: the parent resolves outside, so Resolve refuses it
	if rel, ok := Resolve(real, filepath.Join(top, "repo-link", "escape", "key.txt")); ok {
		t.Fatalf("escape through a linked parent accepted as %q", rel)
	}
	// lexically inside, really outside: Resolve may accept the base, ReadInside refuses the read
	if rel, ok := Resolve(real, filepath.Join(real, "escape", "key.txt")); ok {
		if _, err := ReadInside(real, rel); !errors.Is(err, ErrOutside) {
			t.Fatalf("escape/key.txt read: %v", err)
		}
	}
	// a path that is outside in every way stays refused
	if _, ok := Resolve(real, filepath.Join(secrets, "key.txt")); ok {
		t.Fatal("a path outside --dir accepted")
	}
}
