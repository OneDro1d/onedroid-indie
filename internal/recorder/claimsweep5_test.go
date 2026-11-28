// SPDX-License-Identifier: Apache-2.0

package recorder

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"
)

const swapStarting = "bbbbbbbb-1111-2222-3333-444444444444"

// liveRecord gives session q a fresh record: q is live, so the per-key sweep keeps what it has; only the temp sweep
// looks inside q.written.
func liveRecord(t *testing.T, s Store, session string) {
	t.Helper()
	os.MkdirAll(s.sessions(), 0o700)
	if err := os.WriteFile(filepath.Join(s.sessions(), fileKey(session)+".jsonl"), []byte("{}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
}

// The fifth check of #28 (r5_st_written_stat, r5_st_written_no_isdir): with nothing racing, a claims/<k>.written, or
// claims/ itself, that is a planted link (to a folder outside the store, or to another folder inside it) is never
// followed: nothing in the folder it points to is removed, however old and temp-named.
func TestSweepNeverFollowsAPlantedFolderLink(t *testing.T) {
	now := time.Now()
	old := now.Add(-30 * time.Hour)
	fill := func(t *testing.T, dir string) []string {
		t.Helper()
		os.MkdirAll(dir, 0o700)
		var ps []string
		for i := 1; i <= 5; i++ {
			ps = append(ps, filepath.Join(dir, fmt.Sprintf(".v.%d.tmp", i)))
		}
		ps = append(ps, filepath.Join(dir, "zz.pending"), filepath.Join(dir, "zz.written"))
		for _, p := range ps {
			if filepath.Ext(p) == ".written" {
				os.MkdirAll(p, 0o700)
			} else {
				os.WriteFile(p, []byte("precious\n"), 0o600)
			}
			os.Chtimes(p, old, old)
		}
		return ps
	}
	link := func(t *testing.T, target, at string) {
		t.Helper()
		os.MkdirAll(filepath.Dir(at), 0o700)
		if err := os.Symlink(target, at); err != nil {
			t.Skip("no symlinks here")
		}
		os.Chtimes(at, now, now)
	}
	check := func(t *testing.T, ps []string) {
		t.Helper()
		for _, p := range ps {
			if !exists(p) {
				t.Errorf("removed through a link: %s", p)
			}
		}
	}

	t.Run("claims/q.written a link to an outside folder of old temps", func(t *testing.T) {
		s := Store{Dir: t.TempDir()}
		ps := fill(t, t.TempDir())
		link(t, filepath.Dir(ps[0]), filepath.Join(s.Dir, "claims", "q.written"))
		liveRecord(t, s, "q")
		sweepClaimsCalls(s, now, swapStarting)
		check(t, ps)
	})

	t.Run("claims/q.written a link to another folder inside the store", func(t *testing.T) {
		s := Store{Dir: t.TempDir()}
		ps := fill(t, filepath.Join(s.Dir, "verdicts"))
		link(t, filepath.Join("..", "verdicts"), filepath.Join(s.Dir, "claims", "q.written"))
		liveRecord(t, s, "q")
		sweepClaimsCalls(s, now, swapStarting)
		check(t, ps)
	})

	t.Run("claims/ a link to another folder inside the store", func(t *testing.T) {
		s := Store{Dir: t.TempDir()}
		ps := fill(t, filepath.Join(s.Dir, "verdicts"))
		link(t, "verdicts", filepath.Join(s.Dir, "claims"))
		sweepClaimsCalls(s, now, swapStarting)
		check(t, ps)
	})

	t.Run("a temp-named link in claims/ is not a temp", func(t *testing.T) {
		s := Store{Dir: t.TempDir()}
		ps := fill(t, filepath.Join(s.Dir, "verdicts"))
		l := filepath.Join(s.Dir, "claims", ".L.1.tmp")
		link(t, filepath.Join("..", "verdicts", ".v.1.tmp"), l)
		os.Chtimes(ps[0], old, old)
		sweepClaimsCalls(s, now, swapStarting)
		if !exists(l) {
			t.Errorf("a temp-named link was removed")
		}
		check(t, ps)
	})
}

// The fifth check of #28, N3: a temp dated more than safefile.StaleTempAge in the FUTURE is stale too, as the per-key
// rule already treats the future; a minute ahead (a clock a little off) is kept.
func TestSweepRemovesFutureDatedTemps(t *testing.T) {
	now := time.Now()
	s := Store{Dir: t.TempDir()}
	dir := filepath.Join(s.Dir, "claims")
	w := filepath.Join(dir, fileKey("killed-2")+".written")
	os.MkdirAll(w, 0o700)
	mk := func(p string, ahead time.Duration) string {
		os.WriteFile(p, []byte("raw rows\n"), 0o600)
		at := now.Add(ahead)
		os.Chtimes(p, at, at)
		return p
	}
	farTop := mk(filepath.Join(dir, "."+fileKey("killed-2")+".pending.9.tmp"), 48*time.Hour)
	farIn := mk(filepath.Join(w, ".0123abcd.9.tmp"), 48*time.Hour)
	near := mk(filepath.Join(dir, "."+fileKey("killed-2")+".pending.10.tmp"), time.Minute)
	liveRecord(t, s, "killed-2") // keeps the .written folder itself: only the temps are under test
	sweepClaimsCalls(s, now, swapStarting)
	for _, p := range []string{farTop, farIn} {
		if exists(p) {
			t.Errorf("a temp dated 2 days in the future is still there: %s", filepath.Base(p))
		}
	}
	if !exists(near) {
		t.Errorf("a temp a minute in the future was removed")
	}
}
