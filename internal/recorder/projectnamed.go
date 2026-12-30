// SPDX-License-Identifier: Apache-2.0

package recorder

// projectnamed.go: what a project's settings have named, kept for as long as Claude Code may still give it to hooks. Seen live
// with 2.1.358 (30 Dec 2026): when the file drops a variable, or goes away with a branch, Claude Code goes on giving hooks the
// old value until its process ends, also after /clear, which begins a session with a new id. So the names a session's hooks
// have seen are kept beside its record, in sessions/<id>.projectenv: names, the file and the place, never a value. A session
// that may have begun in a running process takes over what the earlier ones of that repository saw.

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

// namesHaveNoCase: Windows takes VALOR_VERDICT and valor_verdict for one variable.
var namesHaveNoCase = runtime.GOOS == "windows"

func varName(name string) string {
	if namesHaveNoCase {
		return strings.ToUpper(name)
	}
	return name
}

// namedVar is one line of a session's .projectenv file.
type namedVar struct {
	Name  string `json:"name"`
	File  string `json:"file"`
	Place string `json:"place"`
}

// namedFor bounds how long a session that was not a new process takes over what earlier ones saw.
const namedFor = 30 * 24 * time.Hour

const namedSuffix = ".projectenv"

func (s Store) namedPath(session string) string {
	return filepath.Join(s.sessions(), fileKey(session)+namedSuffix)
}

// placeOf is the repository of the project a hook runs for: its main worktree, else the project's folder.
func placeOf(dir string) string {
	if p := os.Getenv("CLAUDE_PROJECT_DIR"); filepath.IsAbs(p) {
		dir = p
	}
	if roots := repositoryRoots(dir); len(roots) > 0 {
		return roots[len(roots)-1]
	}
	return filepath.Clean(dir)
}

func readNamed(path string) ([]namedVar, error) {
	b, err := readSmall(path, 1<<20)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var vs []namedVar
	for _, l := range bytes.Split(bytes.TrimSpace(b), []byte("\n")) {
		var v namedVar
		if err := json.Unmarshal(l, &v); err != nil {
			return nil, err
		}
		if !readByHooks(v.Name) || v.File == "" {
			return nil, errors.New("a line that this program did not write")
		}
		vs = append(vs, v)
	}
	return vs, nil
}

// addNamed puts what is remembered for the session into said. A list that cannot be read counts as one that names everything.
func (said *projectSaid) addNamed(s Store, session, event, source, place string) {
	add := func(path string, only func(namedVar) bool) {
		vs, err := readNamed(path)
		if err != nil {
			said.takeAll(path)
		}
		for _, v := range vs {
			if said.taken[v.Name] == "" && only(v) {
				said.taken[v.Name] = v.File
			}
		}
	}
	add(s.namedPath(session), func(namedVar) bool { return true })
	if event != "SessionStart" || source == "startup" {
		return
	}
	others, _ := filepath.Glob(filepath.Join(s.sessions(), "*"+namedSuffix))
	for _, p := range others {
		if fi, err := os.Stat(p); err == nil && time.Since(fi.ModTime()) < namedFor {
			add(p, func(v namedVar) bool { return v.Place == place })
		}
	}
}

// keepNamed writes the names of said that the session's list does not hold yet. Not the places (isPlace): Claude Code keeps
// those from a project, so one that the environment holds later is the person's.
func (said projectSaid) keepNamed(s Store, session, place string) error {
	have := map[string]bool{}
	vs, err := readNamed(s.namedPath(session))
	if err != nil {
		return nil // it counts as one that names everything, and stays that
	}
	for _, v := range vs {
		have[v.Name] = true
	}
	var b []byte
	for k, p := range said.taken {
		if !have[k] && !isPlace(k) {
			l, _ := json.Marshal(namedVar{k, p, place})
			b = append(append(b, l...), '\n')
		}
	}
	if len(b) == 0 {
		return nil
	}
	if err := s.ensure(); err != nil {
		return err
	}
	return appendFile(s.namedPath(session), b)
}

// ReadPayload reads what Claude Code gives a hook, up to one byte more than is taken, and hands it back to be read again. An
// error of the read comes again too.
func ReadPayload(in io.Reader) ([]byte, io.Reader) {
	b, err := io.ReadAll(io.LimitReader(in, maxPayload+1))
	if err != nil {
		return b, io.MultiReader(bytes.NewReader(b), failing{err})
	}
	return b, bytes.NewReader(b)
}

type failing struct{ err error }

func (f failing) Read([]byte) (int, error) { return 0, f.err }
