// SPDX-License-Identifier: Apache-2.0

package recorder

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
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
	case tool == "Bash":
		command, ok := BashCommand(input)
		if !ok {
			return ""
		}
		if what := guardCommand(s, command); what != "" {
			return what
		}
		for _, dir := range storeNames(s) {
			if by := verdict.ChangesIn(command, cwd, home, dir, "VALOR_HOME"); by != "" {
				return "change " + own + " (" + by + ")"
			}
		}
	}
	return ""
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
			if rel, err := filepath.Rel(dir, p); err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
				return true
			}
		}
	}
	return false
}

// guardCommand is what a kit command in the line takes from the guard of this store.
func guardCommand(s Store, command string) string {
	elsewhere := false // VALOR_HOME names another store
	other := func(assignment string) (is, value bool) {
		v, ok := strings.CutPrefix(assignment, "VALOR_HOME=")
		if !ok {
			return false, false
		}
		v = strings.Trim(v, `"'`)
		return true, filepath.IsAbs(v) && !insideStore(s, "", v)
	}
	for _, cmd := range shellcmd.ParseLenient(command) {
		if cmd.Never != "" || len(cmd.Words) == 0 {
			continue
		}
		var words []string
		here := elsewhere
		for _, a := range cmd.Assign {
			if is, v := other(a); is {
				here = v
			}
		}
		help := false
		for _, w := range cmd.Words {
			w = strings.Trim(w, `"'`)
			words = append(words, w)
			help = help || w == "-h" || w == "--help"
		}
		if words[0] == "export" {
			for _, w := range words[1:] {
				if is, v := other(w); is {
					elsewhere = v
				}
			}
			continue
		}
		if name := strings.TrimSuffix(filepath.Base(words[0]), ".exe"); name != "onedroid" && name != "valor" || here || help || len(words) < 2 {
			continue
		}
		args := strings.Join(words[1:], " ")
		switch {
		case words[1] == "resume":
			return "lift a pause (`onedroid resume`)"
		case strings.HasPrefix(args, "keys remove"):
			return "remove a registered key (`onedroid keys remove`)"
		case strings.HasPrefix(args, "block --all off"):
			return "let credentials through (`onedroid block --all off`)"
		case words[1] == "uninstall":
			return "take OneDroid's hooks out (`onedroid uninstall`)"
		}
	}
	return ""
}
