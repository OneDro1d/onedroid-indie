// SPDX-License-Identifier: Apache-2.0

// Package safefile writes the files the kit keeps under VALOR_HOME and a repo's .git without following a link
// planted there: a symlink at a fixed name ("<file>.tmp", "hook.log") must neither be written through nor
// truncated, because it would send the kit's bytes to a file the person never meant to touch. Standard library
// only, a leaf package, so every writer can use it without an import cycle.
//
//   - PrivateDir makes a folder, or closes the one that is there, for this user only.
//   - Home does so for the kit's own home, which may be a link, and HomeOpen says when it is still open to others.
//   - WriteAtomic replaces a file through a randomly named, exclusively created temp file beside it.
//   - OpenAppend / Append / AppendSync append to a file that is regular and still the same file once opened,
//     and create a new one exclusively.
package safefile

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

// ErrNotRegular: a file the kit writes is a symlink or not a regular file. The kit does not write through a link.
var ErrNotRegular = errors.New("not a regular file: the store does not write through a link")

// StaleTempAge is how old a temp file left by WriteAtomic must be before the next WriteAtomic of the same file
// removes it: a live writer's temp file lives for milliseconds, a crashed one's forever.
const StaleTempAge = 10 * time.Minute

// PrivateDir makes dir (and its parents) when it is not there, and has it open to this user only: a folder that others
// may enter or write is closed to them, and one that cannot be is an error, as is a link or a file in its place.
func PrivateDir(dir string) error {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	fi, err := os.Lstat(dir)
	switch {
	case err != nil:
		return err
	case !fi.IsDir():
		return fmt.Errorf("%s is not a folder of its own (a link?): the store does not write through a link", dir)
	case runtime.GOOS != "windows" && fi.Mode().Perm()&0o077 != 0:
		if err := os.Chmod(dir, 0o700); err != nil {
			return fmt.Errorf("%s is open to other users, and could not be closed: %w", dir, err)
		}
	}
	return nil
}

// Home makes the kit's home (and its parents) when it is not there, and closes one that others may enter or write. Unlike
// PrivateDir it follows a link, because a person may keep the home elsewhere, and a home that cannot be closed (a volume
// of another user in a container) is no error: the record is still written, and HomeOpen has doctor say so.
func Home(dir string) error {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	CloseHome(dir)
	return nil
}

// CloseHome closes a home that is there, as Home does, and makes none.
func CloseHome(dir string) {
	if fi, err := os.Stat(dir); err == nil && fi.IsDir() && runtime.GOOS != "windows" && fi.Mode().Perm()&0o077 != 0 {
		_ = os.Chmod(dir, 0o700)
	}
}

// HomeOpen says how others can reach into the home, "" when they cannot or when there is no home yet. It changes nothing.
// On Windows it says nothing: the mode bits there do not hold the folder's access list.
func HomeOpen(dir string) string {
	fi, err := os.Stat(dir)
	switch {
	case err != nil || runtime.GOOS == "windows":
		return ""
	case foreign(fi):
		return "belongs to another user, who can read and change what is in it"
	case fi.Mode().Perm()&0o022 != 0:
		return fmt.Sprintf("can be written by other users (mode %04o)", fi.Mode().Perm())
	case fi.Mode().Perm()&0o077 != 0:
		return fmt.Sprintf("can be entered by other users (mode %04o)", fi.Mode().Perm())
	}
	return ""
}

// OpenAppend opens path for appending without following a symlink at path: an existing file must be regular and
// still the same file once opened, and a new one is created exclusively (0600). created says it was new.
func OpenAppend(path string) (f *os.File, created bool, err error) {
	fi, err := os.Lstat(path)
	switch {
	case err == nil:
		if !fi.Mode().IsRegular() {
			return nil, false, fmt.Errorf("%s: %w", path, ErrNotRegular)
		}
		f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0)
		if err != nil {
			return nil, false, err
		}
		if st, err := f.Stat(); err != nil || !os.SameFile(fi, st) {
			f.Close()
			return nil, false, fmt.Errorf("%s: %w", path, ErrNotRegular)
		}
		return f, false, nil
	case errors.Is(err, os.ErrNotExist):
		f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_APPEND|os.O_WRONLY, 0o600)
		if errors.Is(err, os.ErrExist) {
			return OpenAppend(path) // created meanwhile by another process: check it as an existing file
		}
		return f, err == nil, err
	default:
		return nil, false, err
	}
}

// Append adds b to path through OpenAppend.
func Append(path string, b []byte) error {
	f, _, err := OpenAppend(path)
	if err != nil {
		return err
	}
	_, werr := f.Write(b)
	if cerr := f.Close(); werr == nil {
		werr = cerr
	}
	return werr
}

// AppendSync is Append, with the data (and a new file's name) on disk before it returns.
func AppendSync(path string, b []byte) error {
	f, created, err := OpenAppend(path)
	if err != nil {
		return err
	}
	_, werr := f.Write(b)
	serr := f.Sync()
	cerr := f.Close()
	switch {
	case werr != nil:
		return werr
	case serr != nil:
		return serr
	case cerr != nil:
		return cerr
	}
	if created {
		SyncDir(filepath.Dir(path))
	}
	return nil
}

// WriteAtomic replaces path with b through a synced temp file beside it, with permission bits perm. A symlink at
// path is replaced, not followed. The temp file is new and randomly named (O_EXCL), so a link planted at a fixed
// name can neither be followed nor truncated; a temp file an earlier crash left behind is removed first.
func WriteAtomic(path string, b []byte, perm os.FileMode) error {
	dir, base := filepath.Split(path)
	if dir == "" {
		dir = "."
	}
	RemoveStaleTemps(dir, base, time.Now())
	f, err := os.CreateTemp(dir, "."+base+".*.tmp")
	if err != nil {
		return err
	}
	tmp := f.Name()
	ok := false
	defer func() {
		if !ok {
			os.Remove(tmp)
		}
	}()
	if err := f.Chmod(perm); err != nil { // exactly perm: CreateTemp gives 0600
		f.Close()
		return err
	}
	_, werr := f.Write(b)
	serr := f.Sync()
	cerr := f.Close()
	switch {
	case werr != nil:
		return werr
	case serr != nil:
		return serr
	case cerr != nil:
		return cerr
	}
	if err := os.Rename(tmp, path); err != nil {
		return err
	}
	ok = true
	SyncDir(dir)
	return nil
}

// RemoveStaleTemps removes, from dir, the temp files a crashed WriteAtomic of base left: exactly
// ".<base>.<digits>.tmp", a regular file (Lstat: a link or a directory is left alone, and no link is followed),
// older than StaleTempAge at now. Best effort.
func RemoveStaleTemps(dir, base string, now time.Time) {
	des, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	prefix := "." + base + "."
	for _, de := range des {
		name := de.Name()
		if !strings.HasPrefix(name, prefix) || !strings.HasSuffix(name, ".tmp") || len(name) <= len(prefix)+len(".tmp") {
			continue
		}
		digits := name[len(prefix) : len(name)-len(".tmp")]
		if strings.Trim(digits, "0123456789") != "" {
			continue
		}
		p := filepath.Join(dir, name)
		if fi, err := os.Lstat(p); err == nil && fi.Mode().IsRegular() && now.Sub(fi.ModTime()) > StaleTempAge {
			os.Remove(p)
		}
	}
}

// SyncDir fsyncs a directory so a created or renamed entry in it survives a stop. Best effort: some systems
// (Windows) cannot sync a directory, and the file's own data is already synced.
func SyncDir(dir string) {
	if d, err := os.Open(dir); err == nil {
		d.Sync()
		d.Close()
	}
}
