// SPDX-License-Identifier: Apache-2.0

//go:build unix

package claimrecord

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

// A folder swapped for a link after its path was checked does not lead the read out of --dir.
func TestReadInsideAFolderSwappedForALink(t *testing.T) {
	top := t.TempDir()
	dir, secrets := filepath.Join(top, "repo"), filepath.Join(top, "secrets")
	for d, body := range map[string]string{filepath.Join(dir, "sub"): "ok\n", secrets: "s3cret\n"} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(d, "a.txt"), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if b, err := ReadInside(dir, "sub/a.txt"); err != nil || string(b) != "ok\n" {
		t.Fatalf("before the swap: %q %v", b, err)
	}
	swapped := false
	betweenCheckAndOpen = func() {
		swapped = true
		if err := os.Rename(filepath.Join(dir, "sub"), filepath.Join(dir, "was")); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(secrets, filepath.Join(dir, "sub")); err != nil {
			t.Fatal(err)
		}
	}
	t.Cleanup(func() { betweenCheckAndOpen = func() {} })
	if b, err := ReadInside(dir, "sub/a.txt"); err == nil || len(b) != 0 {
		t.Fatalf("read through the swapped folder: %q %v", b, err)
	}
	if !swapped {
		t.Fatal("the folder was never swapped")
	}
}

// A link that stays inside --dir is still followed, an absolute one too; a named pipe is refused at once.
func TestReadInsideLinksWithinAndAPipe(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "a.txt"), []byte("ok\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	for name, to := range map[string]string{"rel": "a.txt", "abs": filepath.Join(dir, "a.txt")} {
		if err := os.Symlink(to, filepath.Join(dir, name)); err != nil {
			t.Fatal(err)
		}
		if b, err := ReadInside(dir, name); err != nil || string(b) != "ok\n" {
			t.Errorf("%s link: %q %v", name, b, err)
		}
	}
	if err := syscall.Mkfifo(filepath.Join(dir, "pipe"), 0o644); err != nil {
		t.Skip("no named pipes here")
	}
	done := make(chan error, 1)
	go func() { _, err := ReadInside(dir, "pipe"); done <- err }()
	select {
	case err := <-done:
		if err == nil {
			t.Fatal("a named pipe was read")
		}
	case <-time.After(20 * time.Second):
		t.Fatal("reading a named pipe waits for a writer")
	}
}
