// SPDX-License-Identifier: Apache-2.0

package recorder

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/OneDro1d/onedroid-indie/internal/shellcmd"
	"github.com/OneDro1d/onedroid-indie/internal/verdict"
	"github.com/OneDro1d/onedroid-indie/record"
)

// onlyaperson.go: what only a person may do to the guard. A pause that the record holds and no later entry lifts stays in
// force when its file is gone, and a tool call that plainly lifts a pause, takes the guard's settings back or changes the
// kit's own folder is refused. It stops the direct way, not a hidden one: a script, or a program the agent writes, runs
// as the person's own user and can do what that user can.

// heldInRecord is the pause that the session's record holds and no later entry lifts; nil when there is none.
func heldInRecord(s Store, session string) (*pauseState, error) {
	path := filepath.Join(s.sessions(), fileKey(session)+".jsonl")
	b, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, closedRecord{path, err}
	}
	// The last pause or resume entry decides. A summary that quotes these words has its quotes escaped.
	for end := len(b); end > 0; {
		i := max(bytes.LastIndex(b[:end], []byte(`"kind":"`+string(record.KindPause)+`"`)), bytes.LastIndex(b[:end], []byte(`"kind":"`+string(record.KindResume)+`"`)))
		if i < 0 {
			return nil, nil
		}
		start := bytes.LastIndexByte(b[:i], '\n') + 1
		line := b[start:]
		if n := bytes.IndexByte(line, '\n'); n >= 0 {
			line = line[:n]
		}
		var e record.Entry
		if json.Unmarshal(line, &e) == nil {
			switch e.Kind {
			case record.KindPause:
				_, reason, _ := strings.Cut(e.Summary, " reason=")
				return &pauseState{PausedAt: e.TSAgent, PausedBy: "person", Reason: reason}, nil
			case record.KindResume:
				return nil, nil
			}
		}
		end = start
	}
	return nil, nil
}

// closedRecord: a session's record is there and cannot be read, so it is not known whether the session is paused.
type closedRecord struct {
	path string
	err  error
}

func (e closedRecord) Error() string {
	return "the session's record " + e.path + " cannot be read (" + errClass(e.err) + ")"
}

// onlyAPerson is what a tool call would do that only a person may, as the end of "this call would ..."; "" for any other.
func onlyAPerson(s Store, tool, cwd string, input []byte) string {
	const own = "OneDroid's own folder"
	home, _ := os.UserHomeDir()
	switch {
	case fileTools[tool]:
		var in struct {
			File     string `json:"file_path"`
			Notebook string `json:"notebook_path"`
		}
		if json.Unmarshal(input, &in) != nil {
			return ""
		}
		for _, p := range []string{in.File, in.Notebook} {
			if p != "" && insideStore(s, cwd, p) {
				return "change a file in " + own
			}
		}
	case tool == "Bash" || tool == "Monitor": // both run "command" in a shell
		command, ok := BashCommand(input)
		if !ok {
			return ""
		}
		if what := guardCommand(s, command); what != "" {
			return what
		}
		if _, whole := shellcmd.Given(command); !whole {
			return "run a line that is nested too deep, or is too long, for OneDroid to read"
		}
		for _, dir := range storeNames(s) {
			if by := verdict.ChangesIn(command, cwd, home, dir, "VALOR_HOME", func() []string { return filesOf(s) }); by != "" {
				return "change " + own + " (" + by + ")"
			}
		}
	}
	return ""
}

// filesOf are names of files in the store, one of each kind of a session's.
func filesOf(s Store) []string {
	names := []string{"keys.json", "config.json", "a.jsonl", "a.paused", "a.sigs", "a.seq"}
	entries, _ := os.ReadDir(s.Dir)
	for _, e := range entries {
		names = append(names, e.Name())
	}
	return names
}

// storeNames are the store's folder as it is named and, when a link leads to it, as it is.
func storeNames(s Store) []string {
	names := []string{filepath.Clean(s.Dir)}
	if real, err := filepath.EvalSymlinks(s.Dir); err == nil && real != names[0] {
		names = append(names, real)
	}
	return names
}

func insideStore(s Store, cwd, p string) bool {
	if !filepath.IsAbs(p) {
		p = filepath.Join(cwd, p)
	}
	paths := []string{filepath.Clean(p)}
	if real, err := filepath.EvalSymlinks(filepath.Dir(p)); err == nil {
		paths = append(paths, filepath.Join(real, filepath.Base(p)))
	}
	for _, dir := range storeNames(s) {
		for _, p := range paths {
			if rel, err := filepath.Rel(shellcmd.FileName(dir), shellcmd.FileName(p)); err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
				return true
			}
		}
	}
	return false
}

// isStore: p names the store's folder itself, also through a link.
func isStore(s Store, p string) bool {
	real, err := filepath.EvalSymlinks(p)
	return slices.ContainsFunc(storeNames(s), func(dir string) bool {
		dir = shellcmd.FileName(dir)
		return dir == shellcmd.FileName(filepath.Clean(p)) || err == nil && dir == shellcmd.FileName(real)
	})
}

// reKit is the file name of the kit's program: also the earlier name, and one with its version in it.
var reKit = regexp.MustCompile(`^(?:onedroid|valor)(?:[-_]?v?[0-9][0-9A-Za-z._-]*)?(?:\.exe)?$`)

// guardCommand is what a kit command in the line takes from the guard of this store.
func guardCommand(s Store, command string) string {
	cmds, _ := shellcmd.Given(command)
	xargs := slices.ContainsFunc(cmds, addsWords)
	for _, cmd := range cmds {
		words := cmd.Words
		if len(words) == 0 || !reKit.MatchString(filepath.Base(words[0])) {
			continue
		}
		if xargs { // whatever record the command names: the word may be uninstall
			if what := addedCommand(cmds, words); what != "" {
				return "run a command of OneDroid whose own words are not in the line (`onedroid " + what + "` may be one)"
			}
		}
		if len(words) < 2 {
			continue
		}
		if len(words) > 2 && (words[2] == "-h" || words[2] == "--help") {
			continue
		}
		args := strings.Join(words[1:], " ")
		claude := words[1] == "init" && hasFlag(words[2:], "claude")
		switch {
		// These two change Claude Code's settings, whatever record the command names.
		case words[1] == "uninstall" || claude && hasFlag(words[2:], "uninstall"):
			return "take OneDroid's hooks out (`onedroid uninstall`)"
		case claude && hasFlag(words[2:], "binary"):
			return "point OneDroid's hooks at another program (`onedroid init --claude --binary`)"
		case claude && movesHooks(s, cmds, cmd):
			return "move OneDroid's hooks to another record (`onedroid init --claude`)"
		case namesOtherStore(s, cmd):
			continue
		case words[1] == "resume":
			return "lift a pause (`onedroid resume`)"
		case strings.HasPrefix(args, "checkpoints prune") && (!dryRun(words[3:]) || xargs):
			return "delete the checkpoints of sessions (`onedroid checkpoints prune`)"
		case strings.HasPrefix(args, "key rotate"):
			return "replace the signing key (`onedroid key rotate`)"
		case strings.HasPrefix(args, "keys remove"):
			return "remove a registered key (`onedroid keys remove`)"
		case strings.HasPrefix(args, "keys add") && (replacesKey(s, words[3:]) || xargs && len(words) == 3): // or xargs reads the label
			return "replace a registered key (`onedroid keys add` with a label that is taken)"
		case strings.HasPrefix(args, "block --all off"):
			return "let credentials through (`onedroid block --all off`)"
		}
	}
	return ""
}

// addsWords: the command starts another one with words that the line may not show.
func addsWords(c shellcmd.Cmd) bool {
	return len(c.Words) > 0 && slices.Contains([]string{"xargs", "gxargs", "parallel"}, filepath.Base(c.Words[0]))
}

// guarded are the commands that guardCommand refuses, by their first words.
var guarded = []string{"uninstall", "resume", "checkpoints prune", "key rotate", "keys remove", "keys add", "block --all off", "init --claude --uninstall", "init --claude --binary"}

// addedCommand is a guarded command that xargs or parallel can make of these words of the kit's, which are the end of its own:
// they stop before the command is whole, or a word that is put in stands before that. "" when they can make none.
func addedCommand(cmds []shellcmd.Cmd, words []string) string {
	for _, c := range cmds {
		if !addsWords(c) || len(c.Words) <= len(words) || !slices.Equal(c.Words[len(c.Words)-len(words):], words) {
			continue
		}
		marks := []string{"{"} // of parallel, and what people give to -I
		for i, w := range c.Words[:len(c.Words)-len(words)] {
			switch {
			case w == "-I" || w == "--replace":
				marks = append(marks, c.Words[i+1])
			case strings.HasPrefix(w, "-I"):
				marks = append(marks, w[2:])
			case strings.HasPrefix(w, "--replace="):
				marks = append(marks, strings.TrimPrefix(w, "--replace="))
			case strings.HasPrefix(w, "-i") && len(w) > 2:
				marks = append(marks, w[2:])
			}
		}
		known := words[1:]
		if at := slices.IndexFunc(known, func(w string) bool {
			return strings.HasPrefix(w, ":::") || slices.ContainsFunc(marks, func(m string) bool { return m != "" && strings.Contains(w, m) })
		}); at >= 0 {
			known = known[:at]
		}
		for _, g := range guarded {
			if parts := strings.Fields(g); len(known) < len(parts) && slices.Equal(parts[:len(known)], known) {
				return g
			}
		}
	}
	return ""
}

// replacesKey: `onedroid keys add` with these words gives another value to a label that has a key, whose own value would pass
// from then on. A label that only the shell knows, or a list that cannot be read, counts as taken.
func replacesKey(s Store, words []string) bool {
	if len(words) == 0 {
		return false // the command says how it is used
	}
	labels, _, err := KeyLabels(s)
	return err != nil || !reLabel.MatchString(words[0]) || slices.Contains(labels, words[0])
}

// dryRun: `onedroid checkpoints prune` with these words is sure to delete nothing. Any other word may switch the dry run off
// again (--dry-run=0), end the flags (--), or become several words in the shell ($x).
func dryRun(args []string) bool {
	dry := false
	for i := 0; i < len(args); i++ {
		switch flag, _, _ := strings.Cut(args[i], "="); {
		case strings.ContainsAny(args[i], "$`*?["):
			return false
		case args[i] == "--dry-run":
			dry = true
		case args[i] == "--older" && i+1 < len(args) && !strings.ContainsAny(args[i+1], "$`*?["):
			i++
		case flag == "--older" && flag != args[i]:
		default:
			return false
		}
	}
	return dry
}

// hasFlag: the flag is among args and not switched off with "false". It serves to refuse, so in doubt the flag counts.
func hasFlag(args []string, name string) bool {
	for _, a := range args {
		f, value, _ := strings.Cut(strings.TrimPrefix(strings.TrimPrefix(a, "-"), "-"), "=")
		if f == name && f != a && value != "false" {
			return true
		}
	}
	return false
}

// assigned is the value the command itself is given for the variable, with ~ and $HOME written out.
func assigned(cmd shellcmd.Cmd, name string) (value string, ok bool) {
	for _, a := range cmd.Assign {
		if v, is := strings.CutPrefix(a, name+"="); is {
			value, ok = homeWrittenOut(v), true
		} else if strings.HasPrefix(a, name+"+=") || strings.HasPrefix(a, name+"[") {
			value, ok = "$", true // added to: only the shell knows
		}
	}
	return value, ok
}

func homeWrittenOut(v string) string {
	for _, h := range []string{"${HOME}", "$HOME", "~"} {
		if rest, ok := strings.CutPrefix(v, h); ok && (rest == "" || rest[0] == '/') {
			home, _ := os.UserHomeDir()
			return home + rest
		}
	}
	return v
}

// namesOtherStore: the command itself is told to use another record. One told so in any other way counts as this one's.
func namesOtherStore(s Store, cmd shellcmd.Cmd) bool {
	v, ok := assigned(cmd, "VALOR_HOME")
	return ok && filepath.IsAbs(v) && !strings.ContainsAny(v, "$`") && !isStore(s, v) && !insideStore(s, "", v)
}

// movesHooks: this `init --claude` would have the installed hooks keep another record than s, or it is not plain that it
// would not.
func movesHooks(s Store, cmds []shellcmd.Cmd, cmd shellcmd.Cmd) bool {
	if dir, ok := assigned(cmd, "CLAUDE_CONFIG_DIR"); ok && filepath.IsAbs(dir) && !sameFile(dir, filepath.Dir(ClaudeSettingsPath())) {
		return false // the settings of another Claude Code
	}
	if v, ok := assigned(cmd, "VALOR_HOME"); ok {
		return !isStore(s, v)
	}
	named := false
	for _, c := range cmds {
		for _, w := range slices.Concat(c.Assign, c.Words) {
			v, sets := strings.CutPrefix(w, "VALOR_HOME=")
			switch {
			case sets && !isStore(s, homeWrittenOut(v)), strings.HasPrefix(w, "HOME="):
				return true
			case sets:
				named = true
			case strings.HasSuffix(w, "VALOR_HOME") && !strings.Contains(w, "$"): // unset, env -u
				return true
			}
		}
	}
	return !named && sessionStore != "" && !isStore(s, sessionStore)
}
