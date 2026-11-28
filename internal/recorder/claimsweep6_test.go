// SPDX-License-Identifier: Apache-2.0

package recorder

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// The sixth check of #28, F1: no test swept a folder of more than a few names, so a namesIn that read only part of a
// folder (r6_nm_first_100: Readdirnames(100)) passed every suite while its binary kept killed sessions' leftovers, raw
// rows and all, for good. A real store keeps one claims line (claims/<id>.jsonl) per session it has seen and never
// removes it, so its claims/ holds more than 100 names once it has seen 100 sessions. One sweep of such a folder must
// remove every stale leftover and temp and keep every claims line and every live session's files; so must one sweep
// of a .written folder of more than 100 entries (its temps are swept, and a stale one is removed with all it holds).
// In each case more than 100 entries of the folder must go, so a listing cut at 100 names misses some of them.
func TestSweepReadsAFolderOfHundredsOfNames(t *testing.T) {
	now := time.Now()
	old, fresh := now.Add(-30*time.Hour), now.Add(-time.Minute)

	type store struct {
		Store
		t          *testing.T
		keep, gone []string
	}
	newStore := func(t *testing.T) *store {
		s := &store{Store: Store{Dir: t.TempDir()}, t: t}
		if err := os.MkdirAll(filepath.Join(s.Dir, "claims"), 0o700); err != nil {
			t.Fatal(err)
		}
		return s
	}
	mk := func(s *store, p string, at time.Time) string {
		s.t.Helper()
		if err := os.WriteFile(p, []byte("raw rows\n"), 0o600); err != nil {
			s.t.Fatal(err)
		}
		os.Chtimes(p, at, at)
		return p
	}
	// killed: a session killed 30 h ago (no record) with a pending call, received rows and a claims Write's content,
	// and n more entries in its .written folder: all of it goes, its claims line stays.
	killed := func(s *store, session string, n int) leftovers {
		l := makeLeftovers(s.t, s.Store, session, old)
		os.Remove(l.record)
		for i := 0; i < n; i++ {
			s.gone = append(s.gone, mk(s, filepath.Join(l.written, storeName(i)), old))
		}
		os.Chtimes(l.written, old, old)
		s.gone = append(s.gone, l.pending, l.submitted, l.written, l.content)
		s.keep = append(s.keep, l.line)
		return l
	}
	// live: a session with a record a minute old, its leftovers' own times 30 h old, and in its .written folder n
	// Writes' contents (kept), n temps 30 h old (swept) and 5 temps a minute old (kept).
	live := func(s *store, session string, n int) leftovers {
		l := makeLeftovers(s.t, s.Store, session, old)
		os.Chtimes(l.record, fresh, fresh)
		s.keep = append(s.keep, l.pending, l.submitted, l.written, l.content, l.line, l.record)
		for i := 0; i < n; i++ {
			s.keep = append(s.keep, mk(s, filepath.Join(l.written, storeName(1000+i)), old))
			s.gone = append(s.gone, mk(s, filepath.Join(l.written, fmt.Sprintf(".c%03d.%d.tmp", i, 3000+i)), old))
		}
		for i := 0; i < 5; i++ {
			s.keep = append(s.keep, mk(s, filepath.Join(l.written, fmt.Sprintf(".n%d.%d.tmp", i, 4000+i)), fresh))
		}
		return l
	}
	moreThan100 := func(s *store, dirs ...string) {
		s.t.Helper()
		for _, d := range dirs {
			if es, err := os.ReadDir(d); err != nil || len(es) <= 100 {
				s.t.Fatalf("%s holds %d names, not more than 100: the test proves nothing", d, len(es))
			}
		}
	}
	// check sweeps once and counts, folder by folder, what is wrong.
	check := func(s *store) {
		t := s.t
		t.Helper()
		sweepClaimsCalls(s.Store, now, swapStarting)
		report := func(what string, ps []string, wrong func(string) bool) {
			t.Helper()
			by, of := map[string]int{}, map[string]int{}
			var dirs []string
			for _, p := range ps {
				rel, _ := filepath.Rel(s.Dir, filepath.Dir(p))
				d := filepath.ToSlash(rel)
				if of[d] == 0 {
					dirs = append(dirs, d)
				}
				of[d]++
				if wrong(p) {
					by[d]++
				}
			}
			for _, d := range dirs {
				if by[d] > 0 {
					t.Errorf("%s, in %s/: %d of %d", what, d, by[d], of[d])
				}
			}
		}
		report("after one sweep, stale leftovers and temps still there", s.gone, exists)
		report("claims lines and live sessions' files removed", s.keep, func(p string) bool { return !exists(p) })
	}

	t.Run("claims/ of 300 claims lines, 10 killed sessions' leftovers and 120 stale temps", func(t *testing.T) {
		s := newStore(t)
		dir := filepath.Join(s.Dir, "claims")
		for i := 0; i < 300; i++ {
			s.keep = append(s.keep, mk(s, filepath.Join(dir, fmt.Sprintf("seen-%03d.jsonl", i)), old))
		}
		for i := 0; i < 10; i++ {
			killed(s, fmt.Sprintf("killed-%02d", i), 0)
		}
		for i := 0; i < 120; i++ { // temps a killed hook left, 30 h old
			s.gone = append(s.gone, mk(s, filepath.Join(dir, fmt.Sprintf(".killed-%03d.pending.%d.tmp", i, 1000+i)), old))
		}
		for i := 0; i < 5; i++ { // a live write's, a minute old
			s.keep = append(s.keep, mk(s, filepath.Join(dir, fmt.Sprintf(".live-%d.pending.%d.tmp", i, 2000+i)), fresh))
		}
		for i := 0; i < 5; i++ {
			live(s, fmt.Sprintf("live-%d", i), 0)
		}
		moreThan100(s, dir)
		check(s)
	})

	t.Run("a killed session's .written of 150 entries and a live one's of 305", func(t *testing.T) {
		s := newStore(t)
		k := killed(s, "killed-big", 150)
		l := live(s, "live-big", 150)
		moreThan100(s, k.written, l.written)
		check(s)
	})
}

// The sixth check of #28, D (r6_rec_by_path and r6_rec_stat survived, "pinned neither way"): the sweep looks at a
// session's record through the store it holds open, as at everything else, and never follows the record's name.
// A sessions/ that is a link out of the store is not followed: an old record there does not make the session look
// gone, and since the record cannot be looked at, the session is kept (the seventh round's N2: only "no record"
// lets the leftovers' own times decide). A link inside the store is followed. A record that is itself a link counts
// by the link's own time, not by what it points to.
func TestSweepLooksAtTheRecordOnlyInsideTheStore(t *testing.T) {
	now := time.Now()
	old := now.Add(-2 * time.Hour)
	symlink := func(t *testing.T, target, at string) {
		t.Helper()
		if err := os.Symlink(target, at); err != nil {
			t.Skip("no symlinks here")
		}
	}
	freshRecord := func(t *testing.T, dir string) {
		t.Helper()
		os.MkdirAll(dir, 0o700)
		if err := os.WriteFile(filepath.Join(dir, "a.jsonl"), []byte("{}\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	t.Run("sessions/ a link out of the store: an old record there is not read", func(t *testing.T) {
		s := Store{Dir: t.TempDir()}
		l := makeLeftovers(t, s, "a", old)
		os.RemoveAll(s.sessions())
		outside := t.TempDir()
		freshRecord(t, outside) // a session that looks gone, but only through a link out of the store
		rec := filepath.Join(outside, "a.jsonl")
		os.Chtimes(rec, old, old)
		symlink(t, outside, s.sessions())
		sweepClaimsCalls(s, now, swapStarting)
		for _, p := range []string{l.pending, l.submitted, l.written, l.content} {
			if !exists(p) {
				t.Errorf("removed by an old record read through a link out of the store: %s", filepath.Base(p))
			}
		}
		if !exists(rec) {
			t.Errorf("the outside record was removed")
		}
	})

	t.Run("sessions/ a link inside the store: the record is read", func(t *testing.T) {
		s := Store{Dir: t.TempDir()}
		l := makeLeftovers(t, s, "a", old)
		os.RemoveAll(s.sessions())
		freshRecord(t, filepath.Join(s.Dir, "sessions.real"))
		symlink(t, "sessions.real", s.sessions())
		sweepClaimsCalls(s, now, swapStarting)
		for _, p := range []string{l.pending, l.submitted, l.written, l.content} {
			if !exists(p) {
				t.Errorf("a live session's file was removed: %s", filepath.Base(p))
			}
		}
	})

	t.Run("a record that is a link counts by its own time, not its target's", func(t *testing.T) {
		s := Store{Dir: t.TempDir()}
		l := makeLeftovers(t, s, "a", old)
		os.Remove(l.record)
		target := filepath.Join(s.sessions(), "old-target")
		os.WriteFile(target, []byte("{}\n"), 0o600)
		os.Chtimes(target, old, old)
		symlink(t, "old-target", l.record) // the link itself is made now
		sweepClaimsCalls(s, now, swapStarting)
		for _, p := range []string{l.pending, l.submitted, l.written, l.content} {
			if !exists(p) {
				t.Errorf("removed by the link's target's time: %s", filepath.Base(p))
			}
		}
	})
}
