// SPDX-License-Identifier: Apache-2.0

//go:build unix

package recorder

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

// The seventh check of #28, F1: the Stop (claimsAtStop, claims.go) took the received rows with takeSubmitted, which
// read claims/<k>.submitted with readKept(path) and removed it with os.Remove(path), by its path. With claims/ a link
// to an outside folder, the real Stop removed the outside file, empty folder or FIFO at that name; with claims/
// exchanged for such a link during the Stop, it removed the outside file. The tests named for it called
// forgetSubmitted, not the Stop, so they never ran the path that removes. These drive the real Stop hook (Hook, as
// the Claude Code hook command does), and the Stop now reads and removes the rows only through the store and claims/
// held open.
//
// F2: the mutant that opens claims/ in forgetIn with store.OpenRoot("claims") (no O_NONBLOCK, no look first) survived
// every suite, and with claims/ a FIFO it hung UserPromptSubmit, Stop and SessionEnd for 30 s. Every hook and
// function that opens claims/ now has a bound here.

const stopSays = "done" // a reply with no claims block: the Stop uses the received rows, when there are any

// startedStore is a store with a session started and a prompt in, as a turn's Stop finds it.
func startedStore(t *testing.T) Store {
	t.Helper()
	s := Store{Dir: t.TempDir()}
	answer(t, s, "SessionStart", map[string]any{"source": "startup"})
	answer(t, s, "UserPromptSubmit", map[string]any{"prompt": "do it"})
	return s
}

// stopSubmitted runs the real Stop (bounded: a FIFO in fifos is opened both ways if it blocks) and says whether that
// turn end's claims line says the rows came from a submit, by the Stop entry's summary and by the claims line.
func stopSubmitted(t *testing.T, s Store, fifos ...string) bool {
	t.Helper()
	noHang(t, "the Stop", func() { answer(t, s, "Stop", map[string]any{"last_assistant_message": stopSays}) }, fifos...)
	sum := lastStop(t, s).Summary
	byLine := false
	if ls, err := Claims(s, sess); err == nil && len(ls) > 0 {
		byLine = ls[len(ls)-1].Submitted
	}
	return byLine || strings.Contains(sum, "submitted (onedroid claims submit)")
}

// mksock makes a unix socket at p (bound at a short path first: a socket's path has a length limit, then renamed).
func mksock(t *testing.T, p string) {
	t.Helper()
	dir, err := os.MkdirTemp("", "sk")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(dir)
	tmp := filepath.Join(dir, "s")
	fd, err := syscall.Socket(syscall.AF_UNIX, syscall.SOCK_STREAM, 0)
	if err != nil {
		t.Skipf("socket: %v", err)
	}
	defer syscall.Close(fd)
	if err := syscall.Bind(fd, &syscall.SockaddrUnix{Name: tmp}); err != nil {
		t.Skipf("bind: %v", err)
	}
	if err := os.Rename(tmp, p); err != nil {
		t.Skipf("moving the socket into place: %v", err)
	}
}

// shape describes what is at p, so a test can tell the entry is unchanged: its type, and a file's content or a link's
// target.
func shape(p string) string {
	fi, err := os.Lstat(p)
	if err != nil {
		return "missing"
	}
	m := fi.Mode()
	switch {
	case m&os.ModeSymlink != 0:
		to, _ := os.Readlink(p)
		return "link to " + to
	case m.IsRegular():
		b, _ := os.ReadFile(p)
		return "file holding " + string(b)
	case m.IsDir():
		es, _ := os.ReadDir(p)
		return fmt.Sprintf("folder of %d", len(es))
	case m&os.ModeNamedPipe != 0:
		return "fifo"
	case m&os.ModeSocket != 0:
		return "socket"
	}
	return m.String()
}

const plantedRows = `{"id":"C-001","text":"planted outside the store","kind":"other","evidence":[{"file":"a.go","line":1}]}`

func TestRealStopNeverRemovesThroughAClaimsLink(t *testing.T) {
	k := fileKey(sess)
	kept := keptBytes(t, plantedRows) // as the command keeps received rows: a read through the link would take them
	for _, c := range []struct {
		name  string
		plant func(t *testing.T, p string)
	}{
		{"a regular file holding rows", func(t *testing.T, p string) {
			if err := os.WriteFile(p, kept, 0o600); err != nil {
				t.Fatal(err)
			}
		}},
		{"an empty folder", func(t *testing.T, p string) {
			if err := os.Mkdir(p, 0o700); err != nil {
				t.Fatal(err)
			}
		}},
		{"a FIFO", func(t *testing.T, p string) { mkfifo(t, p) }},
		{"a socket", func(t *testing.T, p string) { mksock(t, p) }},
		{"a link to a file beside it", func(t *testing.T, p string) {
			to := filepath.Join(filepath.Dir(p), "target.rows")
			if err := os.WriteFile(to, kept, 0o600); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(to, p); err != nil {
				t.Skipf("no symlinks here: %v", err)
			}
		}},
	} {
		t.Run("claims/ a link to an outside folder, its "+k+".submitted "+c.name, func(t *testing.T) {
			s := startedStore(t)
			outside := t.TempDir()
			p := filepath.Join(outside, k+".submitted")
			c.plant(t, p)
			before := map[string]string{}
			names, _ := os.ReadDir(outside)
			for _, e := range names {
				before[e.Name()] = shape(filepath.Join(outside, e.Name()))
			}
			if err := os.RemoveAll(filepath.Join(s.Dir, "claims")); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(outside, filepath.Join(s.Dir, "claims")); err != nil {
				t.Skipf("no symlinks here: %v", err)
			}

			start := time.Now()
			if stopSubmitted(t, s, p) {
				t.Errorf("the Stop took rows through the claims/ link")
			}
			if d := time.Since(start); d > 2*time.Second {
				t.Errorf("the Stop took %v", d)
			}
			for n, was := range before {
				if now := shape(filepath.Join(outside, n)); now != was {
					t.Errorf("the Stop changed the outside %s: was %s, now %s", n, was, now)
				}
			}
			if fi, err := os.Lstat(filepath.Join(s.Dir, "claims")); err != nil || fi.Mode()&os.ModeSymlink == 0 {
				t.Errorf("the claims/ link itself changed: %v", err)
			}
		})
	}

	t.Run("its .submitted a link to another file in claims/: those rows are not taken", func(t *testing.T) {
		s := startedStore(t)
		dir := filepath.Join(s.Dir, "claims")
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		other := filepath.Join(dir, "other.rows")
		if err := os.WriteFile(other, kept, 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink("other.rows", submittedPath(s, sess)); err != nil {
			t.Skipf("no symlinks here: %v", err)
		}
		if stopSubmitted(t, s) {
			t.Errorf("the Stop took the rows a link at the .submitted name points to")
		}
		if got := shape(other); got != "file holding "+string(kept) {
			t.Errorf("the file the link pointed to changed: %s", got)
		}
	})
}

// The normal case, through the real hooks: a received submit's rows are taken by the Stop once, and are gone after.
func TestRealStopTakesReceivedRowsOnce(t *testing.T) {
	s := startedStore(t)
	cmd := "onedroid claims submit <<'EOF'\n" + plantedRows + "\nEOF\n"
	answer(t, s, "PreToolUse", map[string]any{"tool_name": "Bash", "tool_use_id": "toolu_s", "tool_input": map[string]any{"command": cmd}})
	if r := ReceiveSubmitted(s, sess, plantedRows, "", time.Minute); !r.OK {
		t.Fatalf("setup: not received: %+v", r)
	}
	if !stopSubmitted(t, s) {
		t.Fatalf("the Stop did not take the received rows")
	}
	ls := claimsLines(t, s)
	if l := ls[len(ls)-1]; l.Block == nil || *l.Block != plantedRows || l.Rows != 1 {
		t.Errorf("the claims line does not hold the received rows: %+v", l)
	}
	if exists(submittedPath(s, sess)) {
		t.Errorf("the received rows outlive the Stop that took them")
	}
	if stopSubmitted(t, s) {
		t.Errorf("a second Stop took the same rows again")
	}
}

// F1 under a swap: claims/ is exchanged (renameat2 RENAME_EXCHANGE where the test can reach it) with a link to an
// outside folder holding <k>.submitted, again and again while the real Stop runs again and again. Before each Stop the
// real claims/ (held open, wherever the exchange moved it) gets the session's received rows back, so every Stop has
// rows to take inside, and an outside <k>.submitted that a Stop removed is counted and put back. None may be.
func TestRealStopUnderAClaimsExchange(t *testing.T) {
	const d = 2 * time.Second
	s := startedStore(t)
	inside := filepath.Join(s.Dir, "claims")
	if err := os.MkdirAll(inside, 0o700); err != nil {
		t.Fatal(err)
	}
	outside := t.TempDir()
	k := fileKey(sess)
	keptPlanted := keptBytes(t, plantedRows)
	keptInside := keptBytes(t, `{"id":"C-009","text":"inside","kind":"other","evidence":[{"file":"b.go","line":2}]}`)
	out := filepath.Join(outside, k+".submitted")
	if err := os.WriteFile(out, keptPlanted, 0o600); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(s.Dir, "claimslink")
	if err := os.Symlink(outside, link); err != nil {
		t.Fatal(err)
	}
	held, err := os.OpenRoot(inside)
	if err != nil {
		t.Fatal(err)
	}
	defer held.Close()
	taken, outRemoved := 0, 0
	again := func() {
		if _, err := held.Lstat(k + ".submitted"); err != nil {
			taken++
		}
		if f, err := held.Create(k + ".submitted"); err == nil {
			f.Write(keptInside)
			f.Close()
		}
		if !exists(out) {
			outRemoved++
			os.WriteFile(out, keptPlanted, 0o600)
		}
	}

	stop := exchanging(t, inside, link)
	done := make(chan int, 1)
	go func() {
		n := 0
		for end := time.Now().Add(d); time.Now().Before(end); n++ {
			again()
			answer(t, s, "Stop", map[string]any{"last_assistant_message": stopSays})
		}
		again()
		done <- n
	}()
	select {
	case n := <-done:
		x := stop()
		t.Logf("%d Stops, %d exchanges, the inside rows taken %d times, the outside %s removed %d times", n, x, taken, k+".submitted", outRemoved)
		if n == 0 || x == 0 || taken == 0 {
			t.Fatalf("%d Stops, %d exchanges, %d taken inside: the test proves nothing", n, x, taken)
		}
	case <-time.After(d + 10*time.Second):
		stop()
		t.Fatalf("a Stop blocked while claims/ was exchanged")
	}
	if outRemoved > 0 {
		t.Errorf("the Stop removed the outside %s through the exchanged claims/ %d times", k+".submitted", outRemoved)
	}
	if got := shape(out); got != "file holding "+string(keptPlanted) {
		t.Errorf("the outside %s changed: %s", k+".submitted", got)
	}
}

// F2: claims/ a FIFO. Each hook that opens claims/ (forgetIn: UserPromptSubmit, the Stop, SessionEnd; takeSubmitted:
// the Stop; the sweep: SessionStart), and each of those functions called alone, returns within noHang's 5 s and
// leaves the FIFO as it is. The head answers in tens of milliseconds; an opener that opens claims/ without looking
// first (store.OpenRoot("claims")) waits for a writer.
func TestClaimsFolderAFIFONeverHangsAHook(t *testing.T) {
	for _, c := range []struct {
		name string
		run  func(t *testing.T, s Store)
	}{
		{"UserPromptSubmit", func(t *testing.T, s Store) { answer(t, s, "UserPromptSubmit", map[string]any{"prompt": "again"}) }},
		{"Stop", func(t *testing.T, s Store) {
			answer(t, s, "Stop", map[string]any{"last_assistant_message": stopSays})
		}},
		{"SessionEnd", func(t *testing.T, s Store) { answer(t, s, "SessionEnd", map[string]any{"reason": "prompt_input_exit"}) }},
		{"SessionStart of another session", func(t *testing.T, s Store) {
			answer(t, s, "SessionStart", map[string]any{"source": "startup", "session_id": swapStarting})
		}},
		{"forgetSubmitted", func(t *testing.T, s Store) { forgetSubmitted(s, sess) }},
		{"forgetClaimsCalls", func(t *testing.T, s Store) { forgetClaimsCalls(s, sess) }},
		{"takeSubmitted", func(t *testing.T, s Store) {
			if _, ok := takeSubmitted(s, sess); ok {
				t.Errorf("takeSubmitted took rows from a FIFO claims/")
			}
		}},
		{"sweepClaimsCalls", func(t *testing.T, s Store) { sweepClaimsCalls(s, time.Now(), swapStarting) }},
	} {
		t.Run(c.name, func(t *testing.T) {
			s := startedStore(t)
			p := filepath.Join(s.Dir, "claims")
			if err := os.RemoveAll(p); err != nil {
				t.Fatal(err)
			}
			mkfifo(t, p)
			start := time.Now()
			noHang(t, c.name+" with claims/ a FIFO", func() { c.run(t, s) }, p)
			t.Logf("%s returned in %v", c.name, time.Since(start))
			if fi, err := os.Lstat(p); err != nil || fi.Mode()&os.ModeNamedPipe == 0 {
				t.Errorf("claims/ is no longer the FIFO: %v", err)
			}
		})
	}
}

// The Stop never opens a FIFO at its .submitted name: a writer waiting to open it is still waiting after the Stop
// (opening it for reading, even without waiting, would let that writer through). The FIFO is not rows the command
// wrote, so it is removed, unopened.
func TestRealStopNeverOpensASubmittedFIFO(t *testing.T) {
	s := startedStore(t)
	p := submittedPath(s, sess)
	mkfifo(t, p)
	keep := filepath.Join(t.TempDir(), "same.fifo")
	if err := os.Link(p, keep); err != nil { // a second name, to let the writer go once the Stop removed p
		t.Skipf("no hard link to a FIFO here: %v", err)
	}
	opened := make(chan struct{})
	go func() {
		if f, err := os.OpenFile(keep, os.O_WRONLY, 0); err == nil {
			f.Close()
		}
		close(opened)
	}()
	time.Sleep(200 * time.Millisecond) // the writer is waiting in its open
	if stopSubmitted(t, s, keep) {
		t.Errorf("the Stop took rows from a FIFO")
	}
	select {
	case <-opened:
		t.Errorf("the Stop opened the FIFO at %s", filepath.Base(p))
	case <-time.After(300 * time.Millisecond):
	}
	if f, err := os.OpenFile(keep, os.O_RDONLY|syscall.O_NONBLOCK, 0); err == nil {
		f.Close()
	}
	<-opened
	if exists(p) {
		t.Errorf("the FIFO at the .submitted name is still there after the Stop")
	}
}
