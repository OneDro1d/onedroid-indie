// SPDX-License-Identifier: Apache-2.0

package recorder

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// The seventh check of #28, N4: docs/PRODUCT.md says the sweep and the Stop remove only what the store makes (in a
// claims Write folder a Write's content, named by 64 lowercase hex characters, and temps; at a pending call's or
// received rows' name anything but a folder) and never a folder. The mutants that drop storeEntry's name check, or let
// removeFileIn remove a folder, passed every suite: the folders the tests planted were never empty (a folder that is
// not empty cannot be removed anyway), and every foreign name had letters no hex name has. These pin both statements
// with empty folders and with names a weaker check would take.

// leftoverRemovers are the ways the store drops a session's leftovers: the real hooks (the Stop, a new prompt, the
// session's end) and the sweep at another session's start, which needs the session silent (no record, all old).
var leftoverRemovers = []struct {
	name  string
	stale bool // the leftovers must be old, and the session's record gone, for this one to act
	run   func(t *testing.T, s Store)
}{
	{"the Stop", false, func(t *testing.T, s Store) {
		answer(t, s, "Stop", map[string]any{"last_assistant_message": "done"})
	}},
	{"UserPromptSubmit", false, func(t *testing.T, s Store) {
		answer(t, s, "UserPromptSubmit", map[string]any{"prompt": "again"})
	}},
	{"SessionEnd", false, func(t *testing.T, s Store) {
		answer(t, s, "SessionEnd", map[string]any{"reason": "prompt_input_exit"})
	}},
	{"the sweep", true, func(t *testing.T, s Store) { sweepClaimsCalls(s, time.Now(), swapStarting) }},
}

// leftoverStore is a store with the session started; for a stale remover its record is then removed, so its
// leftovers' own (old) times decide.
func leftoverStore(t *testing.T, stale bool) Store {
	t.Helper()
	s := Store{Dir: t.TempDir()}
	answer(t, s, "SessionStart", map[string]any{"source": "startup"})
	if err := os.MkdirAll(writtenDir(s, sess), 0o700); err != nil {
		t.Fatal(err)
	}
	if stale {
		os.Remove(filepath.Join(s.sessions(), fileKey(sess)+".jsonl"))
	}
	return s
}

// age sets every entry under the claims folder 30 h old when stale.
func age(t *testing.T, s Store, stale bool) {
	t.Helper()
	if !stale {
		return
	}
	old := time.Now().Add(-30 * time.Hour)
	filepath.Walk(filepath.Join(s.Dir, "claims"), func(p string, _ os.FileInfo, err error) error {
		if err == nil && p != filepath.Join(s.Dir, "claims") {
			os.Chtimes(p, old, old)
		}
		return nil
	})
}

func TestAFolderAtAStoreNameIsNeverRemoved(t *testing.T) {
	for _, r := range leftoverRemovers {
		t.Run(r.name, func(t *testing.T) {
			s := leftoverStore(t, r.stale)
			// empty folders: a removal that does not refuse a folder removes them
			folders := []string{pendingPath(s, sess), submittedPath(s, sess), filepath.Join(writtenDir(s, sess), storeName(7))}
			for _, p := range folders {
				if err := os.Mkdir(p, 0o700); err != nil {
					t.Fatal(err)
				}
			}
			// and what the store does make there, so a remover that acts at all is seen acting
			made := writtenPath(s, sess, "/w/onedroid-claims.jsonl")
			if err := os.WriteFile(made, []byte("x\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			age(t, s, r.stale)

			r.run(t, s)

			for _, p := range folders {
				if fi, err := os.Lstat(p); err != nil || !fi.IsDir() {
					t.Errorf("%s removed the empty folder %s (%v)", r.name, rel(s, p), err)
				}
			}
			if exists(made) {
				t.Errorf("%s did not act: the Write's content %s is still there", r.name, rel(s, made))
			}
		})
	}
}

// notStoreEntries are names a .written folder may hold that the store never gives an entry there: a weaker storeEntry
// (no length check, no hex check, upper case let in, no digits for a temp) takes some of them.
func notStoreEntries() []string {
	h := storeName(5)
	return []string{
		"deadbeef",                     // hex, but short
		strings.Repeat("a", 63),        // one short
		strings.Repeat("a", 65),        // one long
		strings.ToUpper(h[:62]) + "AB", // 64 hex characters, upper case
		h[:63] + "g",                   // 64 characters, one not hex
		".x.tmp",                       // a temp's shape with no digits
		"x.5.tmp",                      // a temp's shape with no leading dot
		"doc.txt",
	}
}

// notStoreNames are names in claims/ itself that are none of the store's leftovers: no .pending, .submitted or
// .written ending, not a temp, or the session's claims line.
func notStoreNames() []string {
	k := fileKey(sess)
	return []string{"notes.txt", "README", ".hidden", k + ".pending.bak", k + ".submittedx", k + ".writtenx", "x.5.tmp", ".x.tmp"}
}

func TestANonStoreNameIsNeverRemoved(t *testing.T) {
	for _, r := range leftoverRemovers {
		t.Run(r.name, func(t *testing.T) {
			s := leftoverStore(t, r.stale)
			var theirs []string
			for _, n := range notStoreEntries() {
				theirs = append(theirs, filepath.Join(writtenDir(s, sess), n))
			}
			for _, n := range notStoreNames() {
				theirs = append(theirs, filepath.Join(s.Dir, "claims", n))
			}
			for _, p := range theirs {
				if err := os.WriteFile(p, []byte("the person's\n"), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			line := filepath.Join(s.Dir, "claims", fileKey(sess)+".jsonl")
			if !exists(line) {
				os.WriteFile(line, []byte("{}\n"), 0o600)
			}
			theirs = append(theirs, line)
			// what the store does make, so a remover that acts at all is seen acting
			made := []string{writtenPath(s, sess, "/w/onedroid-claims.jsonl"), filepath.Join(writtenDir(s, sess), ".0123abcd.42.tmp")}
			for _, p := range made {
				if err := os.WriteFile(p, []byte("x\n"), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			age(t, s, r.stale)

			r.run(t, s)

			for _, p := range theirs {
				if !exists(p) {
					t.Errorf("%s removed %s, a name the store never makes", r.name, rel(s, p))
				}
			}
			for _, p := range made {
				if exists(p) {
					t.Errorf("%s did not act: %s is still there", r.name, rel(s, p))
				}
			}
			if !exists(writtenDir(s, sess)) {
				t.Errorf("%s removed the .written folder that holds the person's files", r.name)
			}
		})
	}
}
