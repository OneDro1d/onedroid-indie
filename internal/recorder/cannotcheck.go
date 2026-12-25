// SPDX-License-Identifier: Apache-2.0

package recorder

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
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
	return nil
}
