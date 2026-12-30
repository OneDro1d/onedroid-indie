// SPDX-License-Identifier: Apache-2.0

package recorder

// remotesession.go — B14, one session's own claim witness setting. `onedroid claims remote show|fix|releases --session`
// and `off --session` write it; `default --session` removes it. It is a JSON file named after the session id under
// <home>/claims-remote/sessions/, so it touches no other session and survives a re-init (init never touches the folder).
// The key stays the home's (claims-remote/key).

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/OneDro1d/onedroid-indie/internal/safefile"
)

// SessionRemote is one session's own setting.
type SessionRemote struct {
	Mode    string   `json:"mode"`              // show, fix, releases or off
	Only    []string `json:"only,omitempty"`    // releases: the kinds it checks ("release", "pull request", "deploy", "document"); empty is all four
	Consent string   `json:"consent,omitempty"` // when (RFC 3339) the session's consent was given; empty for off
}

// remoteSessionDir is <home>/claims-remote/sessions: real folders of the kit's home, never a symlink. With create, missing
// folders are made; without, a missing one is os.ErrNotExist.
func remoteSessionDir(s Store, create bool) (string, error) {
	d := s.Dir
	if create {
		if err := safefile.Home(d); err != nil {
			return "", err
		}
	}
	for _, part := range []string{"claims-remote", "sessions"} {
		d = filepath.Join(d, part)
		fi, err := os.Lstat(d)
		switch {
		case errors.Is(err, os.ErrNotExist):
			if !create {
				return d, os.ErrNotExist
			}
			if err := os.Mkdir(d, 0o700); err != nil && !errors.Is(err, os.ErrExist) {
				return "", err
			}
		case err != nil:
			return "", err
		case fi.Mode()&os.ModeSymlink != 0:
			return "", fmt.Errorf("%s is a symlink: refused (the kit never reads or writes a session's setting through one)", d)
		case !fi.IsDir():
			return "", fmt.Errorf("%s is not a folder", d)
		}
	}
	return d, nil
}

// SetSessionRemote writes one session's setting, or, with nil, removes it (the home's setting applies again). The
// session's file is a regular file; anything else with its name (a folder, a symlink) is refused, never replaced.
func SetSessionRemote(s Store, id string, r *SessionRemote) error {
	return SetSessionRemoteIf(s, id, r, nil)
}

// SetSessionRemoteIf is SetSessionRemote, unless agreed, which gets the home's settings, has an objection (SaveConfigIf): the
// session's claims go to the home's address.
func SetSessionRemoteIf(s Store, id string, r *SessionRemote, agreed func(Config) error) error {
	if !ValidSessionID(id) {
		return ErrBadSessionID
	}
	unlock, err := s.lockSettings()
	if err != nil {
		return err
	}
	defer unlock()
	if agreed != nil {
		if err := agreed(LoadConfig(s)); err != nil {
			return err
		}
	}
	d, err := remoteSessionDir(s, r != nil)
	if r == nil && errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	p := filepath.Join(d, id+".json")
	home := LoadConfig(s).witness()
	was, is := home, home
	if own, err := SessionRemoteState(s, id); err == nil && own != nil {
		was = witness{own.Mode, own.Only}
	}
	if r != nil {
		is = witness{r.Mode, r.Only}
	}
	fi, err := os.Lstat(p)
	switch {
	case err == nil && !fi.Mode().IsRegular():
		return fmt.Errorf("%s is not a regular file: refused", p)
	case err != nil && !errors.Is(err, os.ErrNotExist):
		return err
	case r == nil && err == nil:
		if err := LogChange(s, id, "claim witness check of session "+id+": the home's setting again", is.lessThan(was)); err != nil {
			return err
		}
		return os.Remove(p)
	case r == nil:
		return nil // none to remove
	}
	b, err := json.Marshal(r)
	if err != nil {
		return err
	}
	if err := LogChange(s, id, "claim witness check of session "+id+": "+r.Mode, r.Mode == "off" || is.lessThan(was)); err != nil {
		return err
	}
	return writeAtomic(p, append(b, '\n'))
}

// SessionRemoteState is the session's own setting, or nil when it has none. An error is a folder or file that could not
// be read or parsed, or an entry with the session's name that is not a regular file: the caller says so.
func SessionRemoteState(s Store, id string) (*SessionRemote, error) {
	if !ValidSessionID(id) {
		return nil, nil
	}
	d, err := remoteSessionDir(s, false)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	p := filepath.Join(d, id+".json")
	fi, err := os.Lstat(p)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if !fi.Mode().IsRegular() || fi.Size() > 4096 {
		return nil, fmt.Errorf("%s is not a regular file of at most 4 KB, so it does not count", p)
	}
	b, err := os.ReadFile(p)
	if err != nil {
		return nil, err
	}
	var r SessionRemote
	if err := json.Unmarshal(b, &r); err != nil {
		return nil, fmt.Errorf("%s: %w", p, err)
	}
	return &r, nil
}

// SessionRemoteAtStop is SessionRemoteState for the Stop hook. A setting that cannot be read counts as off for that
// session (nothing is sent on a setting nobody can read) and is written to errors.log, never silent.
func SessionRemoteAtStop(s Store, id string) *SessionRemote {
	r, err := SessionRemoteState(s, id)
	if err != nil {
		s.logError("claims remote for session "+id, err)
		return &SessionRemote{Mode: "off"}
	}
	return r
}
