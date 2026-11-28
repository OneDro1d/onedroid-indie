// SPDX-License-Identifier: Apache-2.0

//go:build linux

package recorder

import (
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// The ninth check of #28, F1: ReceiveSubmitted's removal of the received call's <k>.pending through the held claims/
// (claimsubmit.go, removeFileIn(claims, name), new in 104c431) could be put back to a removal by path,
// os.Remove(filepath.Join(s.Dir, "claims", name)), with every suite passing. With that mutant, while claims/ was
// exchanged with a link to an outside folder holding a <k>.pending of its own, ReceiveSubmitted removed the OUTSIDE file
// (the check counted 138-233 removals in 3 s). The exchange cases of TestClaimsCallsUnderAClaimsExchange removed the
// inside <k>.pending before each call, so the command answered NotSeen and never reached the removal.
//
// The same audit, operation by operation: every read, write, create, remove and mkdir on a claims file that the claims
// calls do through the store and claims/ held open (31 of them) was put back, alone, to a path operation through
// s.Dir/claims, and the cli, recorder and demo/livecheck suites were run with it. Eight survived; each now has a test
// here that reaches that very call while claims/ (or the store) is exchanged with a link, and fails with it:
//
//   - ReceiveSubmitted's removal of <k>.pending (F1), and writeKeptIn's O_EXCL create of its temp:
//     TestReceiveSubmittedUnderAClaimsExchangeTouchesOnlyInside.
//   - findPending's listing (the session unknown): the same test, the outside folder holding only another session's call.
//   - dropPendingCall's read of the kept call: TestDropPendingCallUnderAClaimsExchangeReadsOnlyInside.
//   - keepWritten's write into <k>.written: TestKeepWrittenUnderAClaimsExchangeWritesOnlyInside.
//   - removeWrittenIn's removal of the .written name (forgetIn, the sweep): TestForgetUnderAClaimsExchangeRemovesNoOutsideWritten.
//   - newest's look at a leftover (the sweep): TestSweepUnderAClaimsExchangeWorksOnTheHeldFolder, which also checks the
//     sweep's listings and newest's open of a .written (already killed by the sweep tests).
//   - openClaims' Mkdir of a missing claims/: TestKeepPendingMakesClaimsInTheStoreItHolds.
//
// TestTakeSubmittedUnderAClaimsExchangeRemovesNoOutsideEntry pins one more, takeSubmitted's removal of what is not a
// regular file at <k>.submitted, which the planted-link Stop tests already kill; under an exchange it is pinned too.
//
// Each test counts, per call, what the call did inside (so it proves something) and what it read, removed or wrote
// outside, and puts the outside back. The table of every mutant and the test that kills it is in sf14-mutants.log.

// outsideFolder is a folder outside claims/ (outside the store, or another folder of it) with what a test set up in it:
// folders, files, and the files given an old time. look says whether an entry set up there was removed, or one was
// changed or added (written), since; either way it sets the folder up again.
type outsideFolder struct {
	dir    string
	dirs   []string
	files  map[string][]byte
	old    []string
	before map[string]string
}

func newOutside(t *testing.T, dir string, dirs []string, files map[string][]byte, old ...string) *outsideFolder {
	t.Helper()
	o := &outsideFolder{dir: dir, dirs: dirs, files: files, old: old}
	o.put(t)
	o.before = tree(dir)
	return o
}

func (o *outsideFolder) put(t *testing.T) {
	t.Helper()
	for _, d := range o.dirs {
		must(t, os.MkdirAll(filepath.Join(o.dir, d), 0o700))
	}
	for n, b := range o.files {
		must(t, os.WriteFile(filepath.Join(o.dir, n), b, 0o600))
	}
	then := time.Now().Add(-30 * time.Hour)
	for _, n := range o.old {
		must(t, os.Chtimes(filepath.Join(o.dir, n), then, then))
	}
}

func (o *outsideFolder) look(t *testing.T) (removed, written bool) {
	t.Helper()
	now := tree(o.dir)
	if maps.Equal(now, o.before) {
		return false, false
	}
	for n, was := range o.before {
		if is, ok := now[n]; !ok {
			removed = true
		} else if is != was {
			written = true
		}
	}
	for n := range now {
		if _, ok := o.before[n]; !ok {
			written = true
		}
	}
	es, _ := os.ReadDir(o.dir)
	for _, e := range es {
		os.RemoveAll(filepath.Join(o.dir, e.Name()))
	}
	o.put(t)
	return removed, written
}

// heldPath is a path to the folder r holds open that stays its path wherever the exchange moves the folder:
// /proc/self/fd/<n> of a handle of it. The tests make through it what an os.Root cannot (a link, a FIFO, an old time).
func heldPath(t *testing.T, r *os.Root) string {
	t.Helper()
	f, err := r.Open(".")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { f.Close() })
	p := fmt.Sprintf("/proc/self/fd/%d", f.Fd())
	if fi, err := os.Stat(p); err != nil || !fi.IsDir() {
		t.Skipf("no /proc/self/fd here: %v", err)
	}
	return p
}

// underExchange exchanges a and b (exchanging, claimswap_test.go) while step runs again and again for d, and returns
// how many steps and exchanges there were. A step still running 10 s after d fails the test (a call blocked).
func underExchange(t *testing.T, a, b string, d time.Duration, step func()) (n, x int) {
	t.Helper()
	stop := exchanging(t, a, b)
	done := make(chan int, 1)
	go func() {
		n := 0
		for end := time.Now().Add(d); time.Now().Before(end); n++ {
			step()
		}
		done <- n
	}()
	select {
	case n = <-done:
		x = stop()
	case <-time.After(d + 10*time.Second):
		stop()
		t.Fatalf("a call blocked while %s and %s were exchanged", filepath.Base(a), filepath.Base(b))
	}
	if n == 0 || x == 0 {
		t.Fatalf("%d calls and %d exchanges: the test proves nothing", n, x)
	}
	return n, x
}

// claimsExchange is a store with a real claims/, held open (held, and heldPath's hp), and next to it claimslink, a link
// to target: an outside folder (absolute), or a folder of the store (named relatively, as an agent would plant it).
type claimsExchange struct {
	s                     Store
	held                  *os.Root
	hp                    string
	inside, link, outside string
}

func newClaimsExchange(t *testing.T, inStore bool) claimsExchange {
	t.Helper()
	s := Store{Dir: t.TempDir()}
	inside := filepath.Join(s.Dir, "claims")
	must(t, os.MkdirAll(inside, 0o700))
	outside := t.TempDir()
	target := outside
	if inStore {
		outside, target = filepath.Join(s.Dir, "elsewhere"), "elsewhere"
		must(t, os.MkdirAll(outside, 0o700))
	}
	link := filepath.Join(s.Dir, "claimslink")
	if err := os.Symlink(target, link); err != nil {
		t.Skipf("no symlinks here: %v", err)
	}
	held, err := os.OpenRoot(inside)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { held.Close() })
	return claimsExchange{s: s, held: held, hp: heldPath(t, held), inside: inside, link: link, outside: outside}
}

// heldRead returns what the entry name of r holds, when it is a regular file there.
func heldRead(r *os.Root, name string) ([]byte, bool) {
	fi, err := r.Lstat(name)
	if err != nil || !fi.Mode().IsRegular() {
		return nil, false
	}
	f, err := r.Open(name)
	if err != nil {
		return nil, false
	}
	defer f.Close()
	b, err := io.ReadAll(f)
	return b, err == nil
}

func heldHas(r *os.Root, name string) bool { _, err := r.Lstat(name); return err == nil }

// keptThrough keeps a submit call of sess as its PreToolUse does (keepPending), again until the real claims/ holds it:
// keepPending keeps nothing while it finds claims/ to be the link. false: it never got in.
func keptThrough(s Store, held *os.Root, rows, toolUseID string) bool {
	for i := 0; i < 1000; i++ {
		keepPending(s, sess, rows, "", toolUseID)
		if b, ok := heldRead(held, fileKey(sess)+".pending"); ok && strings.Contains(string(b), `"`+toolUseID+`"`) {
			return true
		}
	}
	return false
}

// TestReceiveSubmittedUnderAClaimsExchangeTouchesOnlyInside (F1): before each call, a submit call is kept in the real
// claims/ through keepPending, as a real PreToolUse keeps it, so ReceiveSubmitted finds a matching call and goes on to
// write <k>.submitted and remove <k>.pending, while claims/ is exchanged with a link to a folder that holds a precious
// <k>.pending of its own (another session's call when the session is unknown). For about 3 s: nothing outside is ever
// removed or written (no <k>.submitted, no temp, the precious call unchanged), every received call is gone from the
// real claims/ and its rows are there, a call kept inside is never missed (NotSeen), and the write of the received rows
// never fails once claims/ is held: NotSaved comes only from an open of claims/ that os.Root refused mid-exchange, never
// from a rename in the held folder (*os.LinkError). The link goes to a folder outside the store, or to one of it.
func TestReceiveSubmittedUnderAClaimsExchangeTouchesOnlyInside(t *testing.T) {
	if !canExchange(t) {
		t.Skip("no one-step exchange here: claims/ would be missing for a moment, and keepPending makes it")
	}
	const d = 3 * time.Second
	k := fileKey(sess)
	precious := pendingJSON(t, plantedRows, "", "toolu_o")
	for _, c := range []struct {
		name    string
		session string // the calling session: "" is unknown, and every kept call is looked at
		inStore bool
		outside string // the precious call's name outside
	}{
		{"a link to a folder outside the store holding <k>.pending, the session known", sess, false, k + ".pending"},
		{"a link to a folder outside the store holding <k>.pending, the session unknown", "", false, k + ".pending"},
		{"a link to a folder outside the store holding another session's call, the session unknown", "", false, "00.pending"},
		{"a link to a folder of the store holding <k>.pending, the session known", sess, true, k + ".pending"},
	} {
		t.Run(c.name, func(t *testing.T) {
			e := newClaimsExchange(t, c.inStore)
			out := newOutside(t, e.outside, nil, map[string][]byte{c.outside: precious})
			var notKept, received, stillKept, noRows, missed, notSaved, writeFailed, outRemoved, outWritten int
			var lastMissed, lastWrite string
			n, x := underExchange(t, e.inside, e.link, d, func() {
				defer func() {
					e.held.Remove(k + ".submitted")
					e.held.Remove(k + ".pending")
					if r, w := out.look(t); r || w {
						if r {
							outRemoved++
						}
						if w {
							outWritten++
						}
					}
				}()
				if !keptThrough(e.s, e.held, insideRows, "toolu_b") {
					notKept++
					return
				}
				r := ReceiveSubmitted(e.s, c.session, insideRows, "", time.Minute)
				switch {
				case r.OK:
					received++
					if heldHas(e.held, k+".pending") {
						stillKept++
					}
					if b, ok := heldRead(e.held, k+".submitted"); !ok {
						noRows++
					} else if rows, ok := receivedRowsIn(b); !ok || rows != insideRows {
						noRows++
					}
				case r.Why == NotFolder:
				case r.Why == NotSaved:
					// claims/ could not be opened (os.Root refuses the link it met mid-exchange), or the write
					// of the received rows failed: a rename (*os.LinkError) in the held claims/ cannot fail
					var le *os.LinkError
					if errors.As(r.Err, &le) {
						writeFailed++
						lastWrite = fmt.Sprint(r.Err)
					} else {
						notSaved++
					}
				default:
					missed++
					lastMissed = r.Why
				}
			})
			t.Logf("%d calls, %d exchanges: %d received, %d NotSaved (claims/ not opened), %d writes failed, %d missed, %d not kept first; outside: %d removals, %d writes",
				n, x, received, notSaved, writeFailed, missed, notKept, outRemoved, outWritten)
			if received == 0 {
				t.Fatalf("no call was received: the test never reached the removal")
			}
			if outRemoved > 0 {
				t.Errorf("ReceiveSubmitted removed the outside %s through the exchanged claims/ in %d calls", c.outside, outRemoved)
			}
			if outWritten > 0 {
				t.Errorf("ReceiveSubmitted wrote in the outside folder through the exchanged claims/ in %d calls", outWritten)
			}
			if stillKept > 0 {
				t.Errorf("%d calls answered received and left the call kept in the real claims/", stillKept)
			}
			if noRows > 0 {
				t.Errorf("%d calls answered received with no received rows in the real claims/", noRows)
			}
			if missed > 0 {
				t.Errorf("%d calls missed the call kept in the real claims/ (last: %s)", missed, lastMissed)
			}
			if writeFailed > 0 {
				t.Errorf("%d calls failed to write the received rows in the held claims/ (last: %s)", writeFailed, lastWrite)
			}
		})
	}
}

// TestDropPendingCallUnderAClaimsExchangeReadsOnlyInside: the real claims/ keeps the submit call toolu_b; the outside
// folder holds a <k>.pending of the call toolu_x. A failed or refused toolu_x (dropPendingCall) must never drop the
// kept toolu_b: it reads the call kept in the real claims/, never the outside one. A failed toolu_b drops its own. The
// outside call stays as it was.
func TestDropPendingCallUnderAClaimsExchangeReadsOnlyInside(t *testing.T) {
	if !canExchange(t) {
		t.Skip("no one-step exchange here: claims/ would be missing for a moment, and keepPending makes it")
	}
	const d = 2 * time.Second
	k := fileKey(sess)
	e := newClaimsExchange(t, false)
	out := newOutside(t, e.outside, nil, map[string][]byte{k + ".pending": pendingJSON(t, plantedRows, "", "toolu_x")})
	var wrong, dropped, outChanged int
	n, x := underExchange(t, e.inside, e.link, d, func() {
		defer func() {
			if r, w := out.look(t); r || w {
				outChanged++
			}
		}()
		if !keptThrough(e.s, e.held, insideRows, "toolu_b") {
			return
		}
		dropPendingCall(e.s, sess, "toolu_x")
		if !heldHas(e.held, k+".pending") {
			wrong++
			if !keptThrough(e.s, e.held, insideRows, "toolu_b") {
				return
			}
		}
		dropPendingCall(e.s, sess, "toolu_b")
		if !heldHas(e.held, k+".pending") {
			dropped++
		}
	})
	t.Logf("%d rounds, %d exchanges: toolu_b dropped by its own failure %d times, by toolu_x's %d times; the outside changed %d times",
		n, x, dropped, wrong, outChanged)
	if dropped == 0 {
		t.Fatalf("no call dropped its own kept call: the test proves nothing")
	}
	if wrong > 0 {
		t.Errorf("a failed toolu_x dropped the kept toolu_b %d times: dropPendingCall read the outside call", wrong)
	}
	if outChanged > 0 {
		t.Errorf("dropPendingCall changed the outside folder %d times", outChanged)
	}
}

// TestTakeSubmittedUnderAClaimsExchangeRemovesNoOutsideEntry: <k>.submitted in the real claims/ is not rows the
// command wrote (a link), so the Stop removes it, unopened; the outside folder holds a precious <k>.submitted, rows in
// the kept form. takeSubmitted takes nothing, removes the inside link, and never removes or reads the outside file.
func TestTakeSubmittedUnderAClaimsExchangeRemovesNoOutsideEntry(t *testing.T) {
	const d = 2 * time.Second
	k := fileKey(sess)
	e := newClaimsExchange(t, false)
	out := newOutside(t, e.outside, nil, map[string][]byte{k + ".submitted": keptBytes(t, plantedRows)})
	var took, removedInside, outRemoved, outWritten int
	n, x := underExchange(t, e.inside, e.link, d, func() {
		p := filepath.Join(e.hp, k+".submitted")
		os.Remove(p)
		if err := os.Symlink("nowhere", p); err != nil {
			t.Errorf("planting the inside link: %v", err)
			return
		}
		if rows, ok := takeSubmitted(e.s, sess); ok {
			took++
			if took <= 3 {
				t.Errorf("takeSubmitted took %q", rows)
			}
		}
		if !heldHas(e.held, k+".submitted") {
			removedInside++
		}
		if r, w := out.look(t); r || w {
			if r {
				outRemoved++
			}
			if w {
				outWritten++
			}
		}
	})
	t.Logf("%d calls, %d exchanges: the inside link removed %d times, rows taken %d times; outside: %d removals, %d writes",
		n, x, removedInside, took, outRemoved, outWritten)
	if removedInside == 0 {
		t.Fatalf("takeSubmitted never removed the inside link: the test proves nothing")
	}
	if outRemoved+outWritten > 0 {
		t.Errorf("takeSubmitted removed or changed the outside %s through the exchanged claims/ (%d, %d times)", k+".submitted", outRemoved, outWritten)
	}
}

// TestKeepWrittenUnderAClaimsExchangeWritesOnlyInside: the outside folder holds a <k>.written of its own, with a
// precious content at the very name a claims Write's content gets and another entry. keepWritten keeps the Write in
// the real claims/<k>.written and never writes in the outside one.
func TestKeepWrittenUnderAClaimsExchangeWritesOnlyInside(t *testing.T) {
	if !canExchange(t) {
		t.Skip("no one-step exchange here: claims/ would be missing for a moment, and keepWritten makes it")
	}
	const d = 2 * time.Second
	const f = "/w/onedroid-claims.jsonl"
	k := fileKey(sess)
	w := filepath.Join(k+".written", writtenName(f))
	e := newClaimsExchange(t, false)
	out := newOutside(t, e.outside, []string{k + ".written"}, map[string][]byte{
		w: []byte(plantedRows), filepath.Join(k+".written", storeName(7)): []byte("precious\n")})
	var kept, outChanged int
	n, x := underExchange(t, e.inside, e.link, d, func() {
		e.held.Remove(w)
		keepWritten(e.s, sess, f, insideRows)
		if b, ok := heldRead(e.held, w); ok && string(b) == insideRows {
			kept++
		}
		if r, wr := out.look(t); r || wr {
			outChanged++
		}
	})
	t.Logf("%d calls, %d exchanges: kept inside %d times, the outside changed %d times", n, x, kept, outChanged)
	if kept == 0 {
		t.Fatalf("keepWritten never kept the content inside: the test proves nothing")
	}
	if outChanged > 0 {
		t.Errorf("keepWritten wrote in the outside %s through the exchanged claims/ %d times", k+".written", outChanged)
	}
}

// TestForgetUnderAClaimsExchangeRemovesNoOutsideWritten: the turn's end drops the session's .written folder (forgetIn:
// its store entries, then the folder) in the real claims/; the outside folder holds, at the <k>.written name, a
// precious file, or an empty folder. Neither is ever removed.
func TestForgetUnderAClaimsExchangeRemovesNoOutsideWritten(t *testing.T) {
	const d = 2 * time.Second
	k := fileKey(sess)
	for _, c := range []struct {
		name  string
		dirs  []string
		files map[string][]byte
	}{
		{"a file", nil, map[string][]byte{k + ".written": []byte("precious\n")}},
		{"an empty folder", []string{k + ".written"}, nil},
	} {
		t.Run("the outside <k>.written is "+c.name, func(t *testing.T) {
			e := newClaimsExchange(t, false)
			out := newOutside(t, e.outside, c.dirs, c.files)
			var forgot, outChanged int
			n, x := underExchange(t, e.inside, e.link, d, func() {
				if !heldHas(e.held, k+".written") {
					e.held.Mkdir(k+".written", 0o700)
				}
				if fh, err := e.held.Create(filepath.Join(k+".written", storeName(1))); err == nil {
					fh.Close()
				}
				forgetClaimsCalls(e.s, sess)
				if !heldHas(e.held, k+".written") {
					forgot++
				}
				if r, w := out.look(t); r || w {
					outChanged++
				}
			})
			t.Logf("%d calls, %d exchanges: the real %s removed %d times, the outside changed %d times", n, x, k+".written", forgot, outChanged)
			if forgot == 0 {
				t.Fatalf("the real %s was never removed: the test proves nothing", k+".written")
			}
			if outChanged > 0 {
				t.Errorf("forgetClaimsCalls removed or changed the outside %s through the exchanged claims/ %d times", k+".written", outChanged)
			}
		})
	}
}

// TestSweepUnderAClaimsExchangeWorksOnTheHeldFolder: the SessionStart sweep, while claims/ is exchanged with a link to
// an outside folder, decides and removes from what the real claims/ holds, never from what the outside one does.
// Before each sweep the real claims/ gets back: zz.pending (zz's record is 30 h old: it goes in every sweep that opens
// claims/, so its going says the sweep worked on the real claims/), an old temp, an old temp in the live session q's
// q.written, nr.pending (no record, fresh: kept), and ow.written (no record, the folder and its entry 30 h old: it
// goes). The outside folder holds a precious zz.pending, an OLD nr.pending, and an ow.written with a FRESH entry.
// In every sweep that removed zz.pending: the temps are gone, ow.written is gone, and nr.pending is still there; in
// none is anything outside changed.
func TestSweepUnderAClaimsExchangeWorksOnTheHeldFolder(t *testing.T) {
	const d = 3 * time.Second
	e := newClaimsExchange(t, false)
	must(t, os.MkdirAll(e.s.sessions(), 0o700))
	rec := filepath.Join(e.s.sessions(), "zz.jsonl")
	must(t, os.WriteFile(rec, []byte("{}\n"), 0o600))
	then := time.Now().Add(-30 * time.Hour)
	must(t, os.Chtimes(rec, then, then))
	liveRecord(t, e.s, "q")
	out := newOutside(t, e.outside, []string{"ow.written"}, map[string][]byte{
		"zz.pending": []byte("precious\n"), "nr.pending": []byte("precious\n"),
		filepath.Join("ow.written", storeName(1)): []byte("precious\n")}, "nr.pending")
	put := func(name string, old bool) {
		p := filepath.Join(e.hp, name)
		if !exists(p) {
			os.WriteFile(p, []byte("x\n"), 0o600)
		}
		if old {
			os.Chtimes(p, then, then)
		}
	}
	var swept, tempKept, qTempKept, owKept, nrGone, outChanged int
	n, x := underExchange(t, e.inside, e.link, d, func() {
		put("zz.pending", false)
		put(".v.1.tmp", true)
		os.Mkdir(filepath.Join(e.hp, "q.written"), 0o700)
		put(filepath.Join("q.written", ".v.1.tmp"), true)
		put("nr.pending", false)
		os.Mkdir(filepath.Join(e.hp, "ow.written"), 0o700)
		put(filepath.Join("ow.written", storeName(1)), true)
		os.Chtimes(filepath.Join(e.hp, "ow.written"), then, then)

		sweepClaimsCalls(e.s, time.Now(), swapStarting)

		if !heldHas(e.held, "nr.pending") {
			nrGone++
		}
		if !heldHas(e.held, "zz.pending") {
			swept++
			if heldHas(e.held, ".v.1.tmp") {
				tempKept++
			}
			if heldHas(e.held, filepath.Join("q.written", ".v.1.tmp")) {
				qTempKept++
			}
			if heldHas(e.held, "ow.written") {
				owKept++
			}
		}
		if r, w := out.look(t); r || w {
			outChanged++
		}
	})
	t.Logf("%d sweeps, %d exchanges, %d worked on the real claims/: old temp kept %d, q.written's old temp kept %d, stale ow.written kept %d, fresh nr.pending removed %d; the outside changed %d times",
		n, x, swept, tempKept, qTempKept, owKept, nrGone, outChanged)
	if swept == 0 {
		t.Fatalf("no sweep removed the real zz.pending: the test proves nothing")
	}
	if tempKept > 0 {
		t.Errorf("%d sweeps kept the real claims/' old temp: they listed claims/ through the link", tempKept)
	}
	if qTempKept > 0 {
		t.Errorf("%d sweeps kept the old temp in the real q.written: they listed the .written folders through the link", qTempKept)
	}
	if owKept > 0 {
		t.Errorf("%d sweeps kept the stale ow.written: they took a time from the outside one", owKept)
	}
	if nrGone > 0 {
		t.Errorf("%d sweeps removed the fresh nr.pending: they took its time from the outside one", nrGone)
	}
	if outChanged > 0 {
		t.Errorf("the sweep changed the outside folder %d times", outChanged)
	}
}

// TestKeepPendingMakesClaimsInTheStoreItHolds: openClaims makes a missing claims/ with Mkdir in the store it holds
// open, never by its path. The store folder (followed by design: it may be a link) is exchanged with a link to another
// folder, again and again, while keepPending runs with claims/ missing in both. keepPending makes claims/ in the folder
// it then keeps the call in: a claims/ is never left, empty, in the other one.
func TestKeepPendingMakesClaimsInTheStoreItHolds(t *testing.T) {
	if !canExchange(t) {
		t.Skip("no one-step exchange here: the store would be missing for a moment")
	}
	const d = 2 * time.Second
	k := fileKey(sess)
	base := t.TempDir()
	s := Store{Dir: filepath.Join(base, "store")}
	other := filepath.Join(base, "other")
	must(t, os.MkdirAll(s.Dir, 0o700))
	must(t, os.MkdirAll(other, 0o700))
	link := filepath.Join(base, "storelink")
	if err := os.Symlink(other, link); err != nil {
		t.Skipf("no symlinks here: %v", err)
	}
	held, err := os.OpenRoot(s.Dir)
	if err != nil {
		t.Fatal(err)
	}
	defer held.Close()
	heldStore := heldPath(t, held)
	var kept, empty int
	n, x := underExchange(t, s.Dir, link, d, func() {
		for _, dir := range []string{heldStore, other} {
			os.RemoveAll(filepath.Join(dir, "claims"))
		}
		keepPending(s, sess, insideRows, "", "toolu_b")
		for _, dir := range []string{heldStore, other} {
			if exists(filepath.Join(dir, "claims", k+".pending")) {
				kept++
			} else if exists(filepath.Join(dir, "claims")) {
				empty++
			}
		}
	})
	t.Logf("%d calls, %d exchanges: the call kept %d times, a claims/ left empty %d times", n, x, kept, empty)
	if kept == 0 {
		t.Fatalf("keepPending never kept the call: the test proves nothing")
	}
	if empty > 0 {
		t.Errorf("keepPending made a claims/ it did not keep the call in %d times: it made claims/ by its path", empty)
	}
}
