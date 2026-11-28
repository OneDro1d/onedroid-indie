// SPDX-License-Identifier: Apache-2.0

package recorder

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

// one makes a single leftover (and, when record is set, the session record) with modification time at.
func one(t *testing.T, s Store, session, ext string, record bool, at time.Time) string {
	t.Helper()
	k := fileKey(session)
	p := filepath.Join(s.Dir, "claims", k+ext)
	if err := os.MkdirAll(filepath.Join(s.Dir, "claims"), 0o700); err != nil {
		t.Fatal(err)
	}
	if ext == ".written" {
		os.MkdirAll(p, 0o700)
		os.WriteFile(filepath.Join(p, storeName(1)), []byte("x\n"), 0o600)
		os.Chtimes(filepath.Join(p, storeName(1)), at, at)
	} else {
		os.WriteFile(p, []byte("x\n"), 0o600)
	}
	os.Chtimes(p, at, at)
	if record {
		os.MkdirAll(s.sessions(), 0o700)
		r := filepath.Join(s.sessions(), k+".jsonl")
		os.WriteFile(r, []byte("x\n"), 0o600)
		os.Chtimes(r, at, at)
	}
	return p
}

// The second check of #28: what its round-2 mutants showed no test pinned (F3), and received rows' longer bound (F2).
func TestSweepBoundsEachLeftover(t *testing.T) {
	now := time.Now()
	const starting = "bbbbbbbb-1111-2222-3333-444444444444"
	cases := []struct {
		name, ext string
		record    bool
		age       time.Duration // how long ago the session's last time was; negative is in the future
		swept     bool
	}{
		{"a lone claims Write's content, silent 2 h, no record", ".written", false, 2 * time.Hour, true},
		{"a lone pending call, silent 2 h, with record", ".pending", true, 2 * time.Hour, true},
		{"a pending call, silent 59 min", ".pending", true, 59 * time.Minute, false},
		{"a pending call, silent 61 min", ".pending", true, 61 * time.Minute, true},
		{"a pending call, record 10 s in the future", ".pending", true, -10 * time.Second, false},
		{"a pending call, record 2 h in the future", ".pending", true, -2 * time.Hour, true},
		{"received rows, silent 2 h (a dialog left open)", ".submitted", true, 2 * time.Hour, false},
		{"received rows, silent 23 h", ".submitted", true, 23 * time.Hour, false},
		{"received rows, silent 25 h", ".submitted", true, 25 * time.Hour, true},
		{"lone received rows, silent 25 h, no record", ".submitted", false, 25 * time.Hour, true},
		// the third check of #28, F2: received rows' bound in the future was pinned by no test
		{"received rows, record 2 h in the future (the clock went back)", ".submitted", true, -2 * time.Hour, false},
		{"received rows, record 23 h in the future", ".submitted", true, -23 * time.Hour, false},
		{"received rows, record 25 h in the future", ".submitted", true, -25 * time.Hour, true},
		// N9: a lone file leftover's own time counts, with no record
		{"a lone pending call, 10 min, no record", ".pending", false, 10 * time.Minute, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			s := Store{Dir: t.TempDir()}
			p := one(t, s, "killed-1", c.ext, c.record, now.Add(-c.age))
			sweepClaimsCalls(s, now, starting)
			if _, err := os.Lstat(p); (err != nil) != c.swept {
				t.Errorf("swept = %t, want %t", err != nil, c.swept)
			}
		})
	}

	t.Run("the starting session keeps its own, with an id that is hashed into its file key", func(t *testing.T) {
		s := Store{Dir: t.TempDir()}
		odd := "odd/session id"
		if fileKey(odd) == odd {
			t.Fatalf("setup: %q is not hashed", odd)
		}
		p := one(t, s, odd, ".pending", true, now.Add(-2*time.Hour))
		sweepClaimsCalls(s, now, odd)
		if _, err := os.Lstat(p); err != nil {
			t.Errorf("the starting session's own pending call was removed")
		}
	})

	// The third check of #28, N9: with no record, the NEWEST leftover time counts, whichever leftover it is.
	t.Run("with no record, a fresh pending call keeps an older claims Write's content", func(t *testing.T) {
		s := Store{Dir: t.TempDir()}
		p := one(t, s, "norecord-2", ".pending", false, now.Add(-5*time.Minute))
		w := one(t, s, "norecord-2", ".written", false, now.Add(-2*time.Hour))
		sweepClaimsCalls(s, now, starting)
		if !exists(p) || !exists(w) {
			t.Errorf("removed although the session's pending call is 5 min old: pending %t, written %t", exists(p), exists(w))
		}
	})

	// N9: a leftover that is a link counts by the link's own time, never its target's (the target is outside the store).
	t.Run("a claims Write folder that is a fresh link to an old folder is kept by the link's time", func(t *testing.T) {
		s := Store{Dir: t.TempDir()}
		outside := t.TempDir()
		os.WriteFile(filepath.Join(outside, "f"), []byte("precious\n"), 0o600)
		old := now.Add(-2 * time.Hour)
		os.Chtimes(filepath.Join(outside, "f"), old, old)
		os.Chtimes(outside, old, old)
		os.MkdirAll(filepath.Join(s.Dir, "claims"), 0o700)
		link := filepath.Join(s.Dir, "claims", fileKey("linked-1")+".written")
		if err := os.Symlink(outside, link); err != nil {
			t.Skip("no symlinks here")
		}
		sweepClaimsCalls(s, now, starting) // the link itself was made just now
		if !exists(link) {
			t.Errorf("a link made just now was swept by its target's time")
		}
		if b, _ := os.ReadFile(filepath.Join(outside, "f")); string(b) != "precious\n" {
			t.Errorf("the file outside the store changed")
		}
	})

	t.Run("a claims folder that is a link: nothing outside the store is swept", func(t *testing.T) {
		s := Store{Dir: t.TempDir()}
		outside := t.TempDir()
		target := filepath.Join(outside, "killed-1.pending")
		os.WriteFile(target, []byte("x\n"), 0o600)
		old := now.Add(-2 * time.Hour)
		os.Chtimes(target, old, old)
		if err := os.Symlink(outside, filepath.Join(s.Dir, "claims")); err != nil {
			t.Skip("no symlinks here")
		}
		sweepClaimsCalls(s, now, starting)
		if _, err := os.Lstat(target); err != nil {
			t.Errorf("a file outside the store was removed")
		}
	})
}
