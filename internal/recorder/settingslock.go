// SPDX-License-Identifier: Apache-2.0

package recorder

// settingslock.go: config.json and keys.json are read, logged and written under one lock of the home, so that two commands at
// the same moment both keep their change. What makes the guard refuse or show less is judged here too.

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"time"

	"github.com/OneDro1d/onedroid-indie/internal/safefile"
)

// lockSettings waits for the lock of the two files. A lock older than 15 s is a crashed command's: the longest holder waits
// 2 s for the log's own lock and writes a few small files.
func (s Store) lockSettings() (func(), error) {
	if err := safefile.Home(s.Dir); err != nil {
		return nil, err
	}
	unlock, err := lock(filepath.Join(s.Dir, "settings.lock"), 20*time.Second, 15*time.Second)
	if err != nil {
		return nil, fmt.Errorf("nothing was changed: another command is changing the settings, or left settings.lock behind: %w", err)
	}
	return unlock, nil
}

// onto is now, the settings the home has, with what c changes since it was read. A command that asks a person first can hold
// c for minutes, and another command's change of another setting must not go with it. A Config that was not read from the
// home is taken whole.
func (c Config) onto(now Config) Config {
	if c.read == nil {
		return c
	}
	is, out := settingsOf(c), settingsOf(now)
	changed := func(n string) bool { a, ok := c.read[n]; b, has := is[n]; return a != b || ok != has }
	take := func(n string) {
		if v, ok := is[n]; ok {
			out[n] = v
		} else {
			delete(out, n)
		}
	}
	for _, all := range []map[string]string{is, c.read} {
		for n := range all {
			if changed(n) {
				take(n)
			}
		}
	}
	if changed("text_mode") || changed("hash_text") { // one setting in two fields
		take("text_mode")
		take("hash_text")
	}
	raw := map[string]json.RawMessage{}
	for n, v := range out {
		raw[n] = json.RawMessage(v)
	}
	b, err := json.Marshal(raw)
	var merged Config
	if err != nil || json.Unmarshal(b, &merged) != nil {
		return c
	}
	return merged
}

// ---------- what loosens the guard ----------

// witness is how a session's claims go to the claim witness: the home's setting, or a session's own.
type witness struct {
	mode string
	only []string // releases: the kinds it checks; empty is all
}

// lessThan: w checks or sends back less than o. fix sends back what show only shows, and releases looks at a part of the turns.
func (w witness) lessThan(o witness) bool {
	rank := func(m string) int { return slices.Index([]string{"releases", "show", "fix"}, m) } // off, and any other word: -1
	if rank(w.mode) != rank(o.mode) {
		return rank(w.mode) < rank(o.mode)
	}
	if w.mode != "releases" || len(w.only) == 0 {
		return false
	}
	return len(o.only) == 0 || slices.ContainsFunc(o.only, func(k string) bool { return !slices.Contains(w.only, k) })
}

func (c Config) witness() witness { return witness{c.ClaimsRemote, c.ClaimsRemoteOnly} }

// loosens: with c instead of old the guard refuses, checks or shows less. Another address of the witness counts either way,
// because what is sent then goes to somebody else.
func (c Config) loosens(old Config) bool {
	rounds := func(c Config) int {
		if c.ClaimsRemoteRounds == 0 {
			return 3
		}
		return c.ClaimsRemoteRounds
	}
	text := func(c Config) int { return slices.Index([]string{ModeHash, ModeShort, ModeFull}, c.TextMode()) }
	tools := func(c Config) WorkTools {
		if c.WorkTools == nil {
			return WorkTools{}
		}
		return *c.WorkTools
	}
	lacks := func(a, b []string) bool { // b has one that a has not
		return slices.ContainsFunc(b, func(x string) bool { return !slices.Contains(a, x) })
	}
	return old.BlockAll && !c.BlockAll || !old.ClaimsFixOff && c.ClaimsFixOff || old.ClaimsAsk && !c.ClaimsAsk ||
		old.ClaimsRemoteURL != c.ClaimsRemoteURL || c.witness().lessThan(old.witness()) || rounds(c) < rounds(old) ||
		old.ClaimsGitHub == "on" && c.ClaimsGitHub != "on" || text(c) < text(old) ||
		lacks(tools(c).Count, tools(old).Count) || lacks(tools(old).Skip, tools(c).Skip)
}

// ---------- the log and the files ----------

// editedOutside is a line for a settings file that is not as the log last had it, nil when it is, or when the log never had
// it. Without the line, the next change through onedroid would hide the other one.
func (s Store) editedOutside(path, kind string) (*Change, error) {
	name := filepath.Base(path)
	cs, err := Changes(s)
	if err != nil {
		return nil, err
	}
	want, had := "", false
	for _, c := range cs {
		if c.File == name {
			want, had = c.SHA256, true
		}
	}
	sha := fileSHA(path)
	if !had || sha == want {
		return nil, nil
	}
	what := name + " was changed by something other than onedroid, or by an older onedroid; it holds: " + s.holds(kind)
	if _, err := os.Lstat(path); errors.Is(err, os.ErrNotExist) {
		what = name + " was removed by something other than onedroid"
	}
	return &Change{Kind: kind, What: what, Outside: true, File: name, SHA256: sha}, nil
}

// holds is what a settings file says now, without a value of a key.
func (s Store) holds(kind string) string {
	var out []string
	if kind == ChangeKeys {
		kf, err := loadKeys(s)
		if err != nil {
			return "nothing that can be read"
		}
		for _, k := range kf.Keys {
			if l := k.Label; reLabel.MatchString(l) {
				out = append(out, l)
			} else {
				out = append(out, "a key with a label that onedroid does not write")
			}
		}
		if len(out) == 0 {
			return "no own key"
		}
		return "own keys " + strings.Join(out, ", ")
	}
	if brokenConfig(s) != nil {
		return "nothing that can be read"
	}
	for n, v := range settingsOf(LoadConfig(s)) {
		out = append(out, n+": "+v)
	}
	slices.Sort(out)
	text := strings.Join(out, "; ")
	if redacted, err := Redactor(s); err == nil {
		text = redacted(text)
	}
	return text
}

// LostChanges says what shows that lines of the log are gone, "" when nothing does: the files beside it hold more than it does.
func LostChanges(s Store) string {
	lost := s.lostChanges()
	if lost != "" { // or the first line of a new log is being written
		s.whileNobodyLogs(func() { lost = s.lostChanges() })
	}
	return lost
}

func (s Store) lostChanges() string {
	next, serr := readSeq(s.changesBase() + ".seq") // first: a change made meanwhile must not look like a loss
	cs, err := Changes(s)
	if err != nil {
		return "" // said by whoever reads it
	}
	if len(cs) > 0 {
		if last := cs[len(cs)-1].Sequence; serr == nil && next > last+1 {
			return fmt.Sprintf("its end is gone: the last line is number %d, and changes.seq says that %d came after it", last, next-last-1)
		}
		return ""
	}
	var left []string
	for _, ext := range []string{".jsonl", ".sigs", ".seq"} {
		if n, err := fileSize(s.changesBase() + ext); err == nil && n > 0 {
			left = append(left, "changes"+ext)
		}
	}
	if len(left) == 0 {
		return ""
	}
	return "its lines are gone: changes.jsonl holds no change, and " + strings.Join(left, " and ") + " shows that there were some"
}

// ---------- telling the person ----------

var said atomic.Pointer[io.Writer]

// SayTo is where a command's person reads what a change has to say beside its own answer.
func SayTo(w io.Writer) { said.Store(&w) }

func sayUnsigned(err error) {
	if w := said.Load(); w != nil && *w != nil {
		fmt.Fprintf(*w, "onedroid: the change is made and stands in the log of changes, but its line is not signed: %v. `onedroid changes` and `onedroid doctor` say so too.\n", err)
	}
}
