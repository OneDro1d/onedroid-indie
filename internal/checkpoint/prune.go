// SPDX-License-Identifier: Apache-2.0

package checkpoint

// prune.go: `onedroid checkpoints prune --older 30d`. The list of checkpoints only grows: a deleted one gets a closing line,
// so that a session which starts at the same time cannot lose its own. Its number is not used again, or `onedroid restore`
// would take a later state for the session's start.

import (
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/OneDro1d/onedroid-indie/internal/gitx"
)

// closing is the line that ends a checkpoint. An older version of the kit passes over it, because it has no commit.
type closing struct {
	SessionID string    `json:"session_id"`
	N         int       `json:"n"`
	Ref       string    `json:"ref"`
	GitDir    string    `json:"git_dir"`
	Pruned    string    `json:"pruned"` // the commit
	At        time.Time `json:"at"`
}

func key(gitDir, ref, commit string) string { return gitDir + "\x00" + ref + "\x00" + commit }

// open is the checkpoints that no closing line ends.
func open(all []Checkpoint, closed map[string]bool) []Checkpoint {
	var out []Checkpoint
	for _, c := range all {
		if !closed[key(c.GitDir, c.Ref, c.Commit)] {
			out = append(out, c)
		}
	}
	return out
}

// nextN is the number of the session's next checkpoint in this repository: refs says how many it has there now, and the
// list which numbers were used, also by deleted ones.
func nextN(store, session, gitDir string, refs int) int {
	all, _, _, _ := lines(store)
	for _, c := range all {
		if c.SessionID == session && c.GitDir == gitDir && c.N >= refs {
			refs = c.N + 1
		}
	}
	return refs
}

// NotPruned is a checkpoint that could not be deleted, and why.
type NotPruned struct {
	Checkpoint
	Err error
}

// Pruned is what Prune did, or would do.
type Pruned struct {
	Gone  []Checkpoint
	Left  []NotPruned
	Files int   // private files deleted from the kit's home
	Bytes int64 // and their size
	// Absent are the git folders, of those in Gone, that are not there: deleted, moved or not mounted.
	Absent []string
}

// fresh is how long a private file that no checkpoint names is left alone: a session that starts just now has put its
// files there, and lists its checkpoint when it is done.
const fresh = time.Hour

var reRef = regexp.MustCompile(`^refs/valor/checkpoints/[A-Za-z0-9][A-Za-z0-9_-]{0,127}/[0-9]+$`)

// Prune deletes the checkpoints of every session whose last one is older than before: the ref in its repository, and what
// the kit's home kept for them alone. With dry it only says which. The objects in a repository go when git clears them.
// Where the list does not say enough, more is kept: a session with a checkpoint that has no time, or whose id stands in a line
// that cannot be read, counts as one that goes on.
func Prune(store string, before, now time.Time, dry bool) (*Pruned, error) {
	all, closed, bad, err := lines(store)
	if err != nil {
		return nil, err
	}
	now = now.UTC()
	live := open(all, closed)
	last := map[string]time.Time{}
	for _, c := range live {
		if c.At.After(last[c.SessionID]) {
			last[c.SessionID] = c.At
		}
	}
	p := &Pruned{}
	for _, c := range live {
		if c.At.IsZero() {
			last[c.SessionID] = now
			p.Left = append(p.Left, NotPruned{c, errors.New("its line in the list has no time")})
		}
		for _, b := range bad {
			if c.SessionID != "" && strings.Contains(b.text, c.SessionID) {
				last[c.SessionID] = now
			}
		}
	}
	absent := map[string]bool{}
	var keep []Checkpoint
	for _, c := range live {
		if !last[c.SessionID].Before(before) {
			keep = append(keep, c)
			continue
		}
		if !dry {
			if err := end(store, c, now); err != nil {
				p.Left = append(p.Left, NotPruned{c, err})
				keep = append(keep, c)
				continue
			}
		}
		p.Gone = append(p.Gone, c)
		if _, err := os.Stat(c.GitDir); errors.Is(err, fs.ErrNotExist) {
			absent[c.GitDir] = true
		}
	}
	p.Absent = slices.Sorted(maps.Keys(absent))
	if len(bad) > 0 {
		return p, fmt.Errorf("the files in %s were left alone: line %d of %s cannot be read (%d such line(s) in all), so nobody knows which of them it needs. Mend the line or delete it, then run this again",
			filepath.Join(store, PrivateDir), bad[0].line, filepath.Join(store, storeFile), len(bad))
	}
	return p, p.files(store, keep, now, dry)
}

func end(store string, c Checkpoint, now time.Time) error {
	if !reRef.MatchString(c.Ref) || c.Damaged() {
		return errors.New("its line in the list is damaged")
	}
	if err := gitx.DropRef(c.GitDir, c.Ref, c.Commit); err != nil {
		return err
	}
	os.Remove(filepath.Join(c.GitDir, filepath.FromSlash(c.Ref[:strings.LastIndex(c.Ref, "/")]))) // the session's folder, when it is empty now
	return appendLine(store, closing{SessionID: c.SessionID, N: c.N, Ref: c.Ref, GitDir: c.GitDir, Pruned: c.Commit, At: now})
}

// files deletes the private files that no kept checkpoint names. When a kept one's list cannot be read nobody knows what
// it needs, so none is deleted.
func (p *Pruned) files(store string, keep []Checkpoint, now time.Time, dry bool) error {
	needed := map[string]bool{}
	for _, c := range keep {
		w, err := c.private(store)
		if errors.Is(err, fs.ErrNotExist) {
			continue // a person may delete the folder: this checkpoint cannot be restored any more, so it needs none
		}
		if err != nil {
			return fmt.Errorf("the files in %s were left alone: checkpoint %d of session %s: %w", filepath.Join(store, PrivateDir), c.N, c.SessionID, err)
		}
		needed[c.PrivateList] = true
		for _, f := range w.files {
			needed[f.SHA256] = true
		}
	}
	root := filepath.Join(store, PrivateDir)
	if fi, err := os.Lstat(root); err != nil || !fi.IsDir() {
		return nil
	}
	return filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !d.Type().IsRegular() {
			return err
		}
		name := d.Name()
		if raw, herr := hex.DecodeString(name); (herr != nil || len(raw) != 32) && !strings.HasPrefix(name, ".new-") || needed[name] {
			return nil
		}
		fi, err := d.Info()
		if err != nil || now.Sub(fi.ModTime()) < fresh {
			return nil // gone meanwhile, or of a session that starts just now
		}
		if !dry {
			if err := os.Remove(path); err != nil {
				return err
			}
		}
		p.Files++
		p.Bytes += fi.Size()
		return nil
	})
}

func appendLine(store string, v any) error {
	line, err := json.Marshal(v)
	if err != nil {
		return err
	}
	f, err := os.OpenFile(filepath.Join(store, storeFile), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	_, werr := f.Write(append(line, '\n'))
	if cerr := f.Close(); werr == nil {
		werr = cerr
	}
	return werr
}
