// SPDX-License-Identifier: Apache-2.0

package checkpoint

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"
)

func mode(t *testing.T, p string) os.FileMode {
	t.Helper()
	fi, err := os.Lstat(p)
	if err != nil {
		t.Fatal(err)
	}
	return fi.Mode()
}

// A restored file is readable by no more people than the one taken, or the one it replaces.
func TestARestoredFileIsNoMoreReadable(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("no permission bits")
	}
	d := repo(t)
	secret, script, tracked, plain := filepath.Join(d, "token.txt"), filepath.Join(d, "own.sh"), filepath.Join(d, "a.txt"), filepath.Join(d, "new.txt")
	write(t, secret, "synthetic\n")
	write(t, script, "#!/bin/sh\n")
	for p, m := range map[string]os.FileMode{secret: 0o600, script: 0o700, tracked: 0o640} {
		if err := os.Chmod(p, m); err != nil {
			t.Fatal(err)
		}
	}
	cp := take(t, d, Default)
	store := t.TempDir() // as the command reads it: through the kit's store
	if err := Append(store, cp); err != nil {
		t.Fatal(err)
	}
	cp, err := Find(store, sess, -1)
	if err != nil {
		t.Fatal(err)
	}

	// deleted, and written again readable by all
	os.Remove(secret)
	os.Remove(script)
	os.Remove(plain)
	write(t, script, "changed\n")
	if err := os.WriteFile(tracked, []byte("changed\n"), 0o640); err != nil {
		t.Fatal(err)
	}
	for p, want := range map[string]os.FileMode{secret: 0o600, script: 0o700, tracked: 0o640} {
		if _, err := Restore(cp, p, time.Now()); err != nil {
			t.Fatal(err)
		}
		if got := mode(t, p); got != want {
			t.Errorf("%s came back as %v, want %v", filepath.Base(p), got, want)
		}
	}
	if _, err := Restore(cp, plain, time.Now()); err != nil {
		t.Fatal(err)
	}
	if got := mode(t, plain); got&0o600 != 0o600 || got&0o111 != 0 {
		t.Errorf("a plain file came back as %v", got)
	}
}

// A link put at the file's name, or in place of its folder, after the check is not written through.
func TestRestoreDoesNotWriteThroughALinkPutThereMeanwhile(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symlinks need privileges on Windows")
	}
	for name, plant := range map[string]func(t *testing.T, d, out string){
		"at the name": func(t *testing.T, d, out string) {
			if err := os.Symlink(filepath.Join(out, "y.go"), filepath.Join(d, "src", "deep", "y.go")); err != nil {
				t.Fatal(err)
			}
		},
		"for the folder": func(t *testing.T, d, out string) {
			if err := os.Rename(filepath.Join(d, "src", "deep"), filepath.Join(d, "src", "was")); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(out, filepath.Join(d, "src", "deep")); err != nil {
				t.Fatal(err)
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			d, out := repo(t), t.TempDir()
			cp := take(t, d, Default)
			p := filepath.Join(d, "src", "deep", "y.go")
			os.Remove(p)
			planted := false
			betweenCheckAndWrite = func() { planted = true; plant(t, d, out) }
			t.Cleanup(func() { betweenCheckAndWrite = func() {} })
			if _, err := Restore(cp, p, time.Now()); err == nil {
				t.Error("no error")
			}
			if left, _ := os.ReadDir(out); len(left) != 0 || !planted {
				t.Fatalf("written outside the worktree: %v (planted %v)", left, planted)
			}
		})
	}
}
