// SPDX-License-Identifier: Apache-2.0

package recorder

import (
	"errors"
	"io"
	"io/fs"
	"math/rand/v2"
	"os"
	"strconv"
)

// The files the claims calls keep under claims/ (a pending submit, received rows, a claims Write's content) are read by
// every PostToolUseFailure, PermissionDenied, submit PreToolUse, claims Write PostToolUse and Stop of the session, and by
// the submit command. Opening a FIFO with no writer (or with no reader, to write) blocks, so one `mkfifo` at such a
// name made each of those hooks hang until Claude Code killed it, and the event was never recorded (the third check of
// #28, F1 and N1). They are read only when they are regular files (not a link, a FIFO, a socket or a device), opened
// so that a FIFO swapped in after the look cannot block, and written by replacing the name (writeKeptIn), which opens
// nothing that was there. Both go through the claims folder held open (openClaims, claimsubmit.go), never by a path.

// openRegular opens p for reading when it is a regular file (not a link, a FIFO, a socket or a device), and returns
// what it is; errNotRegular otherwise. Session records (sessions/*.jsonl) are opened through it too: FlagOpen runs in
// every SessionStart and in `onedroid sessions`, verdict and doctor, and a record that was a FIFO hung each of them for
// good (the third check of #28, N1).
func openRegular(p string) (*os.File, os.FileInfo, error) {
	pre, err := os.Lstat(p)
	if err != nil {
		return nil, nil, err
	}
	if !pre.Mode().IsRegular() {
		return nil, nil, errNotRegular
	}
	f, err := os.OpenFile(p, os.O_RDONLY|oNonblock, 0)
	if err != nil {
		return nil, nil, err
	}
	st, err := f.Stat()
	if err != nil {
		f.Close()
		return nil, nil, err
	}
	if !st.Mode().IsRegular() || !os.SameFile(pre, st) { // swapped between the look and the open
		f.Close()
		return nil, nil, errNotRegular
	}
	return f, st, nil
}

// readKept returns the content of p and what it is, when p is a regular file; errNotRegular otherwise.
func readKept(p string) ([]byte, os.FileInfo, error) {
	f, st, err := openRegular(p)
	if err != nil {
		return nil, nil, err
	}
	defer f.Close()
	b, err := io.ReadAll(f)
	return b, st, err
}

// readKeptIn is readKept for the entry name of the folder r, held open (os.Root): the look, the open and the check are
// all relative to r, never by a path, so a folder swapped above r after r was opened changes nothing it reads (the
// seventh check of #28, F1). name is read only when the look (Lstat, which does not follow a link) sees a regular file:
// a link, a folder, a FIFO, a socket or a device is errNotRegular, unopened, so a FIFO is never opened and nothing
// waits. The open is O_NONBLOCK, and what it opened must be a regular file and the very one the look saw: os.Root
// follows a link swapped in after the look only while it stays inside r, and the open is then refused, as is a FIFO.
func readKeptIn(r *os.Root, name string) ([]byte, os.FileInfo, error) {
	pre, err := r.Lstat(name)
	if err != nil {
		return nil, nil, err
	}
	if !pre.Mode().IsRegular() {
		return nil, nil, errNotRegular
	}
	f, err := r.OpenFile(name, os.O_RDONLY|oNonblock, 0)
	if err != nil {
		return nil, nil, err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return nil, nil, err
	}
	if !st.Mode().IsRegular() || !os.SameFile(pre, st) { // swapped between the look and the open
		return nil, nil, errNotRegular
	}
	b, err := io.ReadAll(f)
	return b, st, err
}

// writeKeptIn replaces the entry name of the folder r, held open (os.Root), with b (0600): relative to r, never by a
// path, so a claims/ that is a link, or one exchanged with a link after r was opened, gets nothing (the eighth check
// of #28, F1). Nothing that was at the name is opened: a FIFO or a link there is replaced, not written through, and a
// folder there stays (the write fails). replaceIn does it as this system allows (claimsreplace_*.go).
func writeKeptIn(r *os.Root, name string, b []byte) error { return replaceIn(r, name, b) }

// createTempIn creates, new (O_EXCL), a temp file for name in r, named as writeAtomic names its temps
// (".<name>.<digits>.tmp"), so the sweep of a killed hook's temps finds it.
func createTempIn(r *os.Root, name string) (string, *os.File, error) {
	for range 100 {
		tmp := "." + name + "." + strconv.FormatUint(uint64(rand.Uint32()), 10) + ".tmp"
		f, err := r.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
		if errors.Is(err, fs.ErrExist) {
			continue
		}
		return tmp, f, err
	}
	return "", nil, fs.ErrExist
}

// writeSynced writes b to f, syncs and closes it, and returns the first error.
func writeSynced(f *os.File, b []byte) error {
	_, werr := f.Write(b)
	serr := f.Sync()
	cerr := f.Close()
	switch {
	case werr != nil:
		return werr
	case serr != nil:
		return serr
	}
	return cerr
}
