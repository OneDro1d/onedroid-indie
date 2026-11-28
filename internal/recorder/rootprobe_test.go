// SPDX-License-Identifier: Apache-2.0

//go:build unix

package recorder

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

// What os.Root (Go 1.24) does at a name that is not a folder, which the sweep's openDirIn is built on (the fifth check
// of #28). Root.OpenRoot(name) opens the last element without O_DIRECTORY or O_NONBLOCK, so on a FIFO it WAITS for a
// writer: it cannot be used on a name that may be swapped for a FIFO. Root.OpenRoot(name+"/.") makes name a middle
// element, which os.Root opens O_DIRECTORY|O_NOFOLLOW: a FIFO fails at once (ENOTDIR), and a link is followed only
// while it stays inside the root, so a link to another folder INSIDE the root is followed (openDirIn refuses it by
// comparing the opened folder with its Lstat look).
func TestOSRootAtANameThatIsNotAFolder(t *testing.T) {
	d := t.TempDir()
	r, err := os.OpenRoot(d)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	fifo := filepath.Join(d, "f")
	mkfifo(t, fifo)
	os.Mkdir(filepath.Join(d, "in"), 0o700)
	if err := os.Symlink(t.TempDir(), filepath.Join(d, "out")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("in", filepath.Join(d, "inlink")); err != nil {
		t.Fatal(err)
	}

	// The sixth check of #28, N7: this subtest logged either way and could not fail. It now fails when OpenRoot on a
	// FIFO returns before a writer opens it (then openDirIn's "/." would no longer be what keeps the sweep from
	// waiting, and its comment would be wrong), or when it is still waiting 5 s after one did.
	t.Run("OpenRoot(fifo) waits for a writer", func(t *testing.T) {
		done := make(chan error, 1)
		go func() {
			sub, err := r.OpenRoot("f")
			if err == nil {
				sub.Close()
			}
			done <- err
		}()
		select {
		case err := <-done:
			t.Fatalf("OpenRoot on a FIFO returned with no writer (%v): it does not wait", err)
		case <-time.After(300 * time.Millisecond):
		}
		w, err := os.OpenFile(fifo, os.O_RDWR|syscall.O_NONBLOCK, 0) // a writer: the waiting open returns
		if err != nil {
			t.Fatal(err)
		}
		defer w.Close()
		select {
		case err := <-done:
			t.Logf("waited until a writer opened the FIFO, then: %v", err)
		case <-time.After(5 * time.Second):
			t.Fatalf("OpenRoot on a FIFO still waiting 5 s after a writer opened it")
		}
	})

	t.Run(`OpenRoot("f/.") fails at once`, func(t *testing.T) {
		noHang(t, `OpenRoot("f/.")`, func() {
			if sub, err := r.OpenRoot("f/."); err == nil {
				sub.Close()
				t.Errorf("opened a FIFO as a folder")
			} else {
				t.Logf("%v", err)
			}
		}, fifo)
	})

	t.Run(`OpenRoot("out/.") refuses a link out of the root`, func(t *testing.T) {
		if sub, err := r.OpenRoot("out/."); err == nil {
			sub.Close()
			t.Errorf("followed a link out of the root")
		} else {
			t.Logf("%v", err)
		}
	})

	t.Run(`OpenRoot("inlink/.") follows a link inside the root: openDirIn's SameFile check is needed`, func(t *testing.T) {
		sub, err := r.OpenRoot("inlink/.")
		if err != nil {
			t.Fatalf("did not follow a link inside the root: %v", err)
		}
		defer sub.Close()
		st, _ := sub.Lstat(".")
		in, _ := r.Lstat("in")
		link, _ := r.Lstat("inlink")
		if !os.SameFile(st, in) || os.SameFile(st, link) {
			t.Errorf("the opened folder is not the link's target")
		}
	})
}
