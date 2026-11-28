// SPDX-License-Identifier: Apache-2.0

//go:build unix

package recorder

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

// The eighth check of #28, its final report (F3/F4): guards that could be dropped with every suite passing.
//
// G1. readKeptIn refuses what it opened unless it is the very file its Lstat look saw (os.SameFile). os.Root follows a
// link that stays inside the folder, so without that check a link to another file in claims/, renamed over
// <k>.submitted between the look (a regular file) and the open, made the Stop take that file's content as the rows
// the turn submitted. TestTakeSubmittedNeverTakesALinkSwappedIn renames, again and again, a regular <k>.submitted and
// a link to claims/other.rows over the name while takeSubmitted runs.
//
// G2. openStore opens the store as dir+"/.", which fails at once when the store is a FIFO; os.OpenRoot(dir) waits for
// a writer. Every claims call opens the store through openClaims, and the sweep of silent sessions through openStore
// too. TestClaimsCallsNeverBlockOnAFIFOStore calls each of them, with the store (VALOR_HOME) a FIFO, under noHang's
// deadline.

// TestTakeSubmittedNeverTakesALinkSwappedIn (G1): claims/other.rows holds other rows, in the kept form, so a read that
// follows the link would take them. <k>.submitted is replaced again and again, by rename, with a regular file of the
// session's rows and with a link to other.rows, while takeSubmitted runs again and again for about 2 s. It must never
// return other.rows' content, and other.rows stays as it was.
func TestTakeSubmittedNeverTakesALinkSwappedIn(t *testing.T) {
	const d = 2 * time.Second
	mine, theirs := keptBytes(t, insideRows), keptBytes(t, plantedRows)
	s := Store{Dir: t.TempDir()}
	claims := filepath.Join(s.Dir, "claims")
	must(t, os.MkdirAll(claims, 0o700))
	other := filepath.Join(claims, "other.rows")
	must(t, os.WriteFile(other, theirs, 0o600))
	name := submittedPath(s, sess)
	if err := os.Symlink("other.rows", filepath.Join(claims, "probe.link")); err != nil {
		t.Skipf("no symlinks here: %v", err)
	}
	os.Remove(filepath.Join(claims, "probe.link"))

	quit, gone := make(chan struct{}), make(chan [2]int, 1)
	go func() {
		files, links := 0, 0
		defer func() { gone <- [2]int{files, links} }()
		reg, lnk := filepath.Join(claims, "r.swap"), filepath.Join(claims, "l.swap")
		for {
			select {
			case <-quit:
				return
			default:
			}
			if os.WriteFile(reg, mine, 0o600) == nil && os.Rename(reg, name) == nil {
				files++
			}
			if os.Symlink("other.rows", lnk) == nil && os.Rename(lnk, name) == nil {
				links++
			}
		}
	}()
	n, taken, wrong := 0, 0, 0
	for end := time.Now().Add(d); time.Now().Before(end); n++ {
		var rows string
		var ok bool
		noHang(t, "takeSubmitted with a link swapped in at "+filepath.Base(name), func() { rows, ok = takeSubmitted(s, sess) })
		switch {
		case ok && rows == insideRows:
			taken++
		case ok:
			wrong++
			if wrong <= 3 {
				t.Errorf("takeSubmitted returned rows that are not the session's (a link's target): %q", rows)
			}
		}
	}
	close(quit)
	sw := <-gone
	t.Logf("%d calls, %d took the session's rows, %d took other rows; %d regular files and %d links renamed in", n, taken, wrong, sw[0], sw[1])
	if wrong > 0 {
		t.Errorf("takeSubmitted took the content of claims/other.rows through a link %d times", wrong)
	}
	if n == 0 || taken == 0 || sw[1] == 0 {
		t.Fatalf("%d calls, %d took rows, %d links renamed in: the test proves nothing", n, taken, sw[1])
	}
	if b, err := os.ReadFile(other); err != nil || string(b) != string(theirs) {
		t.Errorf("claims/other.rows changed: %q, %v", b, err)
	}
}

// TestClaimsCallsNeverBlockOnAFIFOStore (G2): the store folder (VALOR_HOME) is a FIFO, as after SessionStart a process
// put one at its name. Each claims call that opens the store (openClaims: takeSubmitted, forgetIn, dropPendingCall,
// ReceiveSubmitted for the command, SubmittedKept, written, keepPending, keepWritten; and the sweep) returns within
// noHang's 5 s, keeps nothing, receives nothing, and leaves the FIFO as it is.
func TestClaimsCallsNeverBlockOnAFIFOStore(t *testing.T) {
	const f = "/w/onedroid-claims.jsonl"
	for _, c := range []struct {
		name string
		run  func(t *testing.T, s Store)
	}{
		{"takeSubmitted", func(t *testing.T, s Store) {
			if rows, ok := takeSubmitted(s, sess); ok {
				t.Errorf("takeSubmitted took rows from a FIFO store: %q", rows)
			}
		}},
		{"forgetSubmitted", func(t *testing.T, s Store) { forgetSubmitted(s, sess) }},
		{"forgetClaimsCalls", func(t *testing.T, s Store) { forgetClaimsCalls(s, sess) }},
		{"dropPendingCall", func(t *testing.T, s Store) { dropPendingCall(s, sess, "toolu_b") }},
		{"ReceiveSubmitted (heredoc)", func(t *testing.T, s Store) {
			if r := ReceiveSubmitted(s, sess, plantedRows, "", time.Minute); r.OK {
				t.Errorf("ReceiveSubmitted received rows into a FIFO store: %+v", r)
			}
		}},
		{"ReceiveSubmitted (file)", func(t *testing.T, s Store) {
			if r := ReceiveSubmitted(s, sess, plantedRows, f, time.Minute); r.OK {
				t.Errorf("ReceiveSubmitted received rows into a FIFO store: %+v", r)
			}
		}},
		{"ReceiveSubmitted, the session unknown", func(t *testing.T, s Store) {
			if r := ReceiveSubmitted(s, "", plantedRows, "", time.Minute); r.OK {
				t.Errorf("ReceiveSubmitted received rows into a FIFO store: %+v", r)
			}
		}},
		{"SubmittedKept", func(t *testing.T, s Store) {
			if SubmittedKept(s, sess, plantedRows, time.Minute) {
				t.Errorf("SubmittedKept found a kept call in a FIFO store")
			}
		}},
		{"written", func(t *testing.T, s Store) {
			if got, ok := written(s, sess, f); ok {
				t.Errorf("written read a claims Write's content from a FIFO store: %q", got)
			}
		}},
		{"keepPending", func(t *testing.T, s Store) { keepPending(s, sess, plantedRows, "", "toolu_n") }},
		{"keepWritten", func(t *testing.T, s Store) { keepWritten(s, sess, f, insideRows) }},
		{"sweepClaimsCalls", func(t *testing.T, s Store) { sweepClaimsCalls(s, time.Now(), swapStarting) }},
	} {
		t.Run(c.name, func(t *testing.T) {
			p := filepath.Join(t.TempDir(), "store")
			mkfifo(t, p)
			s := Store{Dir: p}
			noHang(t, c.name+" with the store a FIFO", func() { c.run(t, s) }, p)
			if got := shape(p); got != "fifo" {
				t.Errorf("the store is no longer the FIFO: %s", got)
			}
		})
	}
}
