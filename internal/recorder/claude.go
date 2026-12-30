// SPDX-License-Identifier: Apache-2.0

package recorder

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"runtime"
	"slices"
	"sort"
	"strings"
	"time"
)

// ClaudeSettingsPath is the user's Claude Code settings file: $CLAUDE_CONFIG_DIR/settings.json,
// else ~/.claude/settings.json.
func ClaudeSettingsPath() string {
	if d := os.Getenv("CLAUDE_CONFIG_DIR"); d != "" {
		return filepath.Join(d, "settings.json")
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".claude", "settings.json")
}

// hookCommand is what a Claude Code hook runs for event. The "hook claude" words mark it as the
// kit's: uninstall removes a command only when it matches reOurs, whatever the binary's path.
func hookCommand(binary, event string) string { return hookCommandOn(runtime.GOOS, binary, event) }

// rePlainWindows is a path that Git Bash and PowerShell both run with no quotes round it.
var rePlainWindows = regexp.MustCompile(`^[A-Za-z0-9_./:~-]+$`)

// hookCommandOn is hookCommand on the system goos. On Windows, Claude Code runs the command in Git Bash, or in PowerShell
// when Git Bash is not there. Git Bash takes the \ of an unquoted C:\x\onedroid.exe away, so the hook never ran: the
// path is written with / (no Windows file name holds a \), and bare when it can be, for PowerShell reads a quoted path
// as text, not as a program. A path that needs quotes runs in Git Bash only.
func hookCommandOn(goos, binary, event string) string {
	return shellPath(goos, binary) + " hook claude " + event
}

func shellPath(goos, path string) string {
	b := path
	if goos == "windows" {
		b = strings.ReplaceAll(b, `\`, "/")
	}
	if goos != "windows" || !rePlainWindows.MatchString(b) {
		// Single-quoted for the POSIX shell Claude Code runs the command in: inside '...' nothing
		// is expanded, and a ' in the path is written '\'' (close, escaped quote, reopen).
		b = `'` + strings.ReplaceAll(b, `'`, `'\''`) + `'`
	}
	return b
}

// command is the kit's hook command for event, with this store's folder in it (projectenv.go).
func (s Store) command(binary, event string) string {
	dir := s.Dir
	if abs, err := filepath.Abs(dir); err == nil {
		dir = abs
	}
	return hookCommand(binary, event) + homeFlag + shellPath(runtime.GOOS, dir)
}

// unquoteBinary undoes hookCommand's quoting of the program word (the single-quoted form, or the
// double-quoted one earlier versions wrote on Windows).
func unquoteBinary(b string) string {
	switch {
	case len(b) >= 2 && b[0] == '\'' && b[len(b)-1] == '\'':
		return strings.ReplaceAll(b[1:len(b)-1], `'\''`, `'`)
	case len(b) >= 2 && b[0] == '"' && b[len(b)-1] == '"':
		return strings.ReplaceAll(b[1:len(b)-1], `\"`, `"`)
	}
	return b
}

// reOurs knows the kit's hooks by their shape, whatever the binary is called (onedroid, valor before the rename, or a copy
// under any other name): a program, then ` hook claude <one of ClaudeEvents>`, and nothing after it but the record's folder
// (homeFlag; none in a command written before 0.6.41). No other tool's
// hook has that subcommand, and matching the shape lets a renamed copy find, replace and remove its own hooks.
var reOurs = regexp.MustCompile(`^(?:"[^"]+"|'(?:[^']|'\\'')*'|\S+) hook claude (?:` + strings.Join(ClaudeEvents, "|") + `)(?:` + homeFlag + `(?:'(?:[^']|'\\'')*'|[^\s']+))?$`)

// retarget points the kit's hooks in groups at want (the current binary's command), in place. It
// answers whether anything changed: hooks installed by another binary (an old `valor`, a moved
// install) would otherwise keep running that binary.
func retarget(groups []any, want string, refuses bool) bool {
	changed := false
	for _, g := range groups {
		gm, _ := g.(map[string]any)
		hs, _ := gm["hooks"].([]any)
		for _, h := range hs {
			if !isOurs(h) {
				continue
			}
			hm := h.(map[string]any)
			if c, _ := hm["command"].(string); c != want {
				hm["command"] = want
				changed = true
			}
			if refuses && hm["onFailure"] != "block" { // taken out, or installed before Claude Code knew it
				hm["onFailure"] = "block"
				changed = true
			}
		}
	}
	return changed
}

// installState is what `onedroid init --claude` remembers so uninstall can undo exactly it.
type installState struct {
	Settings      string    `json:"settings"`
	Backup        string    `json:"backup,omitempty"` // the file as it was before the first install
	CreatedFile   bool      `json:"created_file"`     // there was no settings file before
	InstalledAt   time.Time `json:"installed_at"`
	BinaryAtStart string    `json:"binary"`
}

// decodeSettings parses a settings document keeping numbers as their exact text (json.Number), so a
// 20-digit integer or a long float is written back as it was read, not rounded through float64.
func decodeSettings(raw []byte, doc *map[string]any) error {
	d := json.NewDecoder(bytes.NewReader(raw))
	d.UseNumber()
	if err := d.Decode(doc); err != nil {
		return err
	}
	if _, err := d.Token(); err != io.EOF {
		return errors.New("unexpected data after the top-level value")
	}
	return nil
}

// SettingsBackupPath is where InstallClaude, called with now, keeps its copy of the settings file.
// It exists after the call only when that call made the copy (an earlier run's copy has an earlier name).
func SettingsBackupPath(s Store, now time.Time) string {
	return filepath.Join(s.Dir, "claude-settings.backup-"+now.UTC().Format("20060102T150405Z")+".json")
}

func statePath(s Store) string { return filepath.Join(s.Dir, "claude-install.json") }

// toolEvents take a matcher: "*" means every tool.
var toolEvents = map[string]bool{"PreToolUse": true, "PostToolUse": true, "PostToolUseFailure": true, "PermissionDenied": true}

// failClosed are the hooks that can refuse (a registered key, every credential with block --all,
// a paused session). They are installed with onFailure "block" (Claude Code 2.1.295 and later):
// if the hook cannot run, Claude Code refuses rather than lets the call through, so a pause holds.
// The other hooks only record and fail open.
var failClosed = map[string]bool{"PreToolUse": true, "UserPromptSubmit": true}

// InstallClaude merges the kit's hooks into the Claude Code settings file. The user's own settings
// and hooks are kept; the file is backed up first; running it again adds nothing. It returns the
// events it added.
func InstallClaude(s Store, settings, binary string, now time.Time) ([]string, error) {
	raw, err := os.ReadFile(settings)
	created := errors.Is(err, os.ErrNotExist)
	if err != nil && !created {
		return nil, err
	}
	doc := map[string]any{}
	if !created && len(bytes.TrimSpace(raw)) > 0 {
		if err := decodeSettings(raw, &doc); err != nil {
			return nil, fmt.Errorf("%s is not valid JSON, so it was left alone: %w", settings, err)
		}
	}
	if err := s.ensure(); err != nil {
		return nil, err
	}
	st := installState{}
	if b, err := os.ReadFile(statePath(s)); err == nil {
		json.Unmarshal(b, &st)
	}
	if st.Settings != settings { // first install for this settings file: back it up
		st = installState{Settings: settings, CreatedFile: created, InstalledAt: now.UTC(), BinaryAtStart: binary}
		if !created {
			st.Backup = SettingsBackupPath(s, now)
			if err := writeAtomic(st.Backup, raw); err != nil { // fsynced: uninstall restores from it
				return nil, err
			}
		}
	}

	hooks, _ := doc["hooks"].(map[string]any)
	if hooks == nil {
		hooks = map[string]any{}
	}
	var added []string
	for _, ev := range ClaudeEvents {
		groups, _ := hooks[ev].([]any)
		if hasOurs(groups) {
			if retarget(groups, s.command(binary, ev), failClosed[ev]) {
				added = append(added, ev) // moved to this binary, given its folder, or made to refuse again
			}
			continue
		}
		cmd := map[string]any{"type": "command", "command": s.command(binary, ev)}
		if failClosed[ev] {
			cmd["onFailure"] = "block"
		}
		g := map[string]any{"hooks": []any{cmd}}
		if toolEvents[ev] {
			g["matcher"] = "*"
		}
		hooks[ev] = append(groups, g)
		added = append(added, ev)
	}
	if len(added) == 0 {
		return nil, writeState(s, st)
	}
	doc["hooks"] = hooks
	out, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(filepath.Dir(settings), 0o700); err != nil {
		return nil, err
	}
	if err := writeThroughLink(settings, append(out, '\n')); err != nil {
		return nil, err
	}
	return added, writeState(s, st)
}

func writeState(s Store, st installState) error {
	b, _ := json.MarshalIndent(st, "", "  ")
	return writeAtomic(statePath(s), append(b, '\n'))
}

// HooksIn says whether a hook of the kit is in this settings file. One that cannot be read has none.
func HooksIn(settings string) bool {
	raw, err := os.ReadFile(settings)
	doc := map[string]any{}
	if err != nil || decodeSettings(raw, &doc) != nil {
		return false
	}
	hooks, _ := doc["hooks"].(map[string]any)
	return slices.ContainsFunc(ClaudeEvents, func(ev string) bool {
		groups, _ := hooks[ev].([]any)
		return hasOurs(groups)
	})
}

func isOurs(h any) bool {
	m, _ := h.(map[string]any)
	c, _ := m["command"].(string)
	return reOurs.MatchString(c)
}

func hasOurs(groups []any) bool {
	for _, g := range groups {
		gm, _ := g.(map[string]any)
		hs, _ := gm["hooks"].([]any)
		for _, h := range hs {
			if isOurs(h) {
				return true
			}
		}
	}
	return false
}

// UninstallClaude removes exactly the hook entries the kit added and returns what it removed
// (event: command). When nothing else in the file changed since the install, the file is put back
// byte for byte from the backup (or removed, if the install created it).
func UninstallClaude(s Store, settings string) ([]string, error) {
	raw, err := os.ReadFile(settings)
	if errors.Is(err, os.ErrNotExist) {
		os.Remove(statePath(s))
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	doc := map[string]any{}
	if len(bytes.TrimSpace(raw)) > 0 {
		if err := decodeSettings(raw, &doc); err != nil {
			return nil, fmt.Errorf("%s is not valid JSON, so it was left alone: %w", settings, err)
		}
	}
	var removed []string
	if hooks, ok := doc["hooks"].(map[string]any); ok {
		for ev, v := range hooks {
			groups, _ := v.([]any)
			var keep []any
			for _, g := range groups {
				gm, _ := g.(map[string]any)
				hs, _ := gm["hooks"].([]any)
				var kept []any
				for _, h := range hs {
					if isOurs(h) {
						c, _ := h.(map[string]any)["command"].(string)
						removed = append(removed, ev+": "+c)
						continue
					}
					kept = append(kept, h)
				}
				if len(kept) == 0 && len(hs) > 0 {
					continue // the group held only the kit's hook
				}
				if len(kept) != len(hs) {
					gm["hooks"] = kept
				}
				keep = append(keep, g)
			}
			if len(keep) == 0 {
				delete(hooks, ev)
			} else {
				hooks[ev] = keep
			}
		}
		if len(hooks) == 0 {
			delete(doc, "hooks")
		}
	}
	st := installState{}
	if b, err := os.ReadFile(statePath(s)); err == nil {
		json.Unmarshal(b, &st)
	}
	if len(removed) == 0 {
		os.Remove(statePath(s))
		return nil, nil
	}
	if _, err := os.Stat(s.Dir); err == nil { // a log that cannot be written does not keep a person's hooks in
		if err := LogChange(s, "", fmt.Sprintf("%d hook(s) taken out of %s", len(removed), settings), true); err != nil {
			s.logError("uninstall", err)
		}
	}
	// Put the original back when the rest of the file is exactly as it was.
	if st.Settings == settings {
		if st.CreatedFile && len(doc) == 0 {
			os.Remove(statePath(s))
			sort.Strings(removed)
			return removed, os.Remove(settings)
		}
		if st.Backup != "" {
			if orig, err := os.ReadFile(st.Backup); err == nil {
				before := map[string]any{}
				if decodeSettings(orig, &before) == nil && reflect.DeepEqual(before, doc) {
					if err := writeThroughLink(settings, orig); err != nil {
						return nil, err
					}
					os.Remove(statePath(s))
					sort.Strings(removed)
					return removed, nil
				}
			}
		}
	}
	out, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		return nil, err
	}
	if err := writeThroughLink(settings, append(out, '\n')); err != nil {
		return nil, err
	}
	os.Remove(statePath(s))
	sort.Strings(removed)
	return removed, nil
}
