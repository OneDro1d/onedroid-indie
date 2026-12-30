// SPDX-License-Identifier: Apache-2.0

package recorder

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
)

// cannotcheck.go: the prompt hook and the tool-call hook refuse when they cannot do their check. To Claude Code a hook
// that prints nothing allows, so every way out of these two hooks without a decision must print a refusal.

// CannotCheck is the refusal of a prompt or tool call that could not be checked; nil for a hook that never refuses.
// why ends the sentence "it could not be checked, because ...", and says what a person can do.
func CannotCheck(event, why string) []byte {
	what := "This prompt was not sent"
	if event == "PreToolUse" {
		what = "This tool call was refused"
	}
	return refusal(event, "onedroid: "+what+": it could not be checked, because "+why)
}

const (
	whyInput   = "what Claude Code handed to the hook could not be read. Try again; if it stays so, run `onedroid doctor` in a terminal."
	whyLarge   = "what Claude Code handed to the hook is too large. Send it in smaller parts."
	whyCrashed = "the check crashed. Run `onedroid doctor` in a terminal, and please report it."
)

// closedFolder: a folder of the store is there and cannot be looked into, so nothing is known of its files.
type closedFolder struct {
	dir string
	err error
}

func (e closedFolder) Error() string {
	return "the folder " + e.dir + " cannot be read (" + errClass(e.err) + ")"
}

// closed is why the store's folder, or the one that holds path, cannot be looked into; nil when it can or is not there.
func (s Store) closed(path string) error {
	for _, p := range []string{configPath(s), path} {
		dir := filepath.Dir(p)
		if _, err := os.Lstat(dir); errors.Is(err, os.ErrNotExist) {
			return nil // a new install
		}
		fi, err := os.Stat(dir)
		if err == nil && !fi.IsDir() {
			err = errors.New("not a folder")
		}
		if err == nil {
			if _, err = os.Lstat(p); errors.Is(err, os.ErrNotExist) {
				err = nil
			}
		}
		if err != nil {
			return closedFolder{dir, err}
		}
	}
	return nil
}

func whyFolder(err error) string {
	return err.Error() + ". In a terminal, make it a folder your user can open again, or move it away (what it holds is not used then)."
}

// whyNoPause: it is not known whether the session is paused.
func whyNoPause(err error) string {
	var r closedRecord
	if errors.As(err, &r) {
		return err.Error() + ", so it is not known whether a person paused this session. In a terminal, make it a file your user can read again."
	}
	return whyFolder(err)
}

// whyKeys: the registered keys, or one of them, cannot be looked for.
func whyKeys(s Store, err error) string {
	var d damagedKey
	if errors.As(err, &d) {
		return fmt.Sprintf("the entry %s in keys.json in %s is damaged, so that registered key would not be recognised. In a terminal, remove it (`onedroid keys remove <label>`) and add the key again, or move keys.json away and add your keys again.", d.label, s.Dir)
	}
	return whyFile(s, "keys.json")
}

// whyFile: a file of the store is there and cannot be used.
func whyFile(s Store, name string) string {
	return fmt.Sprintf("%s in %s cannot be read. In a terminal, repair it or move it away (its settings are lost then).", name, s.Dir)
}

// crashed is what is logged of a crash: the kind of a runtime error, never a value, which can hold what was checked.
func crashed(r any) error {
	var re runtime.Error
	if err, ok := r.(error); ok && errors.As(err, &re) {
		return fmt.Errorf("the hook crashed: %T", re)
	}
	return errors.New("the hook crashed")
}

// brokenConfig is why config.json, which is there, cannot be used. LoadConfig reads such a file as the default, which is
// right for showing a setting and wrong for a guard: `onedroid block --all on` would end without a word.
func brokenConfig(s Store) error {
	b, err := os.ReadFile(configPath(s))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	var c Config
	if err := json.Unmarshal(b, &c); err != nil {
		return fmt.Errorf("config.json is not valid: %w", err)
	}
	if string(bytes.TrimSpace(b)) == "null" {
		return errors.New("config.json holds nothing")
	}
	return nil
}
