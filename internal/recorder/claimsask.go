// SPDX-License-Identifier: Apache-2.0

package recorder

// claimsask.go — the claims ask for one session, over the machine-wide one (Config.ClaimsAsk): `onedroid claims ask
// on --session`, as a mission skill can at its start, or `off --session`. The choice is a file named after the session id
// under <home>/claims-ask/ (empty for on, as it always was; "off" for off), so it survives a re-init (init never touches
// the folder) and touches no other session.

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/OneDro1d/onedroid-indie/internal/safefile"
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
	if create { // who can write in the home can put another folder in this one's place
		if err := safefile.Home(s.Dir); err != nil {
			return "", err
		}
	}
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
	d, err := askDir(s, true)
	if err != nil {
		return err
	}
	p := filepath.Join(d, id)
	fi, err := os.Lstat(p)
	switch {
	case err == nil && !fi.Mode().IsRegular():
		return fmt.Errorf("%s is not a regular file: refused", p)
	case err != nil && !errors.Is(err, os.ErrNotExist):
		return err
	}
	if err := LogChange(s, id, "claims ask of session "+id+": "+map[bool]string{true: "on", false: "off"}[on], !on); err != nil {
		return err
	}
	if on {
		return writeAtomic(p, nil)
	}
	return writeAtomic(p, []byte(askOffWord+"\n"))
}

// askOffWord is what the file of a session that turned the ask off holds.
const askOffWord = "off"

// SessionAskState is the session's own choice: on, or off, and whether it made one (its regular file in a real claims-ask
// folder). An error is a folder or file that could not be read, or an entry with the session's name that is
// not a regular file: the caller says so.
func SessionAskState(s Store, id string) (on, chosen bool, err error) {
	if !ValidSessionID(id) {
		return false, false, nil
	}
	d, err := askDir(s, false)
	if errors.Is(err, os.ErrNotExist) {
		return false, false, nil
	}
	if err != nil {
		return false, false, err
	}
	p := filepath.Join(d, id)
	fi, err := os.Lstat(p)
	if errors.Is(err, os.ErrNotExist) {
		return false, false, nil
	}
	if err != nil {
		return false, false, err
	}
	if !fi.Mode().IsRegular() {
		// Said like an unreadable folder, never a plain off.
		return false, false, fmt.Errorf("%s is not a regular file, so it does not count", p)
	}
	if fi.Size() == 0 {
		return true, true, nil
	}
	if fi.Size() > 16 {
		return false, false, fmt.Errorf("%s holds neither nothing (on) nor %q, so it does not count", p, askOffWord)
	}
	b, err := os.ReadFile(p)
	if err != nil {
		return false, false, err
	}
	if strings.TrimSpace(string(b)) != askOffWord {
		return false, false, fmt.Errorf("%s holds neither nothing (on) nor %q, so it does not count", p, askOffWord)
	}
	return false, true, nil
}

// sessionAsk is SessionAskState for the hooks: an error is no choice (the home's setting holds) and is written to
// errors.log, never silent.
func sessionAsk(s Store, id string) (on, chosen bool) {
	on, chosen, err := SessionAskState(s, id)
	if err != nil {
		s.logError("claims ask for session "+id, err)
	}
	return on, chosen
}

// SessionAsk says whether the session turned the ask on for itself.
func SessionAsk(s Store, id string) bool {
	on, _ := sessionAsk(s, id)
	return on
}
