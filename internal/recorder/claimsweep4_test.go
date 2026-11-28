// SPDX-License-Identifier: Apache-2.0

package recorder

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// The fourth check of #28, N1: a claims hook killed inside writeAtomic leaves its temp file (".<name>.<digits>.tmp",
// holding the raw rows) in claims/ or in a .written folder, and nothing removed it: the sweep's globs never match a
// temp, and safefile removes a stale temp only at the next write of the same name. The sweep now removes every temp
// older than safefile.StaleTempAge, and keeps a fresh one (a live write's temp lives for milliseconds).
func TestSweepRemovesStaleTempFiles(t *testing.T) {
	now := time.Now()
	s := Store{Dir: t.TempDir()}
	dir := filepath.Join(s.Dir, "claims")
	w := filepath.Join(dir, fileKey("killed-1")+".written")
	os.MkdirAll(w, 0o700)
	mk := func(p string, age time.Duration) string {
		os.WriteFile(p, []byte("raw rows\n"), 0o600)
		at := now.Add(-age)
		os.Chtimes(p, at, at)
		return p
	}
	oldTop := mk(filepath.Join(dir, "."+fileKey("killed-1")+".pending.123456.tmp"), 11*time.Minute)
	oldSub := mk(filepath.Join(dir, "."+fileKey("killed-1")+".submitted.42.tmp"), 30*time.Hour)
	oldIn := mk(filepath.Join(w, ".0123abcd.987.tmp"), 11*time.Minute)
	freshTop := mk(filepath.Join(dir, "."+fileKey("live-1")+".pending.555.tmp"), time.Minute)
	freshIn := mk(filepath.Join(w, ".0123abcd.988.tmp"), time.Minute)
	// not a temp's name, however old: not the sweep's
	notTemp := mk(filepath.Join(dir, ".notes"), 30*time.Hour)
	noDot := mk(filepath.Join(dir, "k.pending.123.tmp"), 30*time.Hour)
	noTmp := mk(filepath.Join(dir, ".k.pending.123"), 30*time.Hour)
	sweepClaimsCalls(s, now, "bbbbbbbb-1111-2222-3333-444444444444")
	for _, p := range []string{oldTop, oldSub, oldIn} {
		if exists(p) {
			t.Errorf("a stale temp file is still there: %s", filepath.Base(p))
		}
	}
	for _, p := range []string{freshTop, notTemp, noDot, noTmp} {
		if !exists(p) {
			t.Errorf("removed, but it is not a stale temp: %s", filepath.Base(p))
		}
	}
	// the fifth check of #28, N6: `exists(w) && !exists(freshIn)` passed when the whole folder was gone
	if !exists(w) {
		t.Errorf("the .written folder of a session with no record, a fresh temp in it, was removed")
	}
	if !exists(freshIn) {
		t.Errorf("a fresh temp inside a .written folder was removed")
	}
}

// N5: what no test pinned (the fourth check's surviving mutants).
func TestClaimsCallsPinnedBehaviour(t *testing.T) {
	rows := `{"claim":"ran the tests"}`

	t.Run("the session's end drops its pending call and its claims Writes too", func(t *testing.T) { // r4_se_only_submitted
		s := Store{Dir: t.TempDir()}
		answer(t, s, "SessionStart", map[string]any{"source": "startup"})
		keepPending(s, sess, rows, "", "toolu_b")
		keepWritten(s, sess, "/w/onedroid-claims.jsonl", rows)
		answer(t, s, "SessionEnd", map[string]any{"reason": "prompt_input_exit"})
		for _, p := range []string{pendingPath(s, sess), writtenDir(s, sess)} {
			if exists(p) {
				t.Errorf("still there after the SessionEnd: %s", filepath.Base(p))
			}
		}
	})

	t.Run("the Stop takes the received rows once", func(t *testing.T) { // r4_ts_no_remove
		s := Store{Dir: t.TempDir()}
		keepPending(s, sess, rows, "", "toolu_b")
		if r := ReceiveSubmitted(s, sess, rows, "", time.Minute); !r.OK {
			t.Fatalf("setup: %+v", r)
		}
		if got, ok := takeSubmitted(s, sess); !ok || got != rows {
			t.Fatalf("takeSubmitted = %q, %t", got, ok)
		}
		if exists(submittedPath(s, sess)) {
			t.Errorf("the raw rows outlive the Stop that took them")
		}
		if _, ok := takeSubmitted(s, sess); ok {
			t.Errorf("the same rows were taken twice")
		}
	})

	t.Run("a kept call is received once", func(t *testing.T) { // r4_rs_keep_pending
		s := Store{Dir: t.TempDir()}
		keepPending(s, sess, rows, "", "toolu_b")
		if r := ReceiveSubmitted(s, sess, rows, "", time.Minute); !r.OK {
			t.Fatalf("setup: %+v", r)
		}
		if exists(pendingPath(s, sess)) {
			t.Errorf("the kept call is still there once received")
		}
		if r := ReceiveSubmitted(s, sess, rows, "", time.Minute); r.OK {
			t.Errorf("the same call was received twice")
		}
	})

	t.Run("with the session unknown, only a call kept in the window counts", func(t *testing.T) { // r4_fp_no_within
		s := Store{Dir: t.TempDir()}
		keepPending(s, sess, rows, "", "toolu_b")
		old := time.Now().Add(-5 * time.Minute)
		os.Chtimes(pendingPath(s, sess), old, old)
		if r := ReceiveSubmitted(s, "", rows, "", 2*time.Minute); r.OK || r.Why != TooOld {
			t.Errorf("a 5 min old call of an unknown session: %+v, want not received, %s", r, TooOld)
		}
	})

	t.Run("kept content over a block is read whole", func(t *testing.T) { // r4_rk_limit_1k
		s := Store{Dir: t.TempDir()}
		big := bytes.Repeat([]byte(`{"claim":"x"}`+"\n"), 20000) // about 280 KB
		keepWritten(s, sess, "/w/onedroid-claims.jsonl", string(big))
		if got, ok := written(s, sess, "/w/onedroid-claims.jsonl"); !ok || got != string(big) {
			t.Errorf("read back %d bytes of %d", len(got), len(big))
		}
	})

	t.Run("kept files are the owner's only (0600)", func(t *testing.T) { // r4_wk_perm644
		s := Store{Dir: t.TempDir()}
		keepPending(s, sess, rows, "", "toolu_b")
		keepWritten(s, sess, "/w/onedroid-claims.jsonl", rows)
		for _, p := range []string{pendingPath(s, sess), writtenPath(s, sess, "/w/onedroid-claims.jsonl")} {
			if fi, err := os.Lstat(p); err != nil || fi.Mode().Perm() != 0o600 {
				t.Errorf("%s: mode %v (%v), want 0600", filepath.Base(p), fi.Mode().Perm(), err)
			}
		}
	})
}
