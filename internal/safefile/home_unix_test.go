// SPDX-License-Identifier: Apache-2.0

//go:build !windows

package safefile

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func modeOf(t *testing.T, p string) fs.FileMode {
	t.Helper()
	fi, err := os.Stat(p)
	if err != nil {
		t.Fatal(err)
	}
	return fi.Mode().Perm()
}

func open(t *testing.T, mode fs.FileMode) string {
	t.Helper()
	d := filepath.Join(t.TempDir(), "home")
	if err := os.Mkdir(d, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(d, mode); err != nil { // not by the umask
		t.Fatal(err)
	}
	return d
}

func TestHomeIsClosedToOthers(t *testing.T) {
	for _, mode := range []fs.FileMode{0o777, 0o755, 0o750, 0o711, 0o701, 0o770} {
		d := open(t, mode)
		if err := Home(d); err != nil || modeOf(t, d) != 0o700 {
			t.Errorf("a home with mode %04o: %v, now %04o", mode, err, modeOf(t, d))
		}
	}
	// a person who took a right from themselves keeps it so
	d := open(t, 0o500)
	if err := Home(d); err != nil || modeOf(t, d) != 0o500 {
		t.Errorf("a home of 0500: %v, now %04o", err, modeOf(t, d))
	}
	d = filepath.Join(t.TempDir(), "a", "b")
	if err := Home(d); err != nil || modeOf(t, d) != 0o700 {
		t.Errorf("a new home: %v, %04o", err, modeOf(t, d))
	}
}

func TestHomeMayBeALink(t *testing.T) {
	d := open(t, 0o777)
	l := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(d, l); err != nil {
		t.Fatal(err)
	}
	if got := HomeOpen(l); !strings.Contains(got, "0777") {
		t.Errorf("the home behind a link: %q", got)
	}
	if err := Home(l); err != nil || modeOf(t, d) != 0o700 {
		t.Errorf("a home that is a link: %v, its folder %04o", err, modeOf(t, d))
	}
	if fi, err := os.Lstat(l); err != nil || fi.Mode()&fs.ModeSymlink == 0 {
		t.Errorf("the link is no link any more: %v", err)
	}
}

func TestHomeOpenSaysHow(t *testing.T) {
	for mode, want := range map[fs.FileMode]string{
		0o700: "", 0o500: "",
		0o777: "can be written by other users (mode 0777)", 0o720: "can be written by other users (mode 0720)", 0o702: "can be written by other users (mode 0702)",
		0o755: "can be entered by other users (mode 0755)", 0o710: "can be entered by other users (mode 0710)", 0o704: "can be entered by other users (mode 0704)",
	} {
		d := open(t, mode)
		if got := HomeOpen(d); got != want {
			t.Errorf("%04o: %q, want %q", mode, got, want)
		}
		if modeOf(t, d) != mode {
			t.Errorf("%04o: asking changed it to %04o", mode, modeOf(t, d))
		}
	}
	if got := HomeOpen(filepath.Join(t.TempDir(), "none")); got != "" {
		t.Errorf("no home yet: %q", got)
	}
}

func TestHomeOfAnotherUser(t *testing.T) {
	d := open(t, 0o700)
	if os.Geteuid() == 0 {
		if err := os.Chown(d, 1234, 1234); err != nil {
			t.Skip("cannot give the folder away:", err)
		}
	}
	old := euid
	defer func() { euid = old }()
	euid = func() int { return 4321 }
	if got := HomeOpen(d); !strings.Contains(got, "belongs to another user") {
		t.Errorf("a home of another user, mode 0700: %q", got)
	}
	euid = func() int { return 0 }
	if got := HomeOpen(d); got != "" {
		t.Errorf("root in a user's home: %q", got)
	}
}
