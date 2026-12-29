// SPDX-License-Identifier: Apache-2.0

//go:build !windows

package plugins

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Windows refuses to replace a file that another onedroid has open: Extract goes on until that is over, and no longer
// than busyWait. A folder closed for a moment plays it here.
func TestAFileInUseIsWaitedFor(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("no folder is closed to root")
	}
	refusedOnce, wasBusy, wasWait := make(chan bool, 1), busy, busyWait
	defer func() { busy, busyWait = wasBusy, wasWait }()
	busy = func(err error) bool {
		select {
		case refusedOnce <- true:
		default:
		}
		return errors.Is(err, fs.ErrPermission)
	}
	damaged := func() (dir, folder string) {
		dir = t.TempDir()
		if _, err := Install(dir, "v1"); err != nil {
			t.Fatal(err)
		}
		folder = filepath.Join(dir, "toolkit")
		if err := os.WriteFile(filepath.Join(folder, "cli.py"), []byte("changed"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(folder, 0o500); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { os.Chmod(folder, 0o755) })
		return dir, folder
	}
	dir, folder := damaged()
	go func() {
		<-refusedOnce
		os.Chmod(folder, 0o755)
	}()
	if w, err := Install(dir, "v1"); err != nil || !w {
		t.Errorf("open for a moment: Install = %v, %v", w, err)
	}
	sameAsTree(t, "after the wait", dir)

	busyWait = 100 * time.Millisecond
	dir, _ = damaged()
	start := time.Now()
	if _, err := Install(dir, "v1"); !errors.Is(err, fs.ErrPermission) {
		t.Errorf("never free: Install = %v", err)
	}
	if took := time.Since(start); took < busyWait || took > 20*busyWait {
		t.Errorf("never free: gave up after %v", took)
	}
}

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
