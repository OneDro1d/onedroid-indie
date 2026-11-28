// SPDX-License-Identifier: Apache-2.0

package recorder

// claimsask.go — the claims ask for one session. The machine-wide ask (Config.ClaimsAsk) is off
// by default; a session turns the ask on for itself with `onedroid claims ask on --session`, as a mission
// skill can at its start. The choice is an empty file named after the session id under <home>/claims-ask/, so it
// survives a re-init (init never touches the folder) and touches no other session.

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
)

// reSessionID is what a Claude Code session id looks like (a UUID today): letters, digits and dashes, nothing that
// walks a path.
var reSessionID = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9-]{7,127}$`)

// ErrBadSessionID: not a session id.
var ErrBadSessionID = errors.New("not a session id (8 to 128 letters, digits and dashes)")

// ValidSessionID reports whether id can name a session.
func ValidSessionID(id string) bool { return reSessionID.MatchString(id) }

// askDir is the claims-ask folder: a real folder of the kit's home, never a symlink.
// With create, a missing folder is made; without, a missing one is os.ErrNotExist.
func askDir(s Store, create bool) (string, error) {
	d := filepath.Join(s.Dir, "claims-ask")
	fi, err := os.Lstat(d)
	switch {
	case errors.Is(err, os.ErrNotExist):
		if !create {
			return d, os.ErrNotExist
		}
		return d, os.MkdirAll(d, 0o700)
	case err != nil:
		return "", err
	case fi.Mode()&os.ModeSymlink != 0:
		return "", fmt.Errorf("%s is a symlink: refused (the kit never reads or writes a session's ask through one)", d)
	case !fi.IsDir():
		return "", fmt.Errorf("%s is not a folder", d)
	}
	return d, nil
}

// SetSessionAsk turns the ask on or off for one session. The session's file is a regular file; anything else with its
// name (a folder, a symlink) is refused, never replaced.
func SetSessionAsk(s Store, id string, on bool) error {
	if !ValidSessionID(id) {
		return ErrBadSessionID
	}
	d, err := askDir(s, on)
	if !on && errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	p := filepath.Join(d, id)
	fi, err := os.Lstat(p)
	switch {
	case err == nil && !fi.Mode().IsRegular():
		return fmt.Errorf("%s is not a regular file: refused", p)
	case err == nil && on:
		return nil // already on
	case err == nil:
		return os.Remove(p)
	case !errors.Is(err, os.ErrNotExist):
		return err
	case !on:
		return nil // already off
	}
	return writeAtomic(p, nil)
}

// SessionAskState reports whether the session turned the ask on for itself: its regular file in a real claims-ask
// folder. An error is a folder or file that could not be read, or an entry with the session's name that is
// not a regular file: the caller says so.
func SessionAskState(s Store, id string) (bool, error) {
	if !ValidSessionID(id) {
		return false, nil
	}
	d, err := askDir(s, false)
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	p := filepath.Join(d, id)
	fi, err := os.Lstat(p)
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if !fi.Mode().IsRegular() {
		// Said like an unreadable folder, never a plain off.
		return false, fmt.Errorf("%s is not a regular file, so it does not count", p)
	}
	return true, nil
}

// SessionAsk is SessionAskState for the Stop hook: an error counts as off and is written to errors.log, never silent.
func SessionAsk(s Store, id string) bool {
	on, err := SessionAskState(s, id)
	if err != nil {
		s.logError("claims ask for session "+id, err)
	}
	return on
}
