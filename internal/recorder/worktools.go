// SPDX-License-Identifier: Apache-2.0

package recorder

// worktools.go — which tool calls make a turn one that is asked for claims (claims.go turnDidWork).
//
//   - Edit, Write, MultiEdit and NotebookEdit always count.
//   - Bash counts unless its whole command plainly cannot change a file (verdict.ReadOnly): ls, cat, grep, git log. The PreToolUse hook judges the command as Claude Code sent it, before any cut, redaction or hashing,
//     and notes a harmless call as seen in <home>/claims-readonly/<session>/<tool_use_id>. PostToolUse judges the
//     command that ran again and marks the note ran only if it is harmless too (a hook may rewrite a command). Only a
//     ran note clears a Bash call, so a note that is missing, could not be written or never got its PostToolUse makes
//     an extra ask, never a missed one.
//   - An MCP tool (mcp__<server>__<tool>) counts by the first word of its tool name that says what it does: a word
//     that changes something (create, update, write, delete, ...) counts; a word that reads (get, list, search,
//     read, ...) or sends a message (send, post, reply, forward) does not. A name with neither does not count.
//   - Config.WorkTools changes the lists (`onedroid claims tools`): a whole tool name, or one word.

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"unicode"

	"github.com/OneDro1d/onedroid-indie/internal/safefile"
	"github.com/OneDro1d/onedroid-indie/internal/verdict"
)

// WorkTools is the developer's change to which MCP tools count as work (claims_work_tools in config.json). Each
// entry is a whole tool name (mcp__server__tool) or one lower-case word of a tool name.
type WorkTools struct {
	Count []string `json:"count,omitempty"`
	Skip  []string `json:"skip,omitempty"`
}

// fileTools always count: they change a file, whatever a list says.
var fileTools = map[string]bool{"Edit": true, "Write": true, "MultiEdit": true, "NotebookEdit": true}

// CountWords are the words of an MCP tool name that make the call work, by default.
// (Word lists, matched against tool names and never run: written as one string each.)
var CountWords = strings.Fields(`create update edit write delete append replace upload set merge publish add remove
	insert move copy rename apply deploy save put patch push commit grant revoke share toggle restore transfer execute run
	change upsert reset transition clone link unlink pause resolve archive approve assign invite mint rotate call
	clear rebase submit`)

// SkipWords are the words that make it not work, by default: reading, and sending a message.
var SkipWords = strings.Fields(`get list search read fetch query find describe show view send post reply forward`)

var (
	reWorkWord = regexp.MustCompile(`^[a-z0-9]{1,64}$`)
	reWorkName = regexp.MustCompile(`^mcp__[A-Za-z0-9_.-]{1,250}__[A-Za-z0-9_.-]{1,250}$`)
	reToolUse  = regexp.MustCompile(`^[A-Za-z0-9_-]{1,128}$`)
)

// ValidWorkToolEntry says whether e can go in a WorkTools list: one lower-case word, or a whole MCP tool name.
func ValidWorkToolEntry(e string) error {
	if reWorkWord.MatchString(e) || reWorkName.MatchString(e) {
		return nil
	}
	return fmt.Errorf("%q is neither one lower-case word (letters and digits) nor a whole MCP tool name (mcp__server__tool)", e)
}

// WorkTool says whether a call of the named tool is work, Bash aside (its command decides: bashIsWork).
func WorkTool(c Config, name string) bool {
	if fileTools[name] {
		return true
	}
	if !strings.HasPrefix(name, "mcp__") {
		return false
	}
	count, skip := toSet(CountWords), toSet(SkipWords)
	if w := c.WorkTools; w != nil {
		for _, e := range w.Count {
			if e == name {
				return true
			}
			count[e], skip[e] = true, false
		}
		for _, e := range w.Skip {
			if e == name {
				return false
			}
			skip[e], count[e] = true, false
		}
	}
	tool := name[strings.LastIndex(name, "__")+2:]
	for _, w := range nameWords(tool) {
		switch {
		case count[w]:
			return true
		case skip[w]:
			return false
		}
	}
	return false
}

func toSet(ws []string) map[string]bool {
	m := make(map[string]bool, len(ws))
	for _, w := range ws {
		m[w] = true
	}
	return m
}

// nameWords splits a tool name into lower-case words at every character that is not a letter or digit and at every
// lower-to-upper case change: slack_update_list_record, trelloWriteCard, engram-prod.
func nameWords(s string) []string {
	var out []string
	var b strings.Builder
	prevLower := false
	flush := func() {
		if b.Len() > 0 {
			out = append(out, b.String())
			b.Reset()
		}
	}
	for _, r := range s {
		switch {
		case !unicode.IsLetter(r) && !unicode.IsDigit(r):
			flush()
			prevLower = false
			continue
		case unicode.IsUpper(r) && prevLower:
			flush()
		}
		b.WriteRune(unicode.ToLower(r))
		prevLower = unicode.IsLower(r) || unicode.IsDigit(r)
	}
	flush()
	return out
}

// readOnlyDir is the folder of one session's harmless Bash notes: a real folder, never a symlink. With create, a
// missing folder is made; without, a missing one is os.ErrNotExist.
func readOnlyDir(s Store, session string, create bool) (string, error) {
	return noteDir(s, "claims-readonly", session, create)
}

// noteDir is <home>/<top>/<session>: a real folder at each level, never a symlink (witnessnote.go uses it too).
func noteDir(s Store, topName, session string, create bool) (string, error) {
	if !ValidSessionID(session) {
		return "", ErrBadSessionID
	}
	if create {
		if err := safefile.Home(s.Dir); err != nil { // the first call of a session may come before anything else is written
			return "", err
		}
	}
	top := filepath.Join(s.Dir, topName)
	for _, d := range []string{top, filepath.Join(top, session)} {
		fi, err := os.Lstat(d)
		switch {
		case errors.Is(err, os.ErrNotExist):
			if !create {
				return "", os.ErrNotExist
			}
			if err := os.Mkdir(d, 0o700); err != nil && !errors.Is(err, os.ErrExist) {
				return "", err
			}
			if fi, err = os.Lstat(d); err != nil {
				return "", err
			}
			if !fi.IsDir() || fi.Mode()&os.ModeSymlink != 0 {
				return "", fmt.Errorf("%s is not a real folder: refused", d)
			}
		case err != nil:
			return "", err
		case fi.Mode()&os.ModeSymlink != 0 || !fi.IsDir():
			return "", fmt.Errorf("%s is not a real folder: refused (the kit never writes a note through a symlink)", d)
		}
	}
	return filepath.Join(top, session), nil
}

// A note goes through two steps: PreToolUse writes noteSeen for a harmless command, and PostToolUse turns it into
// noteRan only when the command that ran is harmless too. Only noteRan clears a call, so a call with no PostToolUse
// (interrupted: the fourth check of #22) counts.
var (
	noteSeen = []byte("seen")
	noteRan  = []byte("ran")
)

// BashCommand is the command of a Bash tool input, read from the exact key "command" only. Go's JSON reading
// ignores key case and keeps the last match ({"command":"rm a.go","Command":"ls"} would read as "ls": the fourth check
// of #22), so an input with any other spelling of the key is unreadable, and unreadable is never harmless.
func BashCommand(toolInput []byte) (string, bool) {
	var m map[string]json.RawMessage
	if json.Unmarshal(toolInput, &m) != nil {
		return "", false
	}
	for k := range m {
		if k != "command" && strings.EqualFold(k, "command") {
			return "", false
		}
	}
	var cmd string
	if raw, ok := m["command"]; !ok || json.Unmarshal(raw, &cmd) != nil {
		return "", false
	}
	return cmd, true
}

// noteBash runs in the PreToolUse hook: a Bash call whose whole command plainly cannot change anything is noted as
// seen. Every other call is left unnoted, and counts.
func noteBash(s Store, session, toolUseID string, toolInput []byte) {
	command, ok := BashCommand(toolInput)
	if !ok || !verdict.ReadOnly(command) || !reToolUse.MatchString(toolUseID) || !ValidSessionID(session) {
		return
	}
	d, err := readOnlyDir(s, session, true)
	if err != nil {
		s.logError("claims read-only note for session "+session, err)
		return
	}
	if err := writeAtomic(filepath.Join(d, toolUseID), noteSeen); err != nil {
		s.logError("claims read-only note for session "+session, err)
	}
}

// forgetBash runs in the PostToolUse hooks: the command that ran is judged again. A seen note becomes ran when it is
// harmless too; otherwise (another PreToolUse hook may have rewritten it: the third check of #22, or it cannot be
// read) the note is removed and the call counts.
func forgetBash(s Store, session, toolUseID string, toolInput []byte) {
	if !reToolUse.MatchString(toolUseID) {
		return
	}
	d, err := readOnlyDir(s, session, false)
	if err != nil {
		return
	}
	p := filepath.Join(d, toolUseID)
	if command, ok := BashCommand(toolInput); ok && verdict.ReadOnly(command) {
		if b, err := os.ReadFile(p); err == nil && string(b) == string(noteSeen) {
			if err := writeAtomic(p, noteRan); err != nil {
				s.logError("claims read-only note for session "+session, err)
			}
		}
		return
	}
	if err := os.Remove(p); err != nil && !errors.Is(err, os.ErrNotExist) {
		s.logError("claims read-only note for session "+session, err)
	}
}

// bashIsWork says whether a recorded Bash call counts: true unless its note says the command that ran was harmless.
func bashIsWork(s Store, session, toolUseID string) bool {
	if !reToolUse.MatchString(toolUseID) {
		return true
	}
	d, err := readOnlyDir(s, session, false)
	if err != nil {
		if !errors.Is(err, os.ErrNotExist) && !errors.Is(err, ErrBadSessionID) {
			s.logError("claims read-only notes for session "+session, err)
		}
		return true
	}
	p := filepath.Join(d, toolUseID)
	fi, err := os.Lstat(p)
	if err != nil || !fi.Mode().IsRegular() {
		return true
	}
	b, err := os.ReadFile(p)
	return err != nil || string(b) != string(noteRan)
}

// dropBashNotes runs at SessionEnd: the session's notes are no longer needed.
func dropBashNotes(s Store, session string) {
	d, err := readOnlyDir(s, session, false)
	if err != nil {
		return
	}
	if err := os.RemoveAll(d); err != nil {
		s.logError("claims read-only notes for session "+session, err)
	}
}
