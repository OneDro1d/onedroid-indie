// SPDX-License-Identifier: Apache-2.0

package recorder

import (
	"bufio"
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/OneDro1d/onedroid-indie/internal/safefile"
)

// changes.go: the home's log of changes. What is done to the guard itself belongs to no session: a setting changed, an
// own key added or removed, a credential seen, an alert given another status. Each is one line of <home>/changes.jsonl,
// signed as a session's record is (sign.go, <home>/changes.sigs), in every text mode, and never with a credential, an
// excerpt or a key's hash. The functions that write config.json, keys.json and an alert's status log here first, so no
// command can leave it out, and a change that cannot be logged is not made. One whose line cannot be signed is made, and the
// command says so: with a damaged key a person must still be able to make the guard stricter.
//
// The files stand beside sessions/, not in it: no session list, sweep or sync takes them for a session, and nothing here
// leaves the machine. As with the record, a signature shows that nobody without this home's key changed a line; the key is
// a file that the agent's own user can read.

// The kinds of a Change.
const (
	ChangeSettings = "settings"
	ChangeKeys     = "keys"
	ChangeAlert    = "alert"        // a credential was seen
	ChangeStatus   = "alert_status" // a person's word on an alert
)

// Change is one line of the log.
type Change struct {
	Sequence   int64     `json:"sequence"`
	At         time.Time `json:"at"`
	Kind       string    `json:"kind"`
	What       string    `json:"what"`
	Loosens    bool      `json:"loosens,omitempty"` // the guard refuses or shows less than before
	From       string    `json:"from"`              // command, page or hook
	Terminal   bool      `json:"terminal"`          // one of the command's own streams was a terminal
	ClaudeCode bool      `json:"claude_code"`       // it ran in Claude Code's environment ($CLAUDECODE)
	File       string    `json:"file,omitempty"`    // the settings file written, and the sha256 it has since ("" when it was not there)
	SHA256     string    `json:"sha256,omitempty"`
	AlertID    string    `json:"alert_id,omitempty"`
	SessionID  string    `json:"session_id,omitempty"`
	Blocked    bool      `json:"blocked,omitempty"`
	Outside    bool      `json:"outside,omitempty"` // seen before a change through onedroid: something else had written File since the log last did
}

// changesID stands where a session's id does in the signed lines. A session's id never holds a space.
const changesID = "the home's changes"

func (s Store) changesBase() string { return filepath.Join(s.Dir, "changes") }

// from is where a change comes from.
func (s Store) from() string { return cmp.Or(s.By, "command") }

// onTerminal: one of this process's streams is a terminal. The null device is a character device too, and none. A test
// replaces it.
var onTerminal = func() bool {
	null, nerr := os.Stat(os.DevNull)
	for _, f := range []*os.File{os.Stdin, os.Stdout, os.Stderr} {
		if fi, err := f.Stat(); err == nil && fi.Mode()&os.ModeCharDevice != 0 && !(nerr == nil && os.SameFile(fi, null)) {
			return true
		}
	}
	return false
}

// logChanges appends the changes to the log, signed.
func (s Store) logChanges(cs ...Change) error {
	if len(cs) == 0 {
		return nil
	}
	if err := safefile.Home(s.Dir); err != nil {
		return err
	}
	terminal, claude := onTerminal(), os.Getenv("CLAUDECODE") == "1"
	_, unsigned, err := s.appendTo(s.changesBase(), fileKey(changesID), len(cs), func(i int, seq int64) ([]byte, error) {
		c := cs[i]
		c.Sequence, c.From, c.Terminal, c.ClaudeCode = seq, s.from(), terminal, claude
		if c.At.IsZero() {
			c.At = time.Now()
		}
		c.At = c.At.UTC()
		return json.Marshal(c)
	}, nil, false)
	if err != nil {
		return fmt.Errorf("nothing was changed, because it could not be written to the log of changes: %w", err)
	}
	if unsigned != nil && s.from() == "command" {
		sayUnsigned(unsigned)
	}
	return nil
}

// Changes reads the log, oldest first. A line that is none is left out: VerifyChanges names it.
func Changes(s Store) ([]Change, error) {
	f, _, err := openRegular(s.changesBase() + ".jsonl")
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var out []Change
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 64<<10), maxLine)
	for sc.Scan() {
		var c Change
		if json.Unmarshal(sc.Bytes(), &c) == nil && c.Kind != "" {
			out = append(out, c)
		}
	}
	return out, sc.Err()
}

// VerifyChanges checks the log's signed lines, as VerifySession does a session's. A line is written first and signed then, so
// a fault counts only when it is still there while nobody writes.
func VerifyChanges(s Store) (v Verification, err error) {
	look := func() bool {
		v, err = VerifySession(s, Session{ID: changesID, File: s.changesBase() + ".jsonl"}, "")
		return err == nil && v.OK()
	}
	if !look() {
		s.whileNobodyLogs(func() { look() })
	}
	return v, err
}

// whileNobodyLogs calls look under the log's lock, and not at all when it cannot have that.
func (s Store) whileNobodyLogs(look func()) {
	if unlock, err := lock(s.changesBase()+".lock", lockWait, 5*time.Second); err == nil {
		defer unlock()
		look()
	}
}

// fileSHA is the sha256 of a file of the home, "" when it is not there or cannot be read.
func fileSHA(path string) string {
	b, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	return shaOf(b)
}

func shaOf(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

// LogChange logs a change of a setting that is not in config.json, before it is made.
func LogChange(s Store, session, what string, loosens bool) error {
	return s.logChanges(Change{Kind: ChangeSettings, What: what, Loosens: loosens, SessionID: session})
}

// writeLogged writes a settings file of the home after its change is in the log. c.What "" is no change: the file is
// written and nothing logged.
func (s Store) writeLogged(path string, b []byte, c Change) error {
	outside, err := s.editedOutside(path, c.Kind)
	if err != nil {
		return err
	}
	if c.What == "" && outside == nil {
		return writeAtomic(path, b)
	}
	before := fileSHA(path)
	c.File, c.SHA256 = filepath.Base(path), shaOf(b)
	var cs []Change
	if outside != nil {
		cs = append(cs, *outside)
		if c.What == "" {
			c.What = c.File + " written again, no setting changed"
		}
	}
	if err := s.logChanges(append(cs, c)...); err != nil {
		return err
	}
	err = writeAtomic(path, b)
	if err != nil {
		s.logChanges(Change{Kind: c.Kind, What: "not made, " + c.File + " could not be written: " + c.What, File: c.File, SHA256: before})
	}
	return err
}

// configChange is what c changes in the settings the home has now, each as "name: old -> new".
func configChange(s Store, c Config) Change {
	old := LoadConfig(s)
	was, is := settingsOf(old), settingsOf(c)
	names := map[string]bool{}
	for n := range was {
		names[n] = true
	}
	for n := range is {
		names[n] = true
	}
	var parts []string
	for n := range names {
		if a, b := cmp.Or(was[n], "not set"), cmp.Or(is[n], "not set"); a != b {
			parts = append(parts, n+": "+a+" -> "+b)
		}
	}
	slices.Sort(parts)
	what := strings.Join(parts, "; ")
	if what != "" && brokenConfig(s) != nil {
		what += " (config.json could not be read before)"
	}
	if redacted, err := Redactor(s); err == nil {
		what = redacted(what)
	}
	return Change{Kind: ChangeSettings, What: what, Loosens: c.loosens(old)}
}

// settingsOf is each setting as config.json names it, with its value as JSON.
func settingsOf(c Config) map[string]string {
	b, _ := json.Marshal(c)
	var raw map[string]json.RawMessage
	json.Unmarshal(b, &raw)
	out := map[string]string{}
	for n, v := range raw {
		out[n] = string(v)
	}
	return out
}

// keysChange is what kf changes in the registered keys, by label.
func keysChange(s Store, kf keyFile) Change {
	old, _ := loadKeys(s)
	was, is := map[string]string{}, map[string]string{}
	for _, k := range old.Keys {
		was[k.Label] = k.MAC
	}
	var parts []string
	loosens := false
	for _, k := range kf.Keys {
		is[k.Label] = k.MAC
		if mac, ok := was[k.Label]; !ok {
			parts = append(parts, "own key "+k.Label+" added")
		} else if mac != k.MAC {
			parts, loosens = append(parts, "own key "+k.Label+" replaced"), true // the value it had passes from now on
		}
	}
	for _, k := range old.Keys {
		if _, ok := is[k.Label]; !ok {
			parts, loosens = append(parts, "own key "+k.Label+" removed"), true
		}
	}
	return Change{Kind: ChangeKeys, What: strings.Join(parts, "; "), Loosens: loosens}
}

// raiseAlerts writes new alerts, to the log and to alerts.jsonl. A failure of one does not keep the other from it.
func raiseAlerts(s Store, as []Alert) error {
	cs := make([]Change, 0, len(as))
	for _, a := range as {
		rule := a.RuleID
		if a.FingerprintName != "" {
			rule += ":" + a.FingerprintName
		}
		what := "credential seen: " + rule + " in " + a.Source
		if a.ToolName != "" {
			what += " (" + a.ToolName + ")"
		}
		cs = append(cs, Change{At: a.OpenedAt, Kind: ChangeAlert, What: what, AlertID: a.AlertID, SessionID: a.SessionID, Blocked: a.Blocked})
	}
	s.By = "hook"
	return errors.Join(s.logChanges(cs...), appendAlerts(s, as))
}

// setStatus writes an alert group's new status, a line for each of its alerts, after it is in the log.
func setStatus(s Store, g AlertGroup, status string, at time.Time, lines []Alert) error {
	rule := g.RuleID
	if g.FingerprintName != "" {
		rule += ":" + g.FingerprintName
	}
	if err := s.logChanges(Change{At: at, Kind: ChangeStatus, AlertID: g.AlertID, SessionID: g.SessionID, Loosens: status == "false_positive",
		What: "alert " + g.AlertID[:min(8, len(g.AlertID))] + " (" + rule + "): " + g.Status + " -> " + status}); err != nil {
		return err
	}
	return appendAlerts(s, lines)
}

// MissingAlerts are the credentials the log says were seen and alerts.jsonl does not hold.
func MissingAlerts(s Store) ([]Change, error) {
	cs, err := Changes(s)
	if err != nil || len(cs) == 0 {
		return nil, err
	}
	gone, _, err := s.goneAlerts(cs)
	return gone, err
}

// goneAlerts are the credentials of cs that alerts.jsonl does not hold, and what it holds. An alert is logged first and
// written then, after a wait of up to lockWait for the file's lock, so one that was seen just now gets the time for it. cs
// stays the log as it was read before: what was logged since is no loss.
func (s Store) goneAlerts(cs []Change) (gone []Change, as []Alert, err error) {
	for end := time.Now().Add(lockWait + time.Second); ; time.Sleep(50 * time.Millisecond) {
		if as, err = Alerts(s); err != nil {
			return nil, nil, err
		}
		gone = missingAlerts(cs, as)
		if time.Now().After(end) || !slices.ContainsFunc(gone, func(c Change) bool { return time.Since(c.At) < 10*time.Second }) {
			return gone, as, nil
		}
	}
}

func missingAlerts(cs []Change, as []Alert) []Change {
	have := map[string]bool{}
	for _, a := range as {
		have[a.AlertID] = true
	}
	return slices.DeleteFunc(slices.Clone(cs), func(c Change) bool { return c.Kind != ChangeAlert || have[c.AlertID] })
}

// unloggedStatus counts the alerts whose status was set since the log began and is not in it. An alert is written open, so
// another word in its first line was put there by something else.
func unloggedStatus(cs []Change, as []Alert) int {
	logged := map[int64]bool{}
	for _, c := range cs {
		if c.Kind == ChangeStatus {
			logged[c.At.UnixNano()] = true
		}
	}
	n := 0
	for _, a := range as {
		if a.ChangedAt != nil && a.ChangedAt.After(cs[0].At) && !logged[a.ChangedAt.UnixNano()] ||
			a.ChangedAt == nil && a.Status != "open" && !a.OpenedAt.Before(cs[0].At) {
			n++
		}
	}
	return n
}

// checkHome looks at the home's own files. The page asks every few seconds (write is false), and checking every signature
// takes longer with every line, so only `onedroid doctor` compares the home with its log.
func checkHome(s Store, only string, now time.Time, write bool, add func(sev, session, text string)) {
	checkStoreFiles(s, only, add)
	if only == "" && write {
		if _, problem, err := KeyChanges(s); err == nil && problem != "" {
			add("problem", "", problem+", so what an earlier signing key signed may not verify.")
		}
		checkNextKey(s, add)
		checkChanges(s, now, add)
	}
}

// notAsLogged are the settings files that are not as the log last had them. A change is logged first and written then, so a
// difference counts only when it is still there under the lock.
func (s Store) notAsLogged(cs []Change) []string {
	differ := func(cs []Change) (names []string) {
		last := map[string]string{}
		for _, c := range cs {
			if c.File != "" {
				last[c.File] = c.SHA256
			}
		}
		for _, p := range []string{configPath(s), keysPath(s)} {
			if want, ok := last[filepath.Base(p)]; ok && want != fileSHA(p) {
				names = append(names, filepath.Base(p))
			}
		}
		return names
	}
	names := differ(cs)
	if len(names) == 0 {
		return nil
	}
	unlock, err := s.lockSettings()
	if err != nil {
		return names
	}
	defer unlock()
	if cs, err = Changes(s); err != nil {
		return names
	}
	return differ(cs)
}

// checkChanges compares the home with its log. A home without one, from before the kit kept it, has nothing to compare.
func checkChanges(s Store, now time.Time, add func(sev, session, text string)) {
	const see = " `onedroid changes` lists the changes made through onedroid."
	cs, err := Changes(s)
	if err != nil {
		add("problem", "", "the log of changes (changes.jsonl, `onedroid changes`) could not be read: "+errClass(err))
		return
	}
	if lost := LostChanges(s); lost != "" {
		add("problem", "", "the log of changes is not as onedroid wrote it: "+lost+"."+see)
	}
	if len(cs) == 0 {
		return
	}
	if v, err := VerifyChanges(s); err != nil || !v.OK() {
		why := "its signature file cannot be checked"
		if err == nil {
			why = v.Problems[0]
		}
		add("problem", "", "the log of changes is not as onedroid wrote it: "+why+"."+see+" To begin a new log, move changes.jsonl, changes.sigs and changes.seq out of "+s.Dir+".")
	}
	for _, name := range s.notAsLogged(cs) {
		add("note", "", name+" is not as onedroid last wrote it: something else changed or removed it, or an older onedroid did."+see)
	}
	if gone, as, err := s.goneAlerts(cs); err == nil {
		if len(gone) > 0 {
			add("note", "", fmt.Sprintf("%d alert(s) in the log are gone from alerts.jsonl; the last: %s, %s.", len(gone), gone[len(gone)-1].What, gone[len(gone)-1].At.Local().Format("2006-01-02 15:04"))+see)
		}
		n := unloggedStatus(cs, as)
		if n > 0 { // a status is logged first too, so the log as it is now has the one of every alert just read
			if now, err := Changes(s); err == nil && len(now) > 0 {
				n = unloggedStatus(now, as)
			}
		}
		if n > 0 {
			add("note", "", fmt.Sprintf("%d alert(s) got a status that is not in the log: something else wrote it, or an older onedroid did.", n)+see)
		}
	}
	var loose, outside []Change
	for _, c := range cs {
		if c.Outside && now.Sub(c.At) < 30*24*time.Hour {
			outside = append(outside, c)
		}
		if c.Loosens && !c.Terminal && now.Sub(c.At) < 30*24*time.Hour {
			loose = append(loose, c)
		}
	}
	if n := len(outside); n > 0 {
		add("note", "", fmt.Sprintf("%d time(s) in the last 30 days a settings file had been written by something other than onedroid; the last, found %s: %s.", n, outside[n-1].At.Local().Format("2006-01-02 15:04"), outside[n-1].What)+see)
	}
	if len(loose) > 0 {
		add("note", "", fmt.Sprintf("%d change(s) of the last 30 days that make the guard refuse or show less were made without a terminal; the last: %s.", len(loose), loose[len(loose)-1].What)+see)
	}
}
