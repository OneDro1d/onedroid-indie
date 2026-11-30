// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"os"
	"path/filepath"
	"testing"
)

// The check of #28, F2: nothing failed when the command removed the file without its same-file check. removeRead
// removes the path only while it is still the very file the command read.
func TestRemoveReadRemovesOnlyTheFileItRead(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "onedroid-claims.jsonl")
	os.WriteFile(path, []byte("read\n"), 0o600)
	// as claimsSubmit does: what the open file says it is. (On Windows an Lstat's identity is looked up by path, later.)
	stat := func() os.FileInfo {
		f, err := os.Open(path)
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		fi, err := f.Stat()
		if err != nil {
			t.Fatal(err)
		}
		return fi
	}
	read := stat()
	// another file of the same size renamed into place after the read (the second check of #28: a size check passed)
	other := filepath.Join(dir, "other")
	os.WriteFile(other, []byte("diff\n"), 0o600)
	if err := os.Rename(other, path); err != nil {
		t.Fatal(err)
	}
	removeRead(path, read)
	if b, err := os.ReadFile(path); err != nil || string(b) != "diff\n" {
		t.Errorf("a file the command never read was removed or changed: %q %v", b, err)
	}
	// the file it read is removed
	removeRead(path, stat())
	if _, err := os.Lstat(path); err == nil {
		t.Errorf("the file it read is still there")
	}
	removeRead(path, nil) // nothing read: nothing to do, no panic
}
