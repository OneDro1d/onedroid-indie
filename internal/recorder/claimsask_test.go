// SPDX-License-Identifier: Apache-2.0

package recorder

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

const askID = "3f1c2a9e-0000-4000-8000-0000000000cc"

// A claims-ask folder that is a symlink is never written through, and a session file found
// through one does not count.
func TestSessionAskNeverFollowsASymlinkedFolder(t *testing.T) {
	s := store(t)
	outside := t.TempDir()
	os.MkdirAll(s.Dir, 0o700)
	if err := os.Symlink(outside, filepath.Join(s.Dir, "claims-ask")); err != nil {
		t.Skip("no symlinks here")
	}
	if err := SetSessionAsk(s, askID, true); err == nil || !strings.Contains(err.Error(), "symlink") {
		t.Fatalf("on through a symlinked folder: %v", err)
	}
	if ents, _ := os.ReadDir(outside); len(ents) != 0 {
		t.Fatalf("wrote through the symlink: %v", ents)
	}
	os.WriteFile(filepath.Join(outside, askID), nil, 0o600)
	if SessionAsk(s, askID) {
		t.Fatal("a session file reached through a symlinked folder counted as on")
	}
}

// Only a regular file is a session's ask; a directory or a symlink with the session's name is not.
func TestSessionAskIsARegularFileOnly(t *testing.T) {
	s := store(t)
	dir := filepath.Join(s.Dir, "claims-ask")
	os.MkdirAll(filepath.Join(dir, askID), 0o700)
	if SessionAsk(s, askID) {
		t.Fatal("a directory named like the session counted as on")
	}
	// The status says why, like an unreadable folder, never a plain "off".
	if on, _, err := SessionAskState(s, askID); on || err == nil || !strings.Contains(err.Error(), "is not a regular file") {
		t.Fatalf("a directory named like the session: on %v, err %v", on, err)
	}
	if b, _ := os.ReadFile(filepath.Join(s.Dir, "errors.log")); !strings.Contains(string(b), "is not a regular file") {
		t.Fatalf("errors.log says nothing about the directory: %q", b)
	}
	other := "3f1c2a9e-0000-4000-8000-0000000000dd"
	target := filepath.Join(t.TempDir(), "x")
	os.WriteFile(target, nil, 0o600)
	if os.Symlink(target, filepath.Join(dir, other)) == nil && SessionAsk(s, other) {
		t.Fatal("a symlink named like the session counted as on")
	}
	// on, over a directory with that name: refused, not silently replaced
	if err := SetSessionAsk(s, askID, true); err == nil {
		t.Fatal("on over a directory with the session's name must be refused")
	}
}

// A folder the hook cannot read is said, never a silent off: errors.log gets a line, and SessionAskState
// returns the error for the status command.
func TestSessionAskUnreadableIsSaid(t *testing.T) {
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("permission bits do not stop this user here")
	}
	s := store(t)
	if err := SetSessionAsk(s, askID, true); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(s.Dir, "claims-ask")
	os.Chmod(dir, 0o000)
	t.Cleanup(func() { os.Chmod(dir, 0o700) })
	on, _, err := SessionAskState(s, askID)
	if on || err == nil {
		t.Fatalf("an unreadable folder: on %v, err %v", on, err)
	}
	if SessionAsk(s, askID) {
		t.Fatal("an unreadable folder counted as on")
	}
	b, _ := os.ReadFile(filepath.Join(s.Dir, "errors.log"))
	if !strings.Contains(string(b), "claims ask") {
		t.Fatalf("errors.log says nothing about the unreadable folder: %q", b)
	}
}
