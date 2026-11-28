// SPDX-License-Identifier: Apache-2.0

//go:build linux

package recorder

import (
	"os"
	"syscall"
)

// replaceIn replaces name in r with b in one step: a new temp file in r, written and synced, then renamed over name
// with renameat(2) relative to r's own handle, so a reader sees the old content or the new, never part of it, and a
// hook killed mid-write leaves only a temp file (the sweep removes it).
func replaceIn(r *os.Root, name string, b []byte) error {
	tmp, f, err := createTempIn(r, name)
	if err != nil {
		return err
	}
	ok := false
	defer func() {
		if !ok {
			r.Remove(tmp)
		}
	}()
	if err := writeSynced(f, b); err != nil {
		return err
	}
	d, err := r.Open(".")
	if err != nil {
		return err
	}
	defer d.Close()
	fd := int(d.Fd())
	if err := syscall.Renameat(fd, tmp, fd, name); err != nil {
		return &os.LinkError{Op: "renameat", Old: tmp, New: name, Err: err}
	}
	ok = true
	d.Sync() // the new name on disk; best effort, as safefile.SyncDir
	return nil
}
