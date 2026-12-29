// SPDX-License-Identifier: Apache-2.0

//go:build !windows

package plugins

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The owner of a file can change it after the check, whatever its bits say: only this account's files and root's count.
// As root the test gives files to another account. Any other account cannot, so there the test plays another account.
func TestWhatAnotherAccountOwnsDoesNotCount(t *testing.T) {
	if b, err := os.ReadFile("/etc/passwd"); err == nil && !holds("/etc/passwd", b) {
		t.Error("a file of root's does not count")
	}
	dir := t.TempDir()
	if _, err := Install(dir, "v1"); err != nil {
		t.Fatal(err)
	}
	folder := filepath.Join(dir, "toolkit")
	file := filepath.Join(folder, "cli.py")
	b, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	refused := func(p string) {
		t.Helper()
		if _, err := Install(dir, "v1"); err == nil || !strings.Contains(err.Error(), p+" belongs to another account") {
			t.Errorf("Install = %v, want an error about %s", err, p)
		}
	}
	if me := os.Geteuid(); me != 0 {
		euid = func() int { return me + 1 }
		defer func() { euid = os.Geteuid }()
		if holds(file, b) {
			t.Error("a file of another account counts")
		}
		refused(dir)
		return
	}
	give := func(p string, uid int) {
		t.Helper()
		if err := os.Chown(p, uid, -1); err != nil {
			t.Fatal(err)
		}
	}
	give(file, 12345)
	if w, err := Install(dir, "v1"); err != nil || !w || !holds(file, b) {
		t.Errorf("a file of another account: Install = %v, %v", w, err)
	}
	give(folder, 12345)
	refused(folder)
	give(folder, 0)
	give(dir, 12345)
	refused(dir)
}
