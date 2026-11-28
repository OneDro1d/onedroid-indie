// SPDX-License-Identifier: Apache-2.0

package plane

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

// outsideFile is a file beside the store that a planted link points at.
func outsideFile(t *testing.T) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "outside")
	if err := os.WriteFile(p, []byte("untouched\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func plant(t *testing.T, target, at string) {
	t.Helper()
	if err := os.Symlink(target, at); err != nil {
		t.Skipf("no symlinks here: %v", err)
	}
}

func untouched(t *testing.T, p string) {
	t.Helper()
	if b, _ := os.ReadFile(p); string(b) != "untouched\n" {
		t.Fatalf("the file behind the planted link was written: %q", b)
	}
}

// A link planted at the fixed "<file>.tmp" must not be written through.
func TestWriteAtomicNeverFollowsALink(t *testing.T) {
	home := t.TempDir()
	os.MkdirAll(Dir(home), 0o700)
	out := outsideFile(t)
	plant(t, out, path(home, "cursors.json.tmp"))
	if err := writeAtomic(path(home, "cursors.json"), []byte("{}\n")); err != nil {
		t.Fatal(err)
	}
	untouched(t, out)
	if b, _ := os.ReadFile(path(home, "cursors.json")); string(b) != "{}\n" {
		t.Fatalf("cursors.json = %q", b)
	}
}

// skipped.jsonl as a link: the note is not written through it.
func TestNoteSkippedNeverFollowsALink(t *testing.T) {
	home := t.TempDir()
	os.MkdirAll(Dir(home), 0o700)
	out := outsideFile(t)
	plant(t, out, path(home, "skipped.jsonl"))
	noteSkipped(home, "s.jsonl", 0, "not an entry", time.Now())
	untouched(t, out)
}

// runner-refusals.jsonl as a link: the refusal is not written through it, and the failure is returned.
func TestNoteRefusalNeverFollowsALink(t *testing.T) {
	home := t.TempDir()
	os.MkdirAll(Dir(home), 0o700)
	out := outsideFile(t)
	plant(t, out, path(home, "runner-refusals.jsonl"))
	if err := NoteRefusal(home, RunnerRefusal{TS: time.Now(), RequestID: "r1", Reason: "x"}); err == nil {
		t.Error("a refusal that could not be written must say so")
	}
	untouched(t, out)
}
