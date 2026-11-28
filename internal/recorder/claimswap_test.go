// SPDX-License-Identifier: Apache-2.0

//go:build unix

package recorder

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"syscall"
	"testing"
	"time"
)

// The fifth check of #28, F1-F3: the sweep looked at a folder (claims/, or claims/<k>.written) with Lstat, then listed
// and removed inside it by its name. While the agent's own process exchanged that name with a link to an outside
// folder, the sweep removed old temp-named files (and an old zz.pending) OUTSIDE the store; exchanged with a FIFO, its
// open of the folder blocked and the SessionStart hung. Every look, listing and removal is now relative to a folder
// the sweep holds open (os.Root), and the open itself can neither follow a link nor wait on a FIFO. These tests
// exchange the names as fast as they can while the sweep runs again and again. (The checker's adv28h.sh h3 (a)-(d)
// and adv28k.sh are the model.)

// exchanging exchanges the entries at a and b again and again until stop, and returns how many exchanges it made: in
// one step with renameat2(RENAME_EXCHANGE) on linux amd64/arm64 (syscall has no wrapper for it), else by three renames
// through a third name. At 8cafb3b three renames reproduced (a), (c) and (d) below but not (b), whose window needs
// both names to change between the look and the open.
func exchanging(t *testing.T, a, b string) (stop func() int) {
	t.Helper()
	hold := a + ".hold"
	quit, gone := make(chan struct{}), make(chan int, 1)
	go func() {
		n := 0
		defer func() { gone <- n }()
		ok, atomic := exchangeOnce(a, b) // renameat2 where syscall can reach it (exchange_linux_test.go)
		if ok {
			n++
		} else {
			atomic = false
		}
		t.Logf("exchange by renameat2(RENAME_EXCHANGE): %t (else three renames)", atomic)
		for {
			select {
			case <-quit:
				return
			default:
			}
			if atomic {
				if ok, _ := exchangeOnce(a, b); ok {
					n++
				}
				continue
			}
			if os.Rename(a, hold) != nil {
				continue
			}
			if os.Rename(b, a) != nil {
				os.Rename(hold, a)
				continue
			}
			if os.Rename(hold, b) != nil {
				t.Errorf("exchange: %s stuck at %s", a, hold)
				return
			}
			n++
		}
	}()
	return func() int { close(quit); return <-gone }
}

// sweepsUnderExchange runs sweepClaimsCalls again and again for d while a and b are exchanged, and calls before (when
// not nil) ahead of each sweep. It fails the test when the sweeps have not returned 5 s after d (a sweep blocked): it
// then stops the exchange and opens a and b both ways without waiting, so a sweep blocked opening a FIFO returns.
func sweepsUnderExchange(t *testing.T, s Store, a, b string, d time.Duration, before func()) {
	t.Helper()
	stop := exchanging(t, a, b)
	done := make(chan int, 1)
	go func() {
		n := 0
		for end := time.Now().Add(d); time.Now().Before(end); n++ {
			if before != nil {
				before()
			}
			sweepClaimsCalls(s, time.Now(), swapStarting)
		}
		done <- n
	}()
	select {
	case n := <-done:
		x := stop()
		t.Logf("%d sweeps, %d exchanges, none blocked", n, x)
		if n == 0 || x == 0 {
			t.Fatalf("%d sweeps and %d exchanges: the test proves nothing", n, x)
		}
	case <-time.After(d + 5*time.Second):
		x := stop()
		for i := 0; i < 500; i++ {
			for _, p := range []string{a, b} {
				if f, err := os.OpenFile(p, os.O_RDWR|syscall.O_NONBLOCK, 0); err == nil {
					f.Close()
				}
			}
			select {
			case <-done:
				i = 500
			case <-time.After(10 * time.Millisecond):
			}
		}
		t.Fatalf("a sweep blocked for 5 s while %s and %s were exchanged (%d exchanges)", filepath.Base(a), filepath.Base(b), x)
	}
}

// oldTemps makes n temp-named files (".v.<i>.tmp", as writeAtomic names them) in dir, 30 h old, holding "precious".
func oldTemps(t *testing.T, dir string, n int) {
	t.Helper()
	old := time.Now().Add(-30 * time.Hour)
	for i := 1; i <= n; i++ {
		p := filepath.Join(dir, fmt.Sprintf(".v.%d.tmp", i))
		if err := os.WriteFile(p, []byte("precious\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		os.Chtimes(p, old, old)
	}
}

// realFolder: which of a and b holds the real folder once the exchange stopped (the other is the link).
func realFolder(t *testing.T, a, b string) string {
	t.Helper()
	if fi, err := os.Lstat(a); err == nil && fi.IsDir() {
		return a
	}
	return b
}

func left(t *testing.T, dir string) int {
	t.Helper()
	es, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	return len(es)
}

// tempsIn: how many entries of dir have a temp's name, ".<name>.<digits>.tmp" (matched here, not with the code's own
// tempName, so a change to that cannot change what the test counts).
func tempsIn(t *testing.T, dir string) int {
	t.Helper()
	es, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, e := range es {
		if reTempName.MatchString(e.Name()) {
			n++
		}
	}
	return n
}

var reTempName = regexp.MustCompile(`^\..*\.[0-9]+\.tmp$`)

func TestSweepUnderAnExchange(t *testing.T) {
	const d = 2 * time.Second

	t.Run("(a) claims/q.written exchanged with a link to an outside folder of old temps: nothing outside removed", func(t *testing.T) {
		s := Store{Dir: t.TempDir()}
		claims := filepath.Join(s.Dir, "claims")
		inside := filepath.Join(claims, "q.written")
		os.MkdirAll(inside, 0o700)
		oldTemps(t, inside, 20) // the same names inside: a removal by path, after a look through the folder, would reach out
		liveRecord(t, s, "q")
		outside := t.TempDir()
		oldTemps(t, outside, 20)
		if err := os.Symlink(outside, filepath.Join(claims, "qlink")); err != nil {
			t.Fatal(err)
		}
		sweepsUnderExchange(t, s, inside, filepath.Join(claims, "qlink"), d, nil)
		if n := left(t, outside); n != 20 {
			t.Errorf("outside temp-named files left: %d of 20", n)
		}
		if n := left(t, realFolder(t, inside, filepath.Join(claims, "qlink"))); n != 0 {
			t.Errorf("old temps left in the real q.written: %d of 20 (the sweep did not work under the exchange)", n)
		}
	})

	t.Run("(b) claims/q.written exchanged with a FIFO: no sweep blocks", func(t *testing.T) {
		s := Store{Dir: t.TempDir()}
		claims := filepath.Join(s.Dir, "claims")
		os.MkdirAll(filepath.Join(claims, "q.written"), 0o700)
		liveRecord(t, s, "q")
		mkfifo(t, filepath.Join(claims, "qfifo"))
		sweepsUnderExchange(t, s, filepath.Join(claims, "q.written"), filepath.Join(claims, "qfifo"), d, nil)
	})

	t.Run("(c) claims/ exchanged with a link to an outside folder (stale zz.pending and zz.written, old temps): nothing outside removed", func(t *testing.T) {
		s := Store{Dir: t.TempDir()}
		inside := filepath.Join(s.Dir, "claims")
		outside := t.TempDir()
		for _, dir := range []string{inside, outside} { // the same names inside and out
			os.MkdirAll(filepath.Join(dir, "zz.written"), 0o700)
			oldTemps(t, dir, 20)
			for _, p := range []string{filepath.Join(dir, "zz.pending"), filepath.Join(dir, "zz.written", storeName(1))} {
				if err := os.WriteFile(p, []byte("precious\n"), 0o600); err != nil {
					t.Fatal(err)
				}
			}
		}
		// zz's record, 30 h old: zz is a silent session, so its zz.pending and zz.written are stale whatever their own
		// times, and every sweep that opens the real claims/ removes them.
		os.MkdirAll(s.sessions(), 0o700)
		rec := filepath.Join(s.sessions(), "zz.jsonl")
		os.WriteFile(rec, []byte("{}\n"), 0o600)
		old := time.Now().Add(-30 * time.Hour)
		os.Chtimes(rec, old, old)
		link := filepath.Join(s.Dir, "claimslink")
		if err := os.Symlink(outside, link); err != nil {
			t.Fatal(err)
		}
		// The sixth check of #28, F2: the real zz.pending went in the first sweep, so a removal by path that reaches
		// outside (a_leftover_removed_by_path) had one window per run and passed this test 7 runs in 10. Before every
		// sweep, the real claims/ (held open, wherever the exchange has moved it) gets its zz.pending and zz.written
		// back, so every sweep removes them while claims/ may be the link.
		held, err := os.OpenRoot(inside)
		if err != nil {
			t.Fatal(err)
		}
		defer held.Close()
		removed := 0
		again := func() {
			if _, err := held.Lstat("zz.pending"); err != nil {
				removed++
				if f, err := held.Create("zz.pending"); err == nil {
					f.Close()
				}
			}
			if _, err := held.Lstat("zz.written"); err != nil {
				held.Mkdir("zz.written", 0o700)
			}
		}
		sweepsUnderExchange(t, s, inside, link, d, again)
		t.Logf("the sweeps removed the real zz.pending %d times", removed)
		if n := left(t, outside); n != 22 {
			t.Errorf("outside files left: %d of 22", n)
		}
		for _, p := range []string{filepath.Join(outside, "zz.pending"), filepath.Join(outside, "zz.written", storeName(1))} {
			if !exists(p) {
				t.Errorf("the outside %s was removed", filepath.Base(p))
			}
		}
		if removed == 0 {
			t.Errorf("no sweep removed the real zz.pending (the sweep did not work under the exchange)")
		}
		if n := tempsIn(t, realFolder(t, inside, link)); n != 0 {
			t.Errorf("old temps left in the real claims/: %d of 20 (the sweep did not work under the exchange)", n)
		}
	})

	// A link that stays inside the Root is followed by os.Root (rootprobe_test.go): only openDirIn's SameFile check, the
	// opened folder against the look, refuses one swapped in between the look and the open.
	t.Run("(e) claims/q.written exchanged with a link to another folder inside claims/: nothing there removed", func(t *testing.T) {
		s := Store{Dir: t.TempDir()}
		claims := filepath.Join(s.Dir, "claims")
		os.MkdirAll(filepath.Join(claims, "q.written"), 0o700)
		liveRecord(t, s, "q")
		other := filepath.Join(claims, "zz-other") // not a key's name, not a temp's: the sweep never looks inside it
		os.MkdirAll(other, 0o700)
		oldTemps(t, other, 20)
		if err := os.Symlink("zz-other", filepath.Join(claims, "qlink")); err != nil {
			t.Fatal(err)
		}
		sweepsUnderExchange(t, s, filepath.Join(claims, "q.written"), filepath.Join(claims, "qlink"), d, nil)
		if n := left(t, other); n != 20 {
			t.Errorf("temp-named files left in claims/zz-other: %d of 20", n)
		}
	})

	t.Run("(f) claims/ exchanged with a link to another folder inside the store: nothing there removed", func(t *testing.T) {
		s := Store{Dir: t.TempDir()}
		os.MkdirAll(filepath.Join(s.Dir, "claims"), 0o700)
		other := filepath.Join(s.Dir, "verdicts")
		os.MkdirAll(other, 0o700)
		oldTemps(t, other, 20)
		zz := filepath.Join(other, "zz.pending") // no record: stale by its own time
		os.WriteFile(zz, []byte("precious\n"), 0o600)
		old := time.Now().Add(-30 * time.Hour)
		os.Chtimes(zz, old, old)
		if err := os.Symlink("verdicts", filepath.Join(s.Dir, "claimslink")); err != nil {
			t.Fatal(err)
		}
		sweepsUnderExchange(t, s, filepath.Join(s.Dir, "claims"), filepath.Join(s.Dir, "claimslink"), d, nil)
		if n := left(t, other); n != 21 {
			t.Errorf("files left in verdicts/: %d of 21", n)
		}
	})

	t.Run("(d) claims/ exchanged with a FIFO: no sweep blocks", func(t *testing.T) {
		s := Store{Dir: t.TempDir()}
		os.MkdirAll(filepath.Join(s.Dir, "claims"), 0o700)
		mkfifo(t, filepath.Join(s.Dir, "claimsfifo"))
		sweepsUnderExchange(t, s, filepath.Join(s.Dir, "claims"), filepath.Join(s.Dir, "claimsfifo"), d, nil)
	})
}

// A claims/ or a .written that is a FIFO, or a link to one, makes the sweep skip it at once: it is never opened (a
// writer waiting on the FIFO is not let through, the checker's lstat_open_test.go idea) and nothing blocks.
func TestSweepNeverOpensAFIFOAtAFolderName(t *testing.T) {
	for _, c := range []struct{ name, at string }{
		{"claims/ a FIFO", "claims"},
		{"claims/k.written a FIFO", "claims/k.written"},
	} {
		t.Run(c.name, func(t *testing.T) {
			s := Store{Dir: t.TempDir()}
			os.MkdirAll(filepath.Join(s.Dir, "claims"), 0o700)
			p := filepath.Join(s.Dir, filepath.FromSlash(c.at))
			if c.at == "claims" {
				os.Remove(p)
			}
			mkfifo(t, p)
			old := time.Now().Add(-30 * time.Hour)
			os.Chtimes(p, old, old)
			neverOpened(t, p, func() {
				noHang(t, "sweepClaimsCalls", func() { sweepClaimsCalls(s, time.Now(), swapStarting) }, p)
			})
		})
	}
}

// neverOpened runs f with a writer blocked opening the FIFO at fifo, and fails the test when f let it through (opened
// the FIFO, even without waiting and closing it at once).
func neverOpened(t *testing.T, fifo string, f func()) {
	t.Helper()
	opened := make(chan struct{})
	go func() {
		if w, err := os.OpenFile(fifo, os.O_WRONLY, 0); err == nil { // waits until some reader opens the FIFO
			w.Close()
		}
		close(opened)
	}()
	time.Sleep(50 * time.Millisecond)
	f()
	select {
	case <-opened:
		t.Errorf("the FIFO at %s was opened: the writer waiting on it got through", filepath.Base(fifo))
	case <-time.After(300 * time.Millisecond):
		if r, err := os.OpenFile(fifo, os.O_RDONLY|syscall.O_NONBLOCK, 0); err == nil { // let the writer go
			<-opened
			r.Close()
		}
	}
}
