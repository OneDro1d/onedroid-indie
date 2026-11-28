// SPDX-License-Identifier: Apache-2.0

//go:build unix

package recorder

import (
	"bytes"
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"

	"github.com/OneDro1d/onedroid-indie/record"
)

// The third check of #28, F1 and N1: a FIFO at one of the session's own claims files (its .pending, its .submitted, a
// claims Write's content under .written/) made the hooks that read or write that file block until Claude Code killed
// them, so the event was never recorded: every PostToolUseFailure and PermissionDenied of the session (dropPendingCall),
// a submit's PreToolUse (keepPending), the Stop (takeSubmitted), a claims Write's PostToolUse (keepWritten), and the
// submit command (findPending). One `mkfifo` in the agent's own Bash was enough. These files are now read only when
// they are regular files and written by replacing the name, so nothing ever opens a FIFO.

// noHang runs f and fails the test when it has not returned within 5 s; it then opens every FIFO in fifos both ways,
// so the blocked call returns and the test can end.
func noHang(t *testing.T, what string, f func(), fifos ...string) {
	t.Helper()
	done := make(chan struct{})
	go func() { f(); close(done) }()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		for _, p := range fifos {
			if h, err := os.OpenFile(p, os.O_RDWR, 0); err == nil {
				h.Close()
			}
		}
		<-done
		t.Fatalf("%s blocked on a FIFO for 5 s", what)
	}
}

func mkfifo(t *testing.T, p string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := syscall.Mkfifo(p, 0o600); err != nil {
		t.Skipf("mkfifo: %v", err)
	}
}

func recordLines(t *testing.T, s Store, session string) int {
	t.Helper()
	b, _ := os.ReadFile(filepath.Join(s.sessions(), fileKey(session)+".jsonl"))
	return bytes.Count(b, []byte("\n"))
}

func regularHolding(t *testing.T, p, want string) {
	t.Helper()
	fi, err := os.Lstat(p)
	if err != nil || !fi.Mode().IsRegular() {
		t.Fatalf("%s is not a regular file now (%v)", filepath.Base(p), err)
	}
	if b, _ := os.ReadFile(p); !bytes.Contains(b, []byte(want)) {
		t.Errorf("%s does not hold %q", filepath.Base(p), want)
	}
}

const fifoSubmit = "onedroid claims submit <<'EOF'\n{\"claim\":\"ran the tests\"}\nEOF\n"

func TestClaimsHooksNeverOpenAFIFO(t *testing.T) {
	start := func(t *testing.T) Store {
		s := Store{Dir: t.TempDir()}
		answer(t, s, "SessionStart", map[string]any{"source": "startup"})
		answer(t, s, "UserPromptSubmit", map[string]any{"prompt": "do it"})
		return s
	}

	for _, c := range []struct {
		event string
		p     map[string]any
	}{
		{"PostToolUseFailure", map[string]any{"tool_name": "Bash", "tool_use_id": "toolu_ls", "tool_input": map[string]any{"command": "ls /nonexistent"}, "error": "Exit code 2"}},
		{"PostToolUseFailure", map[string]any{"tool_name": "Read", "tool_use_id": "toolu_r", "tool_input": map[string]any{"file_path": "/nonexistent"}, "error": "File does not exist."}},
		{"PermissionDenied", map[string]any{"tool_name": "Edit", "tool_use_id": "toolu_e", "reason": "denied"}},
	} {
		t.Run("own .pending a FIFO: "+c.event+" of "+c.p["tool_name"].(string)+" is recorded", func(t *testing.T) {
			s := start(t)
			p := pendingPath(s, sess)
			mkfifo(t, p)
			before := recordLines(t, s, sess)
			noHang(t, c.event, func() { answer(t, s, c.event, c.p) }, p)
			if recordLines(t, s, sess) <= before {
				t.Errorf("the %s was not recorded", c.event)
			}
		})
	}

	t.Run("own .pending a FIFO: a submit's PreToolUse keeps the call in a regular file", func(t *testing.T) {
		s := start(t)
		p := pendingPath(s, sess)
		mkfifo(t, p)
		noHang(t, "PreToolUse", func() {
			answer(t, s, "PreToolUse", map[string]any{"tool_name": "Bash", "tool_use_id": "toolu_b", "tool_input": map[string]any{"command": fifoSubmit}})
		}, p)
		regularHolding(t, p, "ran the tests")
	})

	t.Run("own .written entry a FIFO: a claims Write's PostToolUse keeps the content in a regular file", func(t *testing.T) {
		s := start(t)
		f := filepath.Join(t.TempDir(), "onedroid-claims.jsonl")
		w := writtenPath(s, sess, f)
		mkfifo(t, w)
		noHang(t, "PostToolUse Write", func() {
			answer(t, s, "PostToolUse", map[string]any{"tool_name": "Write", "tool_use_id": "toolu_w", "tool_input": map[string]any{"file_path": f, "content": "{\"claim\":\"x\"}\n"}})
		}, w)
		regularHolding(t, w, "claim")
	})

	t.Run("own .written entry a FIFO: a submit naming that file keeps nothing and is recorded", func(t *testing.T) {
		s := start(t)
		f := filepath.Join(t.TempDir(), "onedroid-claims.jsonl")
		w := writtenPath(s, sess, f)
		mkfifo(t, w)
		before := recordLines(t, s, sess)
		noHang(t, "PreToolUse submit <file>", func() {
			answer(t, s, "PreToolUse", map[string]any{"tool_name": "Bash", "tool_use_id": "toolu_f", "tool_input": map[string]any{"command": "onedroid claims submit " + f}})
		}, w)
		if recordLines(t, s, sess) <= before {
			t.Errorf("the submit call was not recorded")
		}
		if exists(pendingPath(s, sess)) {
			t.Errorf("a FIFO's content was kept as the call's rows")
		}
	})

	t.Run("own .submitted a FIFO: the Stop is recorded", func(t *testing.T) {
		s := start(t)
		p := submittedPath(s, sess)
		mkfifo(t, p)
		before := recordLines(t, s, sess)
		noHang(t, "Stop", func() { answer(t, s, "Stop", map[string]any{"last_assistant_message": "done"}) }, p)
		if recordLines(t, s, sess) <= before {
			t.Errorf("the Stop was not recorded")
		}
		if exists(p) {
			t.Errorf("the planted FIFO is still there after the Stop")
		}
	})
}

// N1: a session record (sessions/<k>.jsonl) that was a FIFO, or a link to one, and over a day old hung FlagOpen, so
// every later SessionStart, and `onedroid sessions`, verdict and doctor, for good.
func TestSessionRecordsNeverOpenAFIFO(t *testing.T) {
	now := time.Now()
	for _, shape := range []string{"fifo", "link to a fifo"} {
		t.Run(shape, func(t *testing.T) {
			s := Store{Dir: t.TempDir()}
			r := filepath.Join(s.sessions(), "r1.jsonl")
			target := r
			if shape != "fifo" {
				target = filepath.Join(t.TempDir(), "outside.fifo")
			}
			mkfifo(t, target)
			if target != r {
				os.MkdirAll(s.sessions(), 0o700)
				if err := os.Symlink(target, r); err != nil {
					t.Skip("no symlinks here")
				}
			}
			old := now.Add(-25 * time.Hour)
			os.Chtimes(target, old, old)
			noHang(t, "FlagOpen", func() { FlagOpen(s, now, sess) }, target)
			noHang(t, "scan", func() { scan(r, func(record.Entry) {}) }, target)
			noHang(t, "a SessionStart", func() { answer(t, s, "SessionStart", map[string]any{"source": "startup"}) }, target)
		})
	}
}

func TestReceiveSubmittedNeverOpensAFIFO(t *testing.T) {
	rows := `{"claim":"ran the tests"}`

	t.Run("own .pending a FIFO", func(t *testing.T) {
		s := Store{Dir: t.TempDir()}
		p := pendingPath(s, sess)
		mkfifo(t, p)
		var r Receipt
		noHang(t, "ReceiveSubmitted", func() { r = ReceiveSubmitted(s, sess, rows, "", time.Minute) }, p)
		if r.OK {
			t.Errorf("received from a FIFO")
		}
	})

	t.Run("another key's .pending a FIFO, the session unknown", func(t *testing.T) {
		s := Store{Dir: t.TempDir()}
		p := filepath.Join(s.Dir, "claims", "00.pending")
		mkfifo(t, p)
		keepPending(s, sess, rows, "", "toolu_b")
		var r Receipt
		noHang(t, "ReceiveSubmitted", func() { r = ReceiveSubmitted(s, "", rows, "", time.Minute) }, p)
		if !r.OK {
			t.Errorf("the session's own kept call was not received past another key's FIFO: %+v", r)
		}
	})

	t.Run("own .submitted a FIFO: the received rows replace it", func(t *testing.T) {
		s := Store{Dir: t.TempDir()}
		keepPending(s, sess, rows, "", "toolu_b")
		p := submittedPath(s, sess)
		mkfifo(t, p)
		var r Receipt
		noHang(t, "ReceiveSubmitted", func() { r = ReceiveSubmitted(s, sess, rows, "", time.Minute) }, p)
		if !r.OK {
			t.Fatalf("not received: %+v", r)
		}
		regularHolding(t, p, "ran the tests")
	})

	t.Run("own .pending a link to a file outside the store is not read", func(t *testing.T) {
		s := Store{Dir: t.TempDir()}
		outside := filepath.Join(t.TempDir(), "planted")
		keepPending(s, sess, rows, "", "toolu_b")
		b, _ := os.ReadFile(pendingPath(s, sess))
		os.WriteFile(outside, b, 0o600)
		os.Remove(pendingPath(s, sess))
		if err := os.Symlink(outside, pendingPath(s, sess)); err != nil {
			t.Skip("no symlinks here")
		}
		if r := ReceiveSubmitted(s, sess, rows, "", time.Minute); r.OK {
			t.Errorf("received rows through a link")
		}
	})
}
