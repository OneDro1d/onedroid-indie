// SPDX-License-Identifier: Apache-2.0

package recorder

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/user"
	"path/filepath"
	"slices"
	"sort"
	"strings"
)

// projectenv.go: whose settings the hooks follow. Claude Code gives the "env" of a project's .claude/settings.json and
// settings.local.json to every hook, also to those in the person's own settings. Those files come with a repository, or
// from the agent. So a variable of theirs never decides where the hooks keep the record, what they check, or whose
// certificates they trust.
//
// Seen live with 2.1.358 (25 and 30 Dec 2026): the project is the folder the session was started in ($CLAUDE_PROJECT_DIR,
// which a project's settings cannot change), and no folder above it counts, but for the settings.local.json at the
// repository's root, which a second worktree takes from the main one. A project's value wins over the person's user
// settings and shell. Its HOME and CLAUDE_CONFIG_DIR do not reach a hook.

// homeFlag is what `init --claude` ends each hook's command with: where the record is, by the person's word and not by the
// environment's.
const homeFlag = " --home "

// readByHooks says whether the hooks, or what they start, read the variable.
func readByHooks(name string) bool {
	switch name {
	case "GH_HOST", "SSL_CERT_FILE", "SSL_CERT_DIR":
		return true
	}
	return isPlace(name) || strings.HasPrefix(name, "VALOR_") || strings.HasPrefix(name, "ONEDROID_")
}

// isPlace: a variable that says where the person's files are. Claude Code keeps it from a project, so a project's settings
// that only name it changed nothing, and it is taken back only when it has their value.
func isPlace(name string) bool {
	return name == "HOME" || name == "USERPROFILE" || name == "CLAUDE_CONFIG_DIR"
}

// actsBefore: a variable the system or the shell acts on before a hook runs, so taking it back would promise too much
// (SECURITY.md, boundary 1). The record says that a project set it.
func actsBefore(name string) bool {
	switch name {
	case "PATH", "BASH_ENV", "ENV":
		return true
	}
	return strings.HasPrefix(name, "LD_") || strings.HasPrefix(name, "DYLD_")
}

// projectSaid is what a project's settings tried: name to the file that sets it.
type projectSaid struct {
	taken  map[string]string // what the hooks read: not followed
	before map[string]string // actsBefore
	unread []string          // settings files that hold something unknown
}

// readProject reads the settings files of the project; dir is where the hook runs.
func readProject(dir string) projectSaid {
	said := projectSaid{taken: map[string]string{}, before: map[string]string{}}
	files := projectSettings(dir)
	own := filepath.Dir(personSettings(files))
	for _, p := range files {
		if d := filepath.Dir(p); sameFile(d, own) || sameFile(d, filepath.Join(accountHome(), ".claude")) {
			continue // the person's own: the session was started in the folder above it
		}
		env, err := settingsEnv(p)
		if err != nil {
			// Claude Code follows some files that cannot be read here. So this one may set anything the environment holds
			said.takeAll(p)
			continue
		}
		for k, v := range env {
			switch {
			case readByHooks(k) && said.taken[k] == "" && (!isPlace(k) || os.Getenv(k) == v):
				said.taken[k] = p
			case actsBefore(k):
				said.before[k] = p
			}
		}
	}
	return said
}

// takeAll: the file p cannot be read, so it may have set anything the environment holds.
func (said *projectSaid) takeAll(p string) {
	said.unread = append(said.unread, p)
	for _, kv := range os.Environ() {
		k, _, _ := strings.Cut(kv, "=")
		if k = varName(k); readByHooks(k) && !isPlace(k) && said.taken[k] == "" {
			said.taken[k] = p
		}
	}
}

// projectSettings are the settings files a session's project has a say with. An older Claude Code names no project: then
// they are those of dir and of every folder above it.
func projectSettings(dir string) []string {
	const shared, local = "settings.json", "settings.local.json"
	var files []string
	add := func(d, name string) {
		if p := filepath.Join(d, ".claude", name); !slices.Contains(files, p) {
			files = append(files, p)
		}
	}
	if p := os.Getenv("CLAUDE_PROJECT_DIR"); filepath.IsAbs(p) {
		add(p, shared)
		add(p, local)
		for _, r := range repositoryRoots(p) {
			add(r, local)
		}
		return files
	}
	for d := dir; filepath.IsAbs(d); d = filepath.Dir(d) {
		add(d, shared)
		add(d, local)
		if d == filepath.Dir(d) {
			break
		}
	}
	return files
}

// repositoryRoots is the root of the worktree that holds dir, and that of the repository's main worktree when it is another.
func repositoryRoots(dir string) []string {
	for d := filepath.Clean(dir); ; d = filepath.Dir(d) {
		git := filepath.Join(d, ".git")
		if fi, err := os.Stat(git); err == nil {
			roots := []string{d}
			if fi.IsDir() {
				return roots
			}
			// a file: "gitdir: <the main worktree>/.git/worktrees/<name>", and there "commondir" names the .git folder
			at, ok := strings.CutPrefix(firstLine(git), "gitdir: ")
			if !ok {
				return roots
			}
			if at = under(d, at); firstLine(filepath.Join(at, "commondir")) != "" {
				common := under(at, firstLine(filepath.Join(at, "commondir")))
				roots = append(roots, filepath.Dir(common))
			}
			return roots
		}
		if d == filepath.Dir(d) {
			return nil
		}
	}
}

// under is p, seen from the folder dir when it is relative.
func under(dir, p string) string {
	if filepath.IsAbs(p) {
		return filepath.Clean(p)
	}
	return filepath.Join(dir, p)
}

func firstLine(path string) string {
	b, err := readSmall(path, 64<<10)
	if err != nil {
		return ""
	}
	line, _, _ := strings.Cut(string(b), "\n")
	return strings.TrimSpace(line)
}

// readSmall reads a regular file of at most max bytes.
func readSmall(path string, max int64) ([]byte, error) {
	fi, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	if !fi.Mode().IsRegular() || fi.Size() > max {
		return nil, errors.New("not a file of a usual size")
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return io.ReadAll(io.LimitReader(f, max))
}

// settingsEnv is the "env" of a settings file, read as Claude Code reads it: names count as they are written, of two that
// are the same the last one counts, and a byte order mark is skipped. A file that is not there sets nothing.
func settingsEnv(path string) (map[string]string, error) {
	b, err := readSmall(path, 4<<20)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var doc, env map[string]json.RawMessage // not a struct: its field would take "Env" and "ENV" too
	if err := json.Unmarshal(bytes.TrimPrefix(b, []byte("\xef\xbb\xbf")), &doc); err != nil {
		return nil, err
	}
	if len(doc["env"]) > 0 {
		if err := json.Unmarshal(doc["env"], &env); err != nil {
			return nil, err
		}
	}
	out := map[string]string{}
	for k, raw := range env {
		var s string
		if json.Unmarshal(raw, &s) != nil {
			s = string(raw) // Claude Code gives a number or a boolean as its text
		}
		out[varName(k)] = s
	}
	return out, nil
}

// accountHome is the home folder of the account, from the system and not from the environment when the system knows it.
func accountHome() string {
	if u, err := user.Current(); err == nil && u.HomeDir != "" {
		return u.HomeDir
	}
	h, _ := os.UserHomeDir()
	return h
}

// personSettings is the person's own settings file: in CLAUDE_CONFIG_DIR, unless one of the project's files set that, else in
// the account's home folder.
func personSettings(project []string) string {
	usual := filepath.Join(accountHome(), ".claude", "settings.json")
	dir := os.Getenv("CLAUDE_CONFIG_DIR")
	if !filepath.IsAbs(dir) {
		return usual
	}
	for _, p := range project {
		env, err := settingsEnv(p)
		if err == nil && env["CLAUDE_CONFIG_DIR"] == dir || err != nil && sameFile(filepath.Dir(p), dir) {
			return usual
		}
	}
	return filepath.Join(dir, "settings.json")
}

// sessionStore is the record that a kit command of this session's agent uses when nothing else is said: the environment's,
// before HookSetup took back what a project set.
var sessionStore string

// projectTook is what HookSetup found in this process: the session's start says it in the record.
var projectTook projectSaid

// HookSetup makes this process, a Claude Code hook, follow the person's settings only: home is the folder its command
// names ("" for a command written before there was one). It takes back every variable a project set, and returns them. One
// that the person's user settings hold gets its value from there. What the person's shell held is gone: Claude Code put the
// project's value in its place. A variable that a project set earlier counts too (projectnamed.go): event and input are the
// hook's, input being the payload that names the session and how it began.
// refuse is why the prompt and tool-call hooks cannot do their check: a project moved the record, and the command does not
// say where it really is.
func HookSetup(home, dir, event string, input []byte) (taken []string, refuse string) {
	sessionStore = Home()
	said := readProject(dir)
	person, _ := settingsEnv(personSettings(projectSettings(dir)))
	var h payload
	_ = json.Unmarshal(input, &h) // no session: nothing is remembered, and the recorder refuses such an input
	place := placeOf(dir)
	if h.SessionID != "" {
		stores := []string{home}
		if home == "" {
			stores = []string{Home(), person["VALOR_HOME"]}
			if usual, err := os.UserHomeDir(); err == nil {
				stores = append(stores, filepath.Join(usual, ".valor")) // where the record is once VALOR_HOME is taken back
			}
		}
		for _, d := range stores {
			if d != "" {
				said.addNamed(Store{Dir: d}, h.SessionID, event, h.Source, place)
			}
		}
		defer func() {
			if s := (Store{Dir: Home()}); refuse == "" {
				if err := said.keepNamed(s, h.SessionID, place); err != nil {
					s.logError(event, err)
				}
			}
		}()
	}
	for k := range said.taken {
		taken = append(taken, k)
		own, set := person[k]
		switch {
		case k == "HOME" || k == "USERPROFILE":
			os.Setenv(k, accountHome())
		case set && !isPlace(k):
			os.Setenv(k, own)
		default:
			os.Unsetenv(k)
		}
	}
	sort.Strings(taken)
	projectTook = said
	if home != "" {
		os.Setenv("VALOR_HOME", home)
		return taken, ""
	}
	for _, k := range []string{"VALOR_HOME", "HOME", "USERPROFILE"} {
		if said.taken[k] == "" || k == "VALOR_HOME" && person[k] != "" {
			continue
		}
		// the usual place, when the hooks were installed for it
		if _, err := os.Stat(statePath(Store{Dir: Home()})); err == nil {
			return taken, ""
		}
		return taken, fmt.Sprintf("%s sets %s, or cannot be read, so it is not known which record is yours. In a terminal, run `onedroid init --claude` once more; the hooks then keep to it.", said.taken[k], k)
	}
	return taken, ""
}

// note writes into the record, at a session's start, what a project tried to set.
func (p projectSaid) note() string {
	names := func(m map[string]string) string {
		var ks []string
		for k := range m {
			ks = append(ks, k)
		}
		sort.Strings(ks)
		return strings.Join(ks, ", ")
	}
	s := ""
	switch {
	case len(p.unread) > 0 && len(p.taken) > 0:
		s += " | cannot read " + strings.Join(p.unread, ", ") + ", so not followed: " + names(p.taken)
	case len(p.unread) > 0:
		s += " | cannot read " + strings.Join(p.unread, ", ")
	case len(p.taken) > 0:
		s += " | this project's settings set " + names(p.taken) + ": not followed"
	}
	if len(p.before) > 0 {
		s += " | this project's settings set " + names(p.before) + ", which acts before Indie runs"
	}
	return s
}
