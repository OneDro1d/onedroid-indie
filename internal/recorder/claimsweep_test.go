// SPDX-License-Identifier: Apache-2.0

package recorder

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// leftovers makes what a session's claims calls leave in the store (a pending submit, received rows, a claims
// Write's content) beside its claims line and its session record, all with modification time at.
type leftovers struct{ pending, submitted, written, content, line, record string }

func makeLeftovers(t *testing.T, s Store, session string, at time.Time) leftovers {
	t.Helper()
	k := fileKey(session)
	l := leftovers{
		pending:   pendingPath(s, session),
		submitted: submittedPath(s, session),
		written:   writtenDir(s, session),
		line:      filepath.Join(s.Dir, "claims", k+".jsonl"),
		record:    filepath.Join(s.sessions(), k+".jsonl"),
	}
	l.content = writtenPath(s, session, "onedroid-claims.jsonl")
	for _, d := range []string{l.written, s.sessions()} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	for _, p := range []string{l.pending, l.submitted, l.content, l.line, l.record} {
		if err := os.WriteFile(p, []byte("x\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	for _, p := range []string{l.pending, l.submitted, l.content, l.written, l.line, l.record} {
		os.Chtimes(p, at, at)
	}
	return l
}

func exists(p string) bool { _, err := os.Lstat(p); return err == nil }

// storeName is a name the store gives a Write's content in a .written folder (writtenPath: 64 hex characters), made
// from n; the sweep and the Stop remove only such names and temps there (the sixth check of #28, N1).
func storeName(n int) string { return fmt.Sprintf("%064x", n) }

// The check of #28, F1: the sweep at a session's start removed any session's leftovers over an hour old by their own
// file time, so a session still running lost its received rows and its claims Writes. A session's leftovers are now
// stale only when the session itself has been silent for an hour (its record had no event), and the session that is
// starting never sweeps its own (a compaction or resume of it). The claims lines and the record always stay.
func TestSweepRemovesOnlyASilentSessionsLeftovers(t *testing.T) {
	now := time.Now()
	old, fresh, future := now.Add(-2*time.Hour), now.Add(-time.Minute), now.Add(3*time.Hour)
	const starting = "bbbbbbbb-1111-2222-3333-444444444444"

	t.Run("a killed session, silent for two hours, loses its leftovers but not its claims line or record", func(t *testing.T) {
		s := Store{Dir: t.TempDir()}
		l := makeLeftovers(t, s, "killed-1", old)
		sweepClaimsCalls(s, now, starting)
		// received rows have the 24 h bound (claimsweep2_test.go)
		for _, p := range []string{l.pending, l.written} {
			if exists(p) {
				t.Errorf("still there: %s", p)
			}
		}
		for _, p := range []string{l.line, l.record} {
			if !exists(p) {
				t.Errorf("removed, but it is the record: %s", p)
			}
		}
	})

	t.Run("a session still running keeps everything, however old the leftovers' own times", func(t *testing.T) {
		s := Store{Dir: t.TempDir()}
		l := makeLeftovers(t, s, "live-1", old)
		os.Chtimes(l.record, fresh, fresh) // its last hook event, a minute ago
		sweepClaimsCalls(s, now, starting)
		for _, p := range []string{l.pending, l.submitted, l.written, l.content, l.line, l.record} {
			if !exists(p) {
				t.Errorf("a live session's file was removed: %s", p)
			}
		}
	})

	t.Run("the session that is starting keeps its own", func(t *testing.T) {
		s := Store{Dir: t.TempDir()}
		l := makeLeftovers(t, s, starting, old)
		sweepClaimsCalls(s, now, starting)
		for _, p := range []string{l.pending, l.submitted, l.written} {
			if !exists(p) {
				t.Errorf("the starting session's own file was removed: %s", p)
			}
		}
	})

	t.Run("times far in the future are stale too", func(t *testing.T) {
		s := Store{Dir: t.TempDir()}
		l := makeLeftovers(t, s, "future-1", future)
		sweepClaimsCalls(s, now, starting)
		for _, p := range []string{l.pending, l.written} {
			if exists(p) {
				t.Errorf("still there: %s", p)
			}
		}
	})

	t.Run("with no record, the newest leftover time counts", func(t *testing.T) {
		s := Store{Dir: t.TempDir()}
		l := makeLeftovers(t, s, "norecord-1", old)
		os.Remove(l.record)
		os.Chtimes(l.content, fresh, fresh) // a claims Write a minute ago, into a folder made two hours ago
		sweepClaimsCalls(s, now, starting)
		for _, p := range []string{l.pending, l.submitted, l.written, l.content} {
			if !exists(p) {
				t.Errorf("removed although the session wrote a minute ago: %s", p)
			}
		}
		os.Chtimes(l.content, old, old)
		sweepClaimsCalls(s, now, starting)
		for _, p := range []string{l.pending, l.written} {
			if exists(p) {
				t.Errorf("still there after two silent hours: %s", p)
			}
		}
	})
}
