// SPDX-License-Identifier: Apache-2.0

//go:build unix

package checkpoint

import (
	"fmt"
	"os"
	"path/filepath"
	"syscall"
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

// A restored file is readable by no more people than the one taken, or the one it replaces, whatever the umask is.
func TestARestoredFileIsNoMoreReadable(t *testing.T) {
	for _, umask := range []int{0o022, 0o077} {
		t.Run(fmt.Sprintf("umask %03o", umask), func(t *testing.T) {
			old := syscall.Umask(umask)
			t.Cleanup(func() { syscall.Umask(old) })
			d := repo(t)
			type file struct {
				name             string
				taken, now, want os.FileMode // now 0: it is gone
			}
			files := []file{
				{"token.txt", 0o600, 0, 0o600},
				{"own.sh", 0o700, 0, 0o700},
				{"group.txt", 0o640, 0, 0o640},
				{"token-now-open.txt", 0o600, 0o644, 0o600},
				{"group-now-open.txt", 0o640, 0o644, 0o640},
				{"open-now-private.txt", 0o644, 0o600, 0o600},
				{"open-now-group.txt", 0o644, 0o640, 0o640},
				{"group-now-private.txt", 0o640, 0o600, 0o600},
				{"open.txt", 0o644, 0, 0o644 &^ os.FileMode(umask)},
				{"open.sh", 0o755, 0, 0o755 &^ os.FileMode(umask)},
			}
			put := func(name, body string, m os.FileMode) {
				p := filepath.Join(d, name)
				write(t, p, body)
				if err := os.Chmod(p, m); err != nil {
					t.Fatal(err)
				}
			}
			for _, f := range files {
				put(f.name, "synthetic "+f.name, f.taken)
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
			for _, f := range files {
				p := filepath.Join(d, f.name)
				if err := os.Remove(p); err != nil {
					t.Fatal(err)
				}
				if f.now != 0 {
					put(f.name, "changed", f.now)
				}
				if _, err := Restore(cp, p, time.Now()); err != nil {
					t.Fatal(err)
				}
				if got := mode(t, p); got != f.want || read(t, p) != "synthetic "+f.name {
					t.Errorf("%s, taken as %v, now %v: came back as %v, want %v", f.name, f.taken, f.now, got, f.want)
				}
			}
		})
	}
}

// A link put at the file's name, or in place of its folder, after the check is not written through.
func TestRestoreDoesNotWriteThroughALinkPutThereMeanwhile(t *testing.T) {
	for name, plant := range map[string]func(t *testing.T, d, out string){
		"at the name": func(t *testing.T, d, out string) {
			if err := os.Symlink(filepath.Join(out, "y.go"), filepath.Join(d, "src", "deep", "y.go")); err != nil {
				t.Fatal(err)
			}
		},
		"at the name, to a file of the worktree": func(t *testing.T, d, out string) {
			if err := os.Symlink(filepath.Join("..", "..", "a.txt"), filepath.Join(d, "src", "deep", "y.go")); err != nil {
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
			beside := read(t, filepath.Join(d, "a.txt"))
			planted := false
			betweenCheckAndWrite = func() { planted = true; plant(t, d, out) }
			t.Cleanup(func() { betweenCheckAndWrite = func() {} })
			if _, err := Restore(cp, p, time.Now()); err == nil {
				t.Error("no error")
			}
			if left, _ := os.ReadDir(out); len(left) != 0 || !planted {
				t.Fatalf("written outside the worktree: %v (planted %v)", left, planted)
			}
			if read(t, filepath.Join(d, "a.txt")) != beside {
				t.Error("another file of the worktree was written through the link")
			}
		})
	}
}
