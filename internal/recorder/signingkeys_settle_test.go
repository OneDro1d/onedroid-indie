// SPDX-License-Identifier: Apache-2.0

package recorder

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/OneDro1d/onedroid-indie/internal/passlist"
	"github.com/OneDro1d/onedroid-indie/record"
)

// settled checks a home after a hook settled a stopped change: the key is the one it should be, nothing is left of the
// change, all of each session verifies, and the key can be changed again.
func settled(t *testing.T, s Store, old string, finished bool, sessions ...string) {
	t.Helper()
	if now, _ := homeKey(t, s); (now != old) != finished {
		t.Errorf("the key changed: %t", now != old)
	}
	if s.keyChanging() {
		t.Error("the next key is still there")
	}
	whole := func(when string) {
		t.Helper()
		for _, id := range sessions {
			if v := sessionOK(t, s, id); !v.OK() || v.SignedRecord != v.RecordBytes {
				t.Errorf("%s, %s: %+v", id, when, v)
			}
		}
		if v, err := VerifyChanges(s); !errors.Is(err, os.ErrNotExist) && (err != nil || !v.OK()) { // a home without a log has none to check
			t.Errorf("the log of changes, %s: %+v, %v", when, v, err)
		}
		if _, problem, err := KeyChanges(s); problem != "" || err != nil {
			t.Errorf("the list, %s: %q, %v", when, problem, err)
		}
	}
	whole("after the change was settled")
	rotate(t, s)
	for _, id := range sessions {
		note(t, s, id, "after another change")
	}
	whole("after another change")
}

// What hooks record with the earlier key while a stopped change cannot be settled verifies when it is settled at last.
func TestWhatIsRecordedWhileAChangeOfTheKeyWaitsStillVerifies(t *testing.T) {
	was := settleWait
	settleWait = 50 * time.Millisecond
	defer func() { settleWait = was }()
	const other, deleted = "5a1e5a1e-0000-4000-8000-000000000077", "5a1e5a1e-0000-4000-8000-000000000078"
	for _, c := range []struct {
		name      string
		meanwhile func(t *testing.T, s Store)
		second    bool // the key had been changed before
		finished  bool
	}{
		{"nothing", func(*testing.T, Store) {}, false, true},
		{"nothing, a second change", func(*testing.T, Store) {}, true, true},
		{"more of a session", func(t *testing.T, s Store) { note(t, s, signSession, "meanwhile") }, false, false},
		{"more of a session, a second change", func(t *testing.T, s Store) { note(t, s, signSession, "meanwhile") }, true, false},
		{"a new session", func(t *testing.T, s Store) { note(t, s, other, "meanwhile") }, false, false},
		{"a session is deleted", func(t *testing.T, s Store) {
			files, _ := filepath.Glob(filepath.Join(s.sessions(), fileKey(deleted)+".*"))
			if len(files) < 2 {
				t.Fatalf("the session has %q", files)
			}
			for _, f := range files {
				if err := os.Remove(f); err != nil {
					t.Fatal(err)
				}
			}
		}, false, true},
		{"the log of changes", func(t *testing.T, s Store) {
			if err := LogChange(s, "", "a setting", false); err != nil {
				t.Fatal(err)
			}
		}, false, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			s := store(t)
			signedSession(t, s)
			if c.second {
				rotate(t, s)
				note(t, s, signSession, "the second key")
			}
			if err := LogChange(s, "", "a setting before", false); err != nil {
				t.Fatal(err)
			}
			note(t, s, deleted, "a session that may go")
			old := stoppedChange(t, s, true)
			list := filepath.Join(s.Dir, SigningKeysName)
			if err := os.Rename(list, list+".away"); err != nil {
				t.Fatal(err)
			}
			if err := os.Mkdir(list, 0o700); err != nil { // no file, so nobody can read it
				t.Fatal(err)
			}
			c.meanwhile(t, s)
			if now, _ := homeKey(t, s); now != old || !s.keyChanging() {
				t.Fatal("the change was settled without its list")
			}
			if err := os.Remove(list); err != nil {
				t.Fatal(err)
			}
			if err := os.Rename(list+".away", list); err != nil {
				t.Fatal(err)
			}
			note(t, s, signSession, "the hook that settles it")
			note(t, s, other, "and one more")
			settled(t, s, old, c.finished, signSession, other)
		})
	}
}

// The new key cannot take the earlier one's place for longer than a hook tries: the change is dropped, so that what is
// recorded from then on does not hang on when that ends.
func TestAChangeOfTheKeyThatNoHookCanEndIsDropped(t *testing.T) {
	defer func() { takeNext = passlist.TakeNext }()
	s := store(t)
	signedSession(t, s)
	old := stoppedChange(t, s, true)
	takeNext = func(string) error { return errors.New("the file is open") }
	note(t, s, signSession, "meanwhile")
	takeNext = passlist.TakeNext
	settled(t, s, old, false, signSession)
}

// A hook that is about to write its line when another one settles the change: the line is waited for, and it counts.
func TestAStoppedChangeOfTheKeyWaitsForAnAppend(t *testing.T) {
	for _, writes := range []bool{true, false} {
		t.Run(fmt.Sprintf("it writes %t", writes), func(t *testing.T) {
			s := store(t)
			signedSession(t, s)
			old := stoppedChange(t, s, true)
			_, priv := homeKey(t, s)
			l := filepath.Join(s.sessions(), fileKey(signSession)+".lock")
			if err := os.WriteFile(l, nil, 0o600); err != nil {
				t.Fatal(err)
			}
			done := make(chan struct{})
			go func() { s.settleKeyChange(); close(done) }()
			time.Sleep(200 * time.Millisecond)
			select {
			case <-done:
				t.Error("it did not wait")
			default:
			}
			if state := s.nextKey(); state != nextUnderWay {
				t.Errorf("another append would not wait meanwhile: %d", state)
			}
			if writes {
				signedBy(t, s, signSession, priv, "the line that was on its way")
			}
			if err := os.Remove(l); err != nil {
				t.Fatal(err)
			}
			<-done
			settled(t, s, old, !writes, signSession)
		})
	}
}

// An append that does not end holds up no hook for long: the change is dropped.
func TestAStoppedChangeOfTheKeyDoesNotWaitForEver(t *testing.T) {
	was := settleWait
	settleWait = 50 * time.Millisecond
	defer func() { settleWait = was }()
	s := store(t)
	signedSession(t, s)
	old := stoppedChange(t, s, true)
	l := filepath.Join(s.sessions(), "another.lock")
	if err := os.WriteFile(l, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	note(t, s, signSession, "meanwhile")
	if took := time.Since(start); took > 3*time.Second {
		t.Errorf("the append took %s", took)
	}
	if err := os.Remove(l); err != nil {
		t.Fatal(err)
	}
	settled(t, s, old, false, signSession)
}

// Two hooks do not settle at the same time: the second could take the next key of a change that began after the first.
func TestOneHookSettlesAStoppedChangeOfTheKey(t *testing.T) {
	was := settleWait
	settleWait = 50 * time.Millisecond
	defer func() { settleWait = was }()
	s := store(t)
	signedSession(t, s)
	old := stoppedChange(t, s, true)
	l := s.changesBase() + ".lock"
	if err := os.WriteFile(l, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	s.settleKeyChange()
	if now, _ := homeKey(t, s); now != old || s.nextKey() != nextStopped {
		t.Error("it was settled beside another hook")
	}
	if err := os.Remove(l); err != nil {
		t.Fatal(err)
	}
	s.settleKeyChange()
	if _, err := os.Lstat(l); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the lock stays: %v", err)
	}
	settled(t, s, old, true, signSession)
}

// Hooks of several sessions settle changes that are stopped again and again, while they record: each session verifies.
func TestHooksSettleStoppedChangesOfTheKeyWhileTheySign(t *testing.T) {
	was := settleWait
	settleWait = 5 * time.Millisecond
	var stop atomic.Bool
	takeNext = func(dir string) error {
		if stop.Swap(false) {
			return errors.New("stopped here")
		}
		return passlist.TakeNext(dir)
	}
	defer func() { takeNext, settleWait = passlist.TakeNext, was }()
	s := store(t)
	signedSession(t, s)
	const sessions, notes = 4, 40
	id := func(i int) string { return fmt.Sprintf("5a1e5a1e-0000-4000-8000-0000000002%02d", i) }
	var wg sync.WaitGroup
	errs := make(chan error, sessions*notes)
	for i := range sessions {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for n := range notes {
				e := record.Entry{Agent: Agent, SessionID: id(i), Kind: record.KindCollectionGap, TSAgent: time.Now().UTC(), Summary: fmt.Sprint("note ", n)}
				if err := s.Append(id(i), []record.Entry{e}, nil); err != nil {
					errs <- err
				}
			}
		}()
	}
	done := make(chan struct{})
	go func() { wg.Wait(); close(done) }()
	stopped := 0
	for over := false; !over; {
		select {
		case <-done:
			over = true
		default:
			stop.Store(true)
			_, err := RotateKey(s, time.Now())
			if err != nil && strings.Contains(err.Error(), "stopped here") {
				stopped++
				long := time.Now().Add(-time.Hour)
				os.Chtimes(filepath.Join(s.Dir, passlist.NextKeyFile), long, long)
			}
			stop.Store(false)
			time.Sleep(3 * time.Millisecond)
		}
	}
	close(errs)
	for err := range errs {
		t.Error(err)
	}
	if stopped < 2 {
		t.Fatalf("%d change(s) were stopped meanwhile: this shows nothing", stopped)
	}
	for i := range sessions {
		signed, unsigned, why := SplitEntries(s, id(i))
		if v := sessionOK(t, s, id(i)); !v.OK() || len(signed) != notes || len(unsigned) != 0 || why != "" {
			t.Errorf("session %d after %d stopped changes: %d signed, %d not, %q, %+v", i, stopped, len(signed), len(unsigned), why, v.Problems)
		}
	}
}
