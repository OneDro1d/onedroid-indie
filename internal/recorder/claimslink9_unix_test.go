// SPDX-License-Identifier: Apache-2.0

//go:build unix

package recorder

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"
)

// The eighth check of #28, F1: round 8 made the Stop's read of <k>.submitted refuse a claims/ that is a link
// (takeSubmitted), while every other reader and writer of the claims calls' files still went through claims/ by its
// path: keepPending (MkdirAll of claims/, writeKept), dropPendingCall (readKept, os.Remove), ReceiveSubmitted and
// findPending (Glob, readKept, writeKept of .submitted, os.Remove of .pending), keepWritten and written. With claims/ a
// link, to a folder outside the store or to one inside it, `onedroid claims submit` said "received" and removed the
// claims file, the Stop recorded nothing submitted, and the link's target kept the rows for good. Every reader and
// writer now goes through the store and claims/ held open, and a claims/ that is not a real folder of the store is
// never followed: nothing is written, read or removed through it, and the submit is NOT received (NotFolder), which is
// what the Stop then records.
//
// F2 and F3 of the same check: two mutants of takeSubmitted survived every suite, the FIFO guard of readKeptIn dropped
// (O_RDONLY without O_NONBLOCK) and the read put back by path. TestTakeSubmittedNeverBlocksOnAFIFOSwappedIn and the
// takeSubmitted case of TestClaimsCallsUnderAClaimsExchange kill them.

const notFolder = "not-folder" // Receipt.Why when claims/ is not a real folder of the store

const insideRows = `{"id":"C-009","text":"inside","kind":"other","evidence":[{"file":"b.go","line":2}]}`

// tree describes everything under dir: each entry's path relative to dir, and its shape.
func tree(dir string) map[string]string {
	out := map[string]string{}
	filepath.Walk(dir, func(p string, _ os.FileInfo, err error) error {
		if err == nil && p != dir {
			r, _ := filepath.Rel(dir, p)
			out[r] = shape(p)
		}
		return nil
	})
	return out
}

// sameTree fails when what is under dir is not what before describes.
func sameTree(t *testing.T, dir string, before map[string]string) {
	t.Helper()
	now := tree(dir)
	var names []string
	for n := range before {
		names = append(names, n)
	}
	for n := range now {
		if _, ok := before[n]; !ok {
			names = append(names, n)
		}
	}
	sort.Strings(names)
	for _, n := range names {
		was, ok := before[n]
		if !ok {
			was = "missing"
		}
		is, ok := now[n]
		if !ok {
			is = "missing"
		}
		if was != is {
			t.Errorf("the link's target changed at %s: was %s, now %s", n, was, is)
		}
	}
}

// pendingJSON is a kept submit call as keepPending writes it.
func pendingJSON(t *testing.T, rows, path, toolUseID string) []byte {
	t.Helper()
	b, err := json.Marshal(pendingSubmit{Rows: rows, Path: path, ToolUseID: toolUseID})
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// TestClaimsWritersNeverGoThroughAClaimsLink: claims/ is a link (to a folder outside the store, or to one inside
// it), a FIFO or a file. Every writer and reader of the claims calls' files, called alone and through the hook that
// runs it, returns at once and writes, reads and removes nothing through it; the target holds what an earlier writer
// may have left there (a matching pending call, another key's, a claims Write's content), and none of it is read,
// changed or removed. The submit is NOT received, and says why (not-folder).
func TestClaimsWritersNeverGoThroughAClaimsLink(t *testing.T) {
	k := fileKey(sess)
	const f, cwd = "/w/onedroid-claims.jsonl", "/w"
	for _, where := range []string{"a link to a folder outside the store", "a link to a folder inside the store", "a FIFO", "a file"} {
		for _, c := range []struct {
			name string
			run  func(t *testing.T, s Store)
		}{
			{"keepPending", func(t *testing.T, s Store) { keepPending(s, sess, plantedRows, "", "toolu_n") }},
			{"a submit's PreToolUse (heredoc)", func(t *testing.T, s Store) {
				answer(t, s, "PreToolUse", map[string]any{"tool_name": "Bash", "tool_use_id": "toolu_n",
					"tool_input": map[string]any{"command": "onedroid claims submit <<'EOF'\n" + insideRows + "\nEOF\n"}})
			}},
			{"a submit's PreToolUse (file)", func(t *testing.T, s Store) {
				answer(t, s, "PreToolUse", map[string]any{"tool_name": "Bash", "tool_use_id": "toolu_n", "cwd": cwd,
					"tool_input": map[string]any{"command": "onedroid claims submit " + f}})
			}},
			{"keepWritten", func(t *testing.T, s Store) { keepWritten(s, sess, "/w/x/onedroid-claims.jsonl", insideRows) }},
			{"a claims Write's PostToolUse", func(t *testing.T, s Store) {
				answer(t, s, "PostToolUse", map[string]any{"tool_name": "Write", "tool_use_id": "toolu_w", "cwd": cwd,
					"tool_input":    map[string]any{"file_path": f, "content": insideRows + "\n"},
					"tool_response": map[string]any{"type": "create", "filePath": f}})
			}},
			{"written", func(t *testing.T, s Store) {
				if got, ok := written(s, sess, f); ok {
					t.Errorf("written read a claims Write's content through claims/: %q", got)
				}
			}},
			{"dropPendingCall", func(t *testing.T, s Store) { dropPendingCall(s, sess, "toolu_b") }},
			{"a failed submit's PostToolUseFailure", func(t *testing.T, s Store) {
				answer(t, s, "PostToolUseFailure", map[string]any{"tool_name": "Bash", "tool_use_id": "toolu_b",
					"tool_input": map[string]any{"command": "onedroid claims submit <<'EOF'\n" + plantedRows + "\nEOF\n"}, "error": "Exit code 1"})
			}},
			{"a refused submit's PermissionDenied", func(t *testing.T, s Store) {
				answer(t, s, "PermissionDenied", map[string]any{"tool_name": "Bash", "tool_use_id": "toolu_b", "reason": "denied"})
			}},
			{"ReceiveSubmitted (heredoc)", func(t *testing.T, s Store) {
				if r := ReceiveSubmitted(s, sess, plantedRows, "", time.Minute); r.OK || r.Why != notFolder {
					t.Errorf("ReceiveSubmitted = %+v, want NOT received, why %s", r, notFolder)
				}
			}},
			{"ReceiveSubmitted (file)", func(t *testing.T, s Store) {
				if r := ReceiveSubmitted(s, sess, plantedRows, f, time.Minute); r.OK || r.Why != notFolder {
					t.Errorf("ReceiveSubmitted = %+v, want NOT received, why %s", r, notFolder)
				}
			}},
			{"ReceiveSubmitted, the session unknown", func(t *testing.T, s Store) {
				if r := ReceiveSubmitted(s, "", plantedRows, "", time.Minute); r.OK || r.Why != notFolder {
					t.Errorf("ReceiveSubmitted = %+v, want NOT received, why %s", r, notFolder)
				}
			}},
			{"SubmittedKept", func(t *testing.T, s Store) {
				if SubmittedKept(s, sess, plantedRows, time.Minute) {
					t.Errorf("SubmittedKept read a pending call through claims/")
				}
			}},
		} {
			t.Run("claims/ "+where+": "+c.name, func(t *testing.T) {
				s := startedStore(t)
				p := filepath.Join(s.Dir, "claims")
				if err := os.RemoveAll(p); err != nil {
					t.Fatal(err)
				}
				target := ""
				switch where {
				case "a FIFO":
					mkfifo(t, p)
				case "a file":
					if err := os.WriteFile(p, []byte(plantedRows), 0o600); err != nil {
						t.Fatal(err)
					}
				default:
					target = t.TempDir()
					if strings.Contains(where, "inside") {
						target = filepath.Join(s.Dir, "elsewhere")
					}
					// what an earlier writer may have left there: this session's pending call (heredoc), another key's,
					// and a claims Write's content
					must(t, os.MkdirAll(filepath.Join(target, k+".written"), 0o700))
					must(t, os.WriteFile(filepath.Join(target, k+".pending"), pendingJSON(t, plantedRows, "", "toolu_b"), 0o600))
					must(t, os.WriteFile(filepath.Join(target, "00.pending"), pendingJSON(t, plantedRows, "", "toolu_c"), 0o600))
					must(t, os.WriteFile(filepath.Join(target, k+".written", filepath.Base(writtenPath(s, sess, f))), []byte(plantedRows+"\n"), 0o600))
					if err := os.Symlink(target, p); err != nil {
						t.Skipf("no symlinks here: %v", err)
					}
				}
				before := tree(target)
				was := shape(p)
				noHang(t, c.name, func() { c.run(t, s) }, p)
				if target != "" {
					sameTree(t, target, before)
				}
				if now := shape(p); now != was {
					t.Errorf("claims/ itself changed: was %s, now %s", was, now)
				}
			})
		}
	}
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

// The control: with claims/ a real folder (or none yet), each writer works, and the Stop takes the received rows once.
func TestClaimsWritersWorkInARealClaimsFolder(t *testing.T) {
	const f = "/w/onedroid-claims.jsonl"
	s := startedStore(t)
	must(t, os.RemoveAll(filepath.Join(s.Dir, "claims")))
	keepWritten(s, sess, f, insideRows+"\n")
	if got, ok := written(s, sess, f); !ok || got != insideRows+"\n" {
		t.Fatalf("written = %q, %t", got, ok)
	}
	keepPending(s, sess, plantedRows, "", "toolu_b")
	dropPendingCall(s, sess, "toolu_other")
	if !SubmittedKept(s, sess, plantedRows, time.Minute) {
		t.Fatalf("the kept call is gone after another call's drop")
	}
	dropPendingCall(s, sess, "toolu_b")
	if exists(pendingPath(s, sess)) {
		t.Fatalf("dropPendingCall left the call it drops")
	}
	keepPending(s, sess, plantedRows, "", "toolu_b")
	if r := ReceiveSubmitted(s, "", plantedRows, "", time.Minute); !r.OK {
		t.Fatalf("not received in a real claims folder: %+v", r)
	}
	if exists(pendingPath(s, sess)) {
		t.Errorf("the received call is still pending")
	}
	if !stopSubmitted(t, s) {
		t.Fatalf("the Stop did not take the received rows")
	}
	if stopSubmitted(t, s) {
		t.Errorf("a second Stop took the same rows again")
	}
	n := 0
	for _, l := range claimsLines(t, s) {
		if l.Submitted {
			n++
		}
	}
	if n != 1 {
		t.Errorf("%d claims lines say submitted, want exactly 1", n)
	}
}

// canExchange says whether this system exchanges two names in one step (renameat2). Without it the exchange goes
// through a third name, claims/ is missing for a moment, and a writer that makes claims/ when it is missing would make
// a new one in the middle of the exchange.
func canExchange(t *testing.T) bool {
	d := t.TempDir()
	a, b := filepath.Join(d, "a"), filepath.Join(d, "b")
	must(t, os.WriteFile(a, nil, 0o600))
	must(t, os.WriteFile(b, nil, 0o600))
	ok, atomic := exchangeOnce(a, b)
	return ok && atomic
}

// TestClaimsCallsUnderAClaimsExchange: claims/ is exchanged with a link to an outside folder again and again while one
// reader or writer of the claims calls runs again and again. Before each call the real claims/ (held open, wherever
// the exchange has moved it) gets what the call works on; after each, the outside folder is looked at and put back.
// A reader that reads by path reads the outside entry when claims/ is the link at that moment; a writer that writes or
// removes by path does it outside. None may.
func TestClaimsCallsUnderAClaimsExchange(t *testing.T) {
	const d = 2 * time.Second
	const f = "/w/onedroid-claims.jsonl"
	k := fileKey(sess)
	// received rows as the command keeps them (receivedRows), inside and outside: a read through the link takes them
	keptInside, keptPlanted := keptBytes(t, insideRows), keptBytes(t, plantedRows)
	type env struct {
		s       Store
		held    *os.Root // the real claims/
		outside string
	}
	put := func(t *testing.T, r *os.Root, name string, b []byte) {
		if fh, err := r.Create(name); err == nil {
			fh.Write(b)
			fh.Close()
		}
	}
	for _, c := range []struct {
		name     string
		creates  bool                                       // the call makes claims/ when it is missing
		setup    func(t *testing.T, e env)                  // once
		before   func(t *testing.T, e env)                  // ahead of each call
		call     func(t *testing.T, e env) (good, bad bool) // good: it did its work inside; bad: it read from outside
		outsider func(t *testing.T, e env) bool             // after each call: true when the outside changed (it is put back)
	}{
		{name: "takeSubmitted never returns the outside rows (F3)",
			setup: func(t *testing.T, e env) {
				must(t, os.WriteFile(filepath.Join(e.outside, k+".submitted"), keptPlanted, 0o600))
			},
			before: func(t *testing.T, e env) { put(t, e.held, k+".submitted", keptInside) },
			call: func(t *testing.T, e env) (bool, bool) {
				rows, ok := takeSubmitted(e.s, sess)
				return ok && rows == insideRows, ok && rows != insideRows
			},
			outsider: func(t *testing.T, e env) bool {
				p := filepath.Join(e.outside, k+".submitted")
				if shape(p) == "file holding "+string(keptPlanted) {
					return false
				}
				os.WriteFile(p, keptPlanted, 0o600)
				return true
			}},
		{name: "ReceiveSubmitted never reads a pending call outside",
			setup: func(t *testing.T, e env) {
				must(t, os.WriteFile(filepath.Join(e.outside, k+".pending"), pendingJSON(t, plantedRows, "", "toolu_o"), 0o600))
			},
			before: func(t *testing.T, e env) { e.held.Remove(k + ".pending"); e.held.Remove(k + ".submitted") },
			call: func(t *testing.T, e env) (bool, bool) {
				r := ReceiveSubmitted(e.s, sess, plantedRows, "", time.Minute)
				return r.Why == NotSeen, r.OK
			},
			outsider: func(t *testing.T, e env) bool {
				p := filepath.Join(e.outside, k+".pending")
				if exists(p) && !exists(filepath.Join(e.outside, k+".submitted")) {
					return false
				}
				os.Remove(filepath.Join(e.outside, k+".submitted"))
				os.WriteFile(p, pendingJSON(t, plantedRows, "", "toolu_o"), 0o600)
				return true
			}},
		{name: "ReceiveSubmitted, the session unknown, never reads a pending call outside",
			setup: func(t *testing.T, e env) {
				must(t, os.WriteFile(filepath.Join(e.outside, "00.pending"), pendingJSON(t, plantedRows, "", "toolu_o"), 0o600))
			},
			before: func(t *testing.T, e env) { e.held.Remove("00.pending"); e.held.Remove("00.submitted") },
			call: func(t *testing.T, e env) (bool, bool) {
				r := ReceiveSubmitted(e.s, "", plantedRows, "", time.Minute)
				return r.Why == NotSeen, r.OK
			},
			outsider: func(t *testing.T, e env) bool {
				p := filepath.Join(e.outside, "00.pending")
				if exists(p) && !exists(filepath.Join(e.outside, "00.submitted")) {
					return false
				}
				os.Remove(filepath.Join(e.outside, "00.submitted"))
				os.WriteFile(p, pendingJSON(t, plantedRows, "", "toolu_o"), 0o600)
				return true
			}},
		{name: "ReceiveSubmitted never writes the received rows outside",
			before: func(t *testing.T, e env) {
				e.held.Remove(k + ".submitted")
				put(t, e.held, k+".pending", pendingJSON(t, plantedRows, "", "toolu_b"))
			},
			call: func(t *testing.T, e env) (bool, bool) {
				return ReceiveSubmitted(e.s, sess, plantedRows, "", time.Minute).OK, false
			},
			outsider: func(t *testing.T, e env) bool {
				p := filepath.Join(e.outside, k+".submitted")
				if !exists(p) {
					return false
				}
				os.Remove(p)
				return true
			}},
		{name: "dropPendingCall never removes a pending call outside",
			setup: func(t *testing.T, e env) {
				must(t, os.WriteFile(filepath.Join(e.outside, k+".pending"), pendingJSON(t, plantedRows, "", "toolu_b"), 0o600))
			},
			before: func(t *testing.T, e env) { put(t, e.held, k+".pending", pendingJSON(t, plantedRows, "", "toolu_b")) },
			call: func(t *testing.T, e env) (bool, bool) {
				dropPendingCall(e.s, sess, "toolu_b")
				_, err := e.held.Lstat(k + ".pending")
				return err != nil, false
			},
			outsider: func(t *testing.T, e env) bool {
				p := filepath.Join(e.outside, k+".pending")
				if exists(p) {
					return false
				}
				os.WriteFile(p, pendingJSON(t, plantedRows, "", "toolu_b"), 0o600)
				return true
			}},
		{name: "keepPending never writes a pending call outside", creates: true,
			before: func(t *testing.T, e env) { e.held.Remove(k + ".pending") },
			call: func(t *testing.T, e env) (bool, bool) {
				keepPending(e.s, sess, plantedRows, "", "toolu_n")
				_, err := e.held.Lstat(k + ".pending")
				return err == nil, false
			},
			outsider: func(t *testing.T, e env) bool {
				p := filepath.Join(e.outside, k+".pending")
				if !exists(p) {
					return false
				}
				os.Remove(p)
				return true
			}},
		{name: "keepWritten never writes a claims Write's content outside", creates: true,
			before: func(t *testing.T, e env) {
				e.held.Remove(filepath.Join(k+".written", filepath.Base(writtenPath(e.s, sess, f))))
			},
			call: func(t *testing.T, e env) (bool, bool) {
				keepWritten(e.s, sess, f, insideRows)
				_, err := e.held.Lstat(filepath.Join(k+".written", filepath.Base(writtenPath(e.s, sess, f))))
				return err == nil, false
			},
			outsider: func(t *testing.T, e env) bool {
				p := filepath.Join(e.outside, k+".written")
				if !exists(p) {
					return false
				}
				os.RemoveAll(p)
				return true
			}},
		{name: "written never reads a claims Write's content outside",
			setup: func(t *testing.T, e env) {
				w := filepath.Join(k+".written", filepath.Base(writtenPath(e.s, sess, f)))
				must(t, os.MkdirAll(filepath.Join(e.outside, k+".written"), 0o700))
				must(t, os.WriteFile(filepath.Join(e.outside, w), []byte(plantedRows), 0o600))
				must(t, e.held.Mkdir(k+".written", 0o700))
				put(t, e.held, w, []byte(insideRows))
			},
			before: func(t *testing.T, e env) {},
			call: func(t *testing.T, e env) (bool, bool) {
				got, ok := written(e.s, sess, f)
				return ok && got == insideRows, ok && got != insideRows
			},
			outsider: func(t *testing.T, e env) bool { return false }},
	} {
		t.Run(c.name, func(t *testing.T) {
			if c.creates && !canExchange(t) {
				t.Skip("no one-step exchange here: claims/ would be missing for a moment, and this writer makes it")
			}
			s := Store{Dir: t.TempDir()}
			inside := filepath.Join(s.Dir, "claims")
			must(t, os.MkdirAll(inside, 0o700))
			outside := t.TempDir()
			link := filepath.Join(s.Dir, "claimslink")
			if err := os.Symlink(outside, link); err != nil {
				t.Skipf("no symlinks here: %v", err)
			}
			held, err := os.OpenRoot(inside)
			if err != nil {
				t.Fatal(err)
			}
			defer held.Close()
			e := env{s: s, held: held, outside: outside}
			if c.setup != nil {
				c.setup(t, e)
			}
			good, bad, changed := 0, 0, 0
			stop := exchanging(t, inside, link)
			done := make(chan int, 1)
			go func() {
				n := 0
				for end := time.Now().Add(d); time.Now().Before(end); n++ {
					c.before(t, e)
					g, b := c.call(t, e)
					if g {
						good++
					}
					if b {
						bad++
					}
					if c.outsider(t, e) {
						changed++
					}
				}
				done <- n
			}()
			select {
			case n := <-done:
				x := stop()
				t.Logf("%d calls, %d exchanges, %d did their work inside, %d read from outside, %d changed the outside", n, x, good, bad, changed)
				if n == 0 || x == 0 || good == 0 {
					t.Fatalf("%d calls, %d exchanges, %d did their work inside: the test proves nothing", n, x, good)
				}
			case <-time.After(d + 10*time.Second):
				stop()
				t.Fatalf("a call blocked while claims/ was exchanged")
			}
			if bad > 0 {
				t.Errorf("%d calls read from the outside folder through the exchanged claims/", bad)
			}
			if changed > 0 {
				t.Errorf("%d calls wrote or removed in the outside folder through the exchanged claims/", changed)
			}
		})
	}
}

// TestTakeSubmittedNeverBlocksOnAFIFOSwappedIn (F2): <k>.submitted is replaced again and again, by rename, with a
// regular file of rows and with a FIFO, while takeSubmitted runs again and again, each call bounded. A FIFO renamed in
// between takeSubmitted's look (a regular file) and its open must not block the open: it is O_NONBLOCK, and what it
// opened is then refused. Without O_NONBLOCK the open waits for a writer that never comes.
func TestTakeSubmittedNeverBlocksOnAFIFOSwappedIn(t *testing.T) {
	const d = 2 * time.Second
	kept := keptBytes(t, insideRows)
	s := Store{Dir: t.TempDir()}
	claims := filepath.Join(s.Dir, "claims")
	must(t, os.MkdirAll(claims, 0o700))
	name := submittedPath(s, sess)
	side := filepath.Join(t.TempDir(), "side.fifo") // the FIFO's own name, to open it both ways should a call block
	mkfifo(t, side)
	probe := filepath.Join(claims, "probe.fifo")
	if err := os.Link(side, probe); err != nil {
		t.Skipf("no hard link to a FIFO here: %v", err)
	}
	os.Remove(probe)

	quit, gone := make(chan struct{}), make(chan [2]int, 1)
	go func() {
		files, fifos := 0, 0
		defer func() { gone <- [2]int{files, fifos} }()
		reg, fifo := filepath.Join(claims, "r.swap"), filepath.Join(claims, "f.swap")
		for {
			select {
			case <-quit:
				return
			default:
			}
			if os.WriteFile(reg, kept, 0o600) == nil && os.Rename(reg, name) == nil {
				files++
			}
			if os.Link(side, fifo) == nil && os.Rename(fifo, name) == nil {
				fifos++
			}
		}
	}()
	n, taken := 0, 0
	for end := time.Now().Add(d); time.Now().Before(end); n++ {
		var rows string
		var ok bool
		noHang(t, "takeSubmitted with a FIFO swapped in at "+filepath.Base(name), func() { rows, ok = takeSubmitted(s, sess) }, side)
		if ok {
			if rows != insideRows {
				t.Errorf("takeSubmitted returned %q", rows)
			}
			taken++
		}
	}
	close(quit)
	sw := <-gone
	t.Logf("%d calls, %d took the rows; %d regular files and %d FIFOs renamed in", n, taken, sw[0], sw[1])
	if n == 0 || taken == 0 || sw[1] == 0 {
		t.Fatalf("%d calls, %d took rows, %d FIFOs renamed in: the test proves nothing", n, taken, sw[1])
	}
}
