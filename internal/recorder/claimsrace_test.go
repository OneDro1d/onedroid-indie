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

// The fourth check of #28, F1: openRegular's O_NONBLOCK and SameFile guards were pinned by no test, and the author's
// claim that each of the three guards is covered by the other two was false. The Lstat look comes before the open and
// the SameFile check after it, so neither stops the open itself from blocking on a FIFO swapped in between, and the
// Lstat look cannot see a link swapped in after it. These tests swap the name as fast as they can while reading it.
// (The checker's own test, round 4, readkept_race_test.go, is the model.)

// swapping renames a fresh regular file, then a fresh `other` (a FIFO, a link), over p, again and again, until stop.
func swapping(t *testing.T, p string, other func(string) error) (stop func()) {
	t.Helper()
	d := filepath.Dir(p)
	quit, gone := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(gone)
		a, b := filepath.Join(d, ".swap-a"), filepath.Join(d, ".swap-b")
		for {
			select {
			case <-quit:
				return
			default:
			}
			if os.WriteFile(a, []byte("INSIDE"), 0o600) == nil {
				os.Rename(a, p)
			}
			if other(b) == nil {
				os.Rename(b, p)
			}
		}
	}()
	return func() { close(quit); <-gone }
}

func TestReadKeptNeverBlocksOnAFIFOSwappedIn(t *testing.T) {
	p := filepath.Join(t.TempDir(), "k.pending")
	stop := swapping(t, p, func(b string) error { return syscall.Mkfifo(b, 0o600) })
	defer stop()
	done := make(chan int, 1)
	go func() {
		n := 0
		for end := time.Now().Add(2 * time.Second); time.Now().Before(end); n++ {
			readKept(p)
		}
		done <- n
	}()
	select {
	case n := <-done:
		t.Logf("%d reads, none blocked", n)
	case <-time.After(6 * time.Second):
		t.Fatalf("readKept blocked on a FIFO swapped in between the look and the open")
	}
}

func TestReadKeptNeverReadsThroughALinkSwappedIn(t *testing.T) {
	out := filepath.Join(t.TempDir(), "outside")
	os.WriteFile(out, []byte("OUTSIDE"), 0o600)
	p := filepath.Join(t.TempDir(), "k.written")
	stop := swapping(t, p, func(b string) error { return os.Symlink(out, b) })
	defer stop()
	n, inside := 0, 0
	for end := time.Now().Add(2 * time.Second); time.Now().Before(end); n++ {
		b, _, err := readKept(p)
		if err == nil && string(b) == "OUTSIDE" {
			t.Fatalf("read %d: readKept returned a file outside the store, through a link swapped in after the look", n)
		}
		if err == nil {
			inside++
		}
	}
	if inside == 0 {
		t.Fatalf("no read of the regular file succeeded in %d tries: the test proves nothing", n)
	}
	t.Logf("%d reads, %d of the regular file, none through the link", n, inside)
}

// firstSessionID guards its own open: FlagOpen's look is not the only thing between a FIFO and a blocked open (the
// fourth check, r4_fsid_open: 2 of 100 `onedroid sessions` hung under a swap).
func TestFirstSessionIDNeverBlocksOnAFIFO(t *testing.T) {
	p := filepath.Join(t.TempDir(), "r1.jsonl")
	mkfifo(t, p)
	var id string
	noHang(t, "firstSessionID", func() { id = firstSessionID(p) }, p)
	if id != "" {
		t.Errorf("an id from a FIFO: %q", id)
	}
}

// The fifth check of #28, N1: the Lstat look before the open (claimsfile.go) is what keeps a planted FIFO from being
// opened at all; O_NONBLOCK only keeps the open from waiting. A writer blocked opening the FIFO shows it: an open by
// readKept, even without waiting and closed at once, lets it through. (The checker's lstat_open_test.go is the model;
// neverOpened is in claimswap_test.go.)
func TestReadKeptNeverOpensAPlantedFIFO(t *testing.T) {
	t.Run("a FIFO at k.pending", func(t *testing.T) {
		p := filepath.Join(t.TempDir(), "k.pending")
		mkfifo(t, p)
		neverOpened(t, p, func() {
			if _, _, err := readKept(p); err == nil {
				t.Errorf("readKept read a FIFO")
			}
		})
	})
	t.Run("a link at k.submitted to a FIFO", func(t *testing.T) {
		d := t.TempDir()
		fifo := filepath.Join(d, "outside-fifo")
		mkfifo(t, fifo)
		p := filepath.Join(d, "k.submitted")
		if err := os.Symlink(fifo, p); err != nil {
			t.Skip("no symlinks here")
		}
		neverOpened(t, fifo, func() {
			if _, _, err := readKept(p); err == nil {
				t.Errorf("readKept read a FIFO through a link")
			}
		})
	})
}
