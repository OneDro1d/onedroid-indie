// SPDX-License-Identifier: Apache-2.0

package recorder

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

// The sixth check of #28, N1: the sweep and the Stop removed a .written folder with ALL it held, so a real folder the
// agent moved in at that name (renameat2 EXCHANGE with the person's folder) was emptied, and the Stop (os.RemoveAll by
// path) removed what a planted claims/ link led to (N3). Now both work through the claims folder held open and remove
// only what the store makes: in a .written, a Write's content (64 hex characters) and temps, never a folder; at a
// .pending or .submitted name, anything but a folder.

// foreign puts in dir what the store never makes there: a file of the person's and a folder with a file in it, all
// with modification time at (the sweep takes a silent session's newest time from what its .written holds).
func foreign(t *testing.T, dir string, at time.Time) []string {
	t.Helper()
	doc := filepath.Join(dir, "doc.txt")
	deep := filepath.Join(dir, "sub", "deep")
	if err := os.MkdirAll(filepath.Dir(deep), 0o700); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{doc, deep} {
		if err := os.WriteFile(p, []byte("the person's\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	for _, p := range []string{doc, deep, filepath.Dir(deep)} {
		os.Chtimes(p, at, at)
	}
	return []string{doc, deep}
}

func TestSweepRemovesOnlyWhatTheStoreMakes(t *testing.T) {
	now := time.Now()
	old := now.Add(-30 * time.Hour)
	s := Store{Dir: t.TempDir()}
	l := makeLeftovers(t, s, "zz", old)
	os.Remove(l.record) // a session killed 30 h ago: all its leftovers are stale
	temp := filepath.Join(l.written, ".x.5.tmp")
	if err := os.WriteFile(temp, []byte("raw rows\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	os.Chtimes(temp, old, old)
	theirs := foreign(t, l.written, old)
	// a folder with a name the store gives its files, holding one too: still a folder, so not the store's
	hexDir := filepath.Join(l.written, storeName(7))
	if err := os.MkdirAll(hexDir, 0o700); err != nil {
		t.Fatal(err)
	}
	inHex := filepath.Join(hexDir, storeName(8))
	if err := os.WriteFile(inHex, []byte("the person's\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{inHex, hexDir} {
		os.Chtimes(p, old, old)
	}
	theirs = append(theirs, inHex)
	os.Chtimes(l.written, old, old)
	// a real folder at the .pending name of another silent session: not the store's, left as it is
	other := filepath.Join(s.Dir, "claims", "yy.pending")
	theirs = append(theirs, foreign(t, other, old)...)
	os.Chtimes(other, old, old)

	sweepClaimsCalls(s, now, swapStarting)

	for _, p := range []string{l.pending, l.submitted, l.content, temp} {
		if exists(p) {
			t.Errorf("a stale leftover the store made is still there: %s", rel(s, p))
		}
	}
	for _, p := range theirs {
		if !exists(p) {
			t.Errorf("removed what the store never makes: %s", rel(s, p))
		}
	}
	if !exists(l.written) {
		t.Errorf("the .written folder holding the person's files was removed")
	}
	if !exists(l.line) {
		t.Errorf("the claims line was removed")
	}
}

// What the Stop and a new prompt drop (forgetClaimsCalls, forgetSubmitted: forgetIn) is only what the store makes. The
// real Stop is driven in claimsnames8_test.go and claimstop8_unix_test.go; this calls the functions alone.
func TestForgetRemovesOnlyWhatTheStoreMakes(t *testing.T) {
	now := time.Now()
	s := Store{Dir: t.TempDir()}
	l := makeLeftovers(t, s, "zz", now)
	theirs := foreign(t, l.written, now)

	forgetSubmitted(s, "zz")

	for _, p := range []string{l.pending, l.submitted, l.content} {
		if exists(p) {
			t.Errorf("forgetSubmitted left what the turn's claims calls made: %s", rel(s, p))
		}
	}
	for _, p := range theirs {
		if !exists(p) {
			t.Errorf("forgetSubmitted removed what the store never makes: %s", rel(s, p))
		}
	}
	if !exists(l.line) || !exists(l.record) {
		t.Errorf("forgetSubmitted removed the claims line or the session record")
	}

	// And with nothing of the person's in it, the .written folder itself goes.
	l2 := makeLeftovers(t, s, "xx", now)
	forgetClaimsCalls(s, "xx")
	for _, p := range []string{l2.pending, l2.content, l2.written} {
		if exists(p) {
			t.Errorf("forgetClaimsCalls left %s", rel(s, p))
		}
	}
	if !exists(l2.submitted) {
		t.Errorf("forgetClaimsCalls removed received rows (only forgetSubmitted drops them)")
	}
}

// The sixth check of #28, N3 (its Stop half): with claims/ a link to an outside folder, the Stop removed the outside
// <id>.pending, <id>.submitted and <id>.written with what it held. Now nothing is removed through the link by
// forgetSubmitted (forgetIn), which this calls alone. The seventh check of #28, F1: this test was named for the Stop
// and never ran takeSubmitted, which still removed by path. TestRealStopNeverRemovesThroughAClaimsLink
// (claimstop8_unix_test.go) drives the real Stop.
func TestForgetSubmittedNeverRemovesThroughAClaimsLink(t *testing.T) {
	s := Store{Dir: t.TempDir()}
	outside := t.TempDir()
	k := fileKey("zz")
	var theirs []string
	for _, n := range []string{k + ".pending", k + ".submitted"} {
		p := filepath.Join(outside, n)
		if err := os.WriteFile(p, []byte("precious\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		theirs = append(theirs, p)
	}
	w := filepath.Join(outside, k+".written")
	if err := os.MkdirAll(w, 0o700); err != nil {
		t.Fatal(err)
	}
	for _, n := range []string{storeName(1), "precious.txt"} {
		p := filepath.Join(w, n)
		if err := os.WriteFile(p, []byte("precious\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		theirs = append(theirs, p)
	}
	if err := os.Symlink(outside, filepath.Join(s.Dir, "claims")); err != nil {
		t.Skipf("no symlinks here: %v", err)
	}

	forgetSubmitted(s, "zz")

	for _, p := range theirs {
		if !exists(p) {
			t.Errorf("forgetSubmitted removed %s through the claims/ link", filepath.Base(p))
		}
	}
	if fi, err := os.Lstat(filepath.Join(s.Dir, "claims")); err != nil || fi.Mode()&os.ModeSymlink == 0 {
		t.Errorf("the claims/ link itself changed: %v", err)
	}
}

// The sixth check of #28, N2: with sessions/ a link out of the store, os.Root refused the record's look, and the sweep
// took the leftovers' own times: a live session's claims Write was removed an hour after it was written. A record that
// cannot be looked at now keeps the leftovers; only a record that is not there lets their times decide.
func TestSweepKeepsLeftoversWhenTheRecordCannotBeLookedAt(t *testing.T) {
	now := time.Now()
	twoHours := now.Add(-2 * time.Hour)

	t.Run("sessions/ a link out of the store, the record fresh there", func(t *testing.T) {
		s := Store{Dir: t.TempDir()}
		l := makeLeftovers(t, s, "zz", twoHours)
		outside := t.TempDir()
		if err := os.Rename(l.record, filepath.Join(outside, filepath.Base(l.record))); err != nil {
			t.Fatal(err)
		}
		os.Chtimes(filepath.Join(outside, filepath.Base(l.record)), now, now)
		if err := os.Remove(s.sessions()); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(outside, s.sessions()); err != nil {
			t.Skipf("no symlinks here: %v", err)
		}
		sweepClaimsCalls(s, now, swapStarting)
		for _, p := range []string{l.pending, l.submitted, l.content, l.written} {
			if !exists(p) {
				t.Errorf("a live session's %s was swept", rel(s, p))
			}
		}
	})

	t.Run("sessions/ a link inside the store: followed, the record found fresh", func(t *testing.T) {
		s := Store{Dir: t.TempDir()}
		l := makeLeftovers(t, s, "zz", twoHours)
		os.Chtimes(l.record, now, now)
		real := filepath.Join(s.Dir, "sessions.real")
		if err := os.Rename(s.sessions(), real); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink("sessions.real", s.sessions()); err != nil {
			t.Skipf("no symlinks here: %v", err)
		}
		sweepClaimsCalls(s, now, swapStarting)
		for _, p := range []string{l.pending, l.submitted, l.content} {
			if !exists(p) {
				t.Errorf("a live session's %s was swept", rel(s, p))
			}
		}
	})

	t.Run("no sessions/ at all: the leftovers' own times decide, and old ones go", func(t *testing.T) {
		s := Store{Dir: t.TempDir()}
		l := makeLeftovers(t, s, "zz", now.Add(-30*time.Hour))
		if err := os.RemoveAll(s.sessions()); err != nil {
			t.Fatal(err)
		}
		sweepClaimsCalls(s, now, swapStarting)
		for _, p := range []string{l.pending, l.submitted, l.content, l.written} {
			if exists(p) {
				t.Errorf("a killed session's %s was kept with no record to look at", rel(s, p))
			}
		}
	})
}

func rel(s Store, p string) string {
	r, err := filepath.Rel(s.Dir, p)
	if err != nil {
		return p
	}
	return filepath.ToSlash(r)
}
