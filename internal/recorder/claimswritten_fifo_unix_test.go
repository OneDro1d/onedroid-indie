// SPDX-License-Identifier: Apache-2.0

//go:build unix

package recorder

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

// Round 9 of #28, F2: the session's .written folder itself (claims/<k>.written), not an entry in it. The two hooks
// that open it, a claims Write's PostToolUse (keepWritten) and a `onedroid claims submit <file>` PreToolUse
// (written), open it as a folder of claims/ held open, so a FIFO planted at its name is refused at once (a plain
// Root.OpenRoot(name) waits on it for a writer, past Claude Code's hook budget) and a link at its name is not
// followed, even to another folder inside claims/ (a plain Root.OpenRoot(name) follows it while it stays in claims/).
// TestClaimsHooksNeverOpenAFIFO plants its FIFOs at .written entries, never at the folder's own name.

// writtenHookBound is how long each hook may take here: well under Claude Code's hook budget, and far over what the
// hooks take (milliseconds).
const writtenHookBound = 5 * time.Second

// writtenHookIn runs f, the hook, and fails the test when it has not returned within writtenHookBound. It then holds
// every FIFO in fifos open for both reading and writing, so a call blocked opening one returns and the test ends with a
// --- FAIL line rather than at the go test timeout. It logs and returns how long f took.
func writtenHookIn(t *testing.T, what string, f func(), fifos ...string) time.Duration {
	t.Helper()
	done := make(chan struct{})
	start := time.Now()
	go func() { f(); close(done) }()
	select {
	case <-done:
		took := time.Since(start)
		t.Logf("%s returned in %v", what, took)
		return took
	case <-time.After(writtenHookBound):
		var held []*os.File
		for _, p := range fifos {
			if h, err := os.OpenFile(p, os.O_RDWR, 0); err == nil {
				held = append(held, h)
			}
		}
		select {
		case <-done:
		case <-time.After(10 * time.Second):
		}
		for _, h := range held {
			h.Close()
		}
		t.Fatalf("%s blocked for %v (bound %v): it waited on the FIFO at the .written folder's name", what, time.Since(start), writtenHookBound)
		return 0
	}
}

// writtenStart is a session after its prompt, before any claims Write.
func writtenStart(t *testing.T) Store {
	t.Helper()
	s := Store{Dir: t.TempDir()}
	answer(t, s, "SessionStart", map[string]any{"source": "startup"})
	answer(t, s, "UserPromptSubmit", map[string]any{"prompt": "do it"})
	return s
}

// writtenClaimsFile is a claims file path with nothing in it a shell would read differently.
func writtenClaimsFile(t *testing.T) string {
	t.Helper()
	d, err := os.MkdirTemp("", "cw")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(d) })
	return filepath.Join(d, "onedroid-claims.jsonl")
}

func writtenRecordLines(s Store) int {
	b, _ := os.ReadFile(filepath.Join(s.sessions(), fileKey(sess)+".jsonl"))
	return bytes.Count(b, []byte("\n"))
}

func claimsWrite(t *testing.T, s Store, f, content string) {
	answer(t, s, "PostToolUse", map[string]any{"tool_name": "Write", "tool_use_id": "toolu_w", "tool_input": map[string]any{"file_path": f, "content": content}})
}

func claimsSubmitFile(t *testing.T, s Store, f string) {
	answer(t, s, "PreToolUse", map[string]any{"tool_name": "Bash", "tool_use_id": "toolu_f", "tool_input": map[string]any{"command": "onedroid claims submit '" + f + "'"}})
}

// namesInDir lists a folder by its path (for the test's look only).
func namesInDir(t *testing.T, d string) []string {
	t.Helper()
	es, err := os.ReadDir(d)
	if err != nil {
		t.Fatalf("listing %s: %v", d, err)
	}
	var names []string
	for _, e := range es {
		names = append(names, e.Name())
	}
	return names
}

const writtenRows = `{"claim":"ran the tests"}`

func TestWrittenFolderNeverOpensAFIFO(t *testing.T) {
	plant := func(t *testing.T, s Store) string {
		t.Helper()
		d := writtenDir(s, sess)
		if err := os.MkdirAll(filepath.Dir(d), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := syscall.Mkfifo(d, 0o600); err != nil {
			t.Skipf("mkfifo: %v", err)
		}
		return d
	}
	stillFIFO := func(t *testing.T, d string) {
		t.Helper()
		if fi, err := os.Lstat(d); err != nil || fi.Mode()&os.ModeNamedPipe == 0 {
			t.Errorf("the planted FIFO at %s is not there as it was (%v)", filepath.Base(d), err)
		}
	}

	t.Run("a claims Write's PostToolUse returns at once and keeps nothing", func(t *testing.T) {
		s := writtenStart(t)
		d := plant(t, s)
		f := writtenClaimsFile(t)
		before := writtenRecordLines(s)
		writtenHookIn(t, "PostToolUse Write", func() { claimsWrite(t, s, f, writtenRows+"\n") }, d)
		if writtenRecordLines(s) <= before {
			t.Errorf("the claims Write's PostToolUse was not recorded")
		}
		stillFIFO(t, d)
	})

	t.Run("a submit of the file's PreToolUse returns at once, keeps no rows, and the command says NOT received", func(t *testing.T) {
		s := writtenStart(t)
		d := plant(t, s)
		f := writtenClaimsFile(t)
		before := writtenRecordLines(s)
		writtenHookIn(t, "PreToolUse submit <file>", func() { claimsSubmitFile(t, s, f) }, d)
		if writtenRecordLines(s) <= before {
			t.Errorf("the submit call was not recorded")
		}
		if exists(pendingPath(s, sess)) {
			t.Errorf("rows were kept for the call with a FIFO at the .written folder's name")
		}
		var r Receipt
		writtenHookIn(t, "the command's ReceiveSubmitted", func() { r = ReceiveSubmitted(s, sess, writtenRows, f, time.Minute) }, d)
		if r.OK {
			t.Errorf("received: %+v", r)
		}
		stillFIFO(t, d)
	})

	t.Run("the Write and then the submit of the same file, each at once, NOT received", func(t *testing.T) {
		s := writtenStart(t)
		d := plant(t, s)
		f := writtenClaimsFile(t)
		writtenHookIn(t, "PostToolUse Write", func() { claimsWrite(t, s, f, writtenRows+"\n") }, d)
		writtenHookIn(t, "PreToolUse submit <file>", func() { claimsSubmitFile(t, s, f) }, d)
		var r Receipt
		writtenHookIn(t, "the command's ReceiveSubmitted", func() { r = ReceiveSubmitted(s, sess, writtenRows, f, time.Minute) }, d)
		if r.OK {
			t.Errorf("received: %+v", r)
		}
		stillFIFO(t, d)
	})
}

func TestWrittenFolderNeverFollowsALinkInClaims(t *testing.T) {
	// plant puts a link at claims/<k>.written to claims/other, a folder of claims/ (a relative target: a link that
	// stays in claims/, which Root.OpenRoot would follow), and returns claims/other.
	plant := func(t *testing.T, s Store) string {
		t.Helper()
		other := filepath.Join(s.Dir, "claims", "other")
		if err := os.MkdirAll(other, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink("other", writtenDir(s, sess)); err != nil {
			t.Skipf("no symlinks here: %v", err)
		}
		return other
	}
	stillLink := func(t *testing.T, s Store) {
		t.Helper()
		if fi, err := os.Lstat(writtenDir(s, sess)); err != nil || fi.Mode()&os.ModeSymlink == 0 {
			t.Errorf("the planted link at the .written folder's name is not there as it was (%v)", err)
		}
	}

	t.Run("control: with the store's own .written folder the Write's rows are received", func(t *testing.T) {
		s := writtenStart(t)
		f := writtenClaimsFile(t)
		writtenHookIn(t, "PostToolUse Write", func() { claimsWrite(t, s, f, writtenRows+"\n") })
		if fi, err := os.Lstat(writtenPath(s, sess, f)); err != nil || !fi.Mode().IsRegular() {
			t.Fatalf("the Write's content was not kept in the .written folder (%v)", err)
		}
		writtenHookIn(t, "PreToolUse submit <file>", func() { claimsSubmitFile(t, s, f) })
		var r Receipt
		writtenHookIn(t, "the command's ReceiveSubmitted", func() { r = ReceiveSubmitted(s, sess, writtenRows, f, time.Minute) })
		if !r.OK {
			t.Fatalf("not received with no link planted: %+v", r)
		}
	})

	t.Run("a claims Write's PostToolUse writes nothing into the link's target, and the submit is NOT received", func(t *testing.T) {
		s := writtenStart(t)
		other := plant(t, s)
		f := writtenClaimsFile(t)
		writtenHookIn(t, "PostToolUse Write", func() { claimsWrite(t, s, f, writtenRows+"\n") })
		if names := namesInDir(t, other); len(names) != 0 {
			t.Errorf("the claims Write's PostToolUse wrote into claims/other through the link at %s: %s",
				filepath.Base(writtenDir(s, sess)), strings.Join(names, ", "))
		}
		writtenHookIn(t, "PreToolUse submit <file>", func() { claimsSubmitFile(t, s, f) })
		var r Receipt
		writtenHookIn(t, "the command's ReceiveSubmitted", func() { r = ReceiveSubmitted(s, sess, writtenRows, f, time.Minute) })
		if r.OK {
			t.Errorf("received rows kept through a link: %+v", r)
		}
		stillLink(t, s)
	})

	t.Run("a submit of the file's PreToolUse reads nothing through the link", func(t *testing.T) {
		s := writtenStart(t)
		other := plant(t, s)
		f := writtenClaimsFile(t)
		// what a Write's content would be, put in the link's target under the name the submit looks for
		if err := os.WriteFile(filepath.Join(other, writtenName(f)), []byte(writtenRows+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		writtenHookIn(t, "PreToolUse submit <file>", func() { claimsSubmitFile(t, s, f) })
		if b, err := os.ReadFile(pendingPath(s, sess)); err == nil && bytes.Contains(b, []byte("ran the tests")) {
			t.Errorf("the submit's PreToolUse kept rows it read through the link at %s", filepath.Base(writtenDir(s, sess)))
		}
		var r Receipt
		writtenHookIn(t, "the command's ReceiveSubmitted", func() { r = ReceiveSubmitted(s, sess, writtenRows, f, time.Minute) })
		if r.OK {
			t.Errorf("received rows read through a link: %+v", r)
		}
		stillLink(t, s)
	})
}
