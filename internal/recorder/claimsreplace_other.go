// SPDX-License-Identifier: Apache-2.0

//go:build !linux

package recorder

import "os"

// replaceIn replaces name in r with b. Go's syscall has no renameat here, and os.Root no Rename before Go 1.25, so
// a rename relative to r is not to be had: what is at name (a file, a link or a FIFO, never a folder) is removed by its
// name, unopened, and name is created anew (O_EXCL, so nothing put there in between is opened or followed), written
// and synced, all relative to r. It is not one step: a hook or a submit command killed mid-write leaves a short file.
// A short pending call or claims Write content matches no rows (the submit says NOT received); short received rows
// (the command killed before it printed anything) do not parse as the kept object, and that turn's Stop takes
// nothing (receivedRowsIn, claimsubmit.go).
func replaceIn(r *os.Root, name string, b []byte) error {
	removeFileIn(r, name)
	f, err := r.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	if err := writeSynced(f, b); err != nil {
		r.Remove(name)
		return err
	}
	return nil
}
