// SPDX-License-Identifier: Apache-2.0

package recorder

import (
	"bytes"
	"crypto/ed25519"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/OneDro1d/onedroid-indie/claimrecord"
	"github.com/OneDro1d/onedroid-indie/internal/passlist"
	"github.com/OneDro1d/onedroid-indie/internal/safefile"
)

// signingkeys.go: `onedroid key rotate` puts a new signing key in the place of the home's own. The earlier one is deleted,
// and what it signed must still verify, but nothing that somebody signs with a copy of it from then on. So the change is
// one line of <home>/signing-keys.jsonl, signed with both keys, that names the last signed line of every session and of the
// log of changes. A signed line holds the hash of the one before it (sign.go), so that one hash stands for all lines up to
// there: a line of an earlier key counts up to the one named for its session, and no further.
//
// Hooks of running sessions sign at the same time. The new key stands beside the present one while the change is made, and
// an append waits for that file to go (lockAppend). When the command is stopped halfway, the present key stays in force until
// the line is written, and the next append or the next change finishes or drops it. One that neither can finish nor drop holds
// up no hook: a session that is not recorded is worse than a change that has to be made again. What is signed meanwhile is
// signed with the earlier key, after the lines that the change names, so such a change is dropped, never finished.

// takeNext puts the next key in its place; a test has it fail.
var takeNext = passlist.TakeNext

// SigningKeysName is the list of the key changes.
const SigningKeysName = "signing-keys.jsonl"

const (
	keyChangeNamespace = "onedroid-key-change"
	keyChangeFormat    = "onedroid-key-change/1"
)

// KeyReplaced is what the log of changes says of a change of the key.
const KeyReplaced = "the home's signing key was replaced (`onedroid key` lists the earlier ones)"

// How long a change may keep the hooks waiting, and when one that is still there was stopped halfway. The first is far
// shorter, so that no change that still runs is taken for a stopped one. settleWait is how long an append tries to finish or
// drop a stopped one before it goes on without that. A test changes them.
var (
	keyChangeHold  = 5 * time.Second
	keyChangeStale = 15 * time.Second
	settleWait     = time.Second
)

// keyChangeLine is one line of the list.
type keyChangeLine struct {
	Line string `json:"line"`
	Old  string `json:"old_signature"`
	New  string `json:"new_signature"`
	// Last is, for each file of signed lines (by fileKey), the sha256 of its last line at the change. Line holds its hash.
	Last map[string]string `json:"last"`
}

// KeyChange is a change of the home's signing key.
type KeyChange struct {
	At       time.Time `json:"at"`
	Old      string    `json:"old"` // public keys, "ssh-ed25519 <base64>"
	New      string    `json:"new"`
	last     map[string]string
	textHash string
}

var reKeyChange = regexp.MustCompile(`^` + regexp.QuoteMeta(keyChangeFormat) + ` at=(\S+) old=(\S+) new=(\S+) last=sha256:([0-9a-f]{64}) prev=sha256:([0-9a-f]{64})$`)

func keyChangeText(at time.Time, old, new string, last map[string]string, prev string) string {
	b, _ := json.Marshal(last) // its keys are sorted
	return fmt.Sprintf("%s at=%s old=%s new=%s last=sha256:%s prev=sha256:%s", keyChangeFormat, at.UTC().Format(time.RFC3339),
		strings.TrimPrefix(old, "ssh-ed25519 "), strings.TrimPrefix(new, "ssh-ed25519 "), shaOf(b), prev)
}

// readKeyChanges reads the list up to its first line that does not hold, and says why that one does not.
func (s Store) readKeyChanges() (cs []KeyChange, problem string, err error) {
	b, err := os.ReadFile(filepath.Join(s.Dir, SigningKeysName))
	if errors.Is(err, os.ErrNotExist) {
		return nil, "", nil
	}
	if err != nil {
		return nil, "", err
	}
	for i, raw := range bytes.Split(bytes.TrimSpace(b), []byte("\n")) {
		c, why := readKeyChange(raw, cs)
		if why != "" {
			return cs, fmt.Sprintf("line %d of %s %s", i+1, SigningKeysName, why), nil
		}
		cs = append(cs, c)
	}
	return cs, "", nil
}

func readKeyChange(raw []byte, before []KeyChange) (c KeyChange, why string) {
	var l keyChangeLine
	if json.Unmarshal(raw, &l) != nil {
		return c, "is no change of a key"
	}
	m := reKeyChange.FindStringSubmatch(l.Line)
	if m == nil {
		return c, "is not in the " + keyChangeFormat + " form"
	}
	at, err := time.Parse(time.RFC3339, m[1])
	if err != nil {
		return c, "has no time"
	}
	c = KeyChange{At: at, Old: "ssh-ed25519 " + m[2], New: "ssh-ed25519 " + m[3], last: l.Last, textHash: shaOf([]byte(l.Line))}
	prev := zeroPrev
	if n := len(before); n > 0 {
		prev = before[n-1].textHash
		if before[n-1].New != c.Old {
			return c, "replaces another key than the one before it brought"
		}
	}
	used := slices.ContainsFunc(before, func(b KeyChange) bool { return b.Old == c.New })
	last, _ := json.Marshal(l.Last)
	switch {
	case m[5] != prev:
		return c, "does not follow the one before it"
	case shaOf(last) != m[4]:
		return c, "was changed: it names other last lines than it was signed for"
	case used || c.Old == c.New:
		return c, "brings a key back"
	case claimrecord.VerifySSH(c.Old, keyChangeNamespace, []byte(l.Line), []byte(l.Old)) != nil:
		return c, "is not signed with the earlier key"
	case claimrecord.VerifySSH(c.New, keyChangeNamespace, []byte(l.Line), []byte(l.New)) != nil:
		return c, "is not signed with the new key"
	}
	return c, ""
}

// signers are the keys that this home's signed lines may have: the present one, and each earlier one up to the last line it
// signed in a file. problem is why the list of changes is not used, or not all of it.
type signers struct {
	present string
	past    []KeyChange
	problem string
	// unfinished is the key that the list's last line brings while the home still has the one before it, "" when there is none.
	unfinished string
}

func (s Store) signers() (signers, error) {
	key, err := homePublicKey(s)
	if err != nil {
		return signers{}, err
	}
	g := signers{present: key}
	g.past, g.problem, err = s.readKeyChanges()
	if err != nil {
		g.problem = SigningKeysName + " cannot be read: " + errClass(err)
	}
	n := len(g.past)
	if n > 0 && g.past[n-1].New != key && g.past[n-1].Old == key {
		n-- // stopped halfway: the key it was to replace is still in force
		g.unfinished = g.past[n].New
		g.past = g.past[:n]
	}
	if n > 0 && g.past[n-1].New != key { // the present key vouches for the list, so a list of another key says nothing
		g.past = nil
		if g.problem == "" {
			g.problem = SigningKeysName + " ends with another key than this home has now"
		}
	}
	return g, nil
}

// own says for each signed line of a file whether its key is the one that signed for this home there. keys and sums are the
// lines' keys and the sha256 of their texts, in the file's order.
func (g signers) own(file string, keys, sums []string) []bool {
	ok := make([]bool, len(keys))
	from := 0
	mark := func(to int, key string) {
		for ; from < to; from++ {
			ok[from] = keys[from] == key
		}
	}
	for _, c := range g.past {
		if last, has := c.last[file]; has {
			if i := slices.Index(sums[from:], last); i >= 0 {
				mark(from+i+1, c.Old)
			}
		}
	}
	mark(len(keys), g.present)
	return ok
}

// ownLines is own for the lines of a .sigs file, the empty ones left out: whether line i, which has this key, counts. A home
// that never replaced its key does not read the file twice for it: that happens at the end of every turn.
func (g signers) ownLines(file string, sigs []byte) func(i int, key string) bool {
	if len(g.past) == 0 {
		return func(_ int, key string) bool { return key == g.present }
	}
	var keys, sums []string
	eachLine(sigs, func(_, _ int64, raw []byte) {
		if len(raw) == 0 {
			return
		}
		var l SigLine
		json.Unmarshal(raw, &l) // a line that is none has no key, and no key is ever ""
		keys, sums = append(keys, l.Key), append(sums, shaOf([]byte(l.Line)))
	})
	own := g.own(file, keys, sums)
	return func(i int, _ string) bool { return own[i] }
}

// notOwn says why a line of key does not count.
func (g signers) notOwn(key string) string {
	for _, c := range g.past {
		if c.Old == key {
			return fmt.Sprintf("signed by %s, which this home replaced on %s, and not among the lines it had signed by then", key, c.At.Local().Format("2006-01-02 15:04"))
		}
	}
	if key == g.present {
		return fmt.Sprintf("signed by %s, a key that this home got only after this line", key)
	}
	return fmt.Sprintf("signed by %s, not the expected key %s", key, g.present)
}

// KeyChanges are the changes of this home's signing key, oldest first. problem says what is wrong with the list, "" when
// nothing is.
func KeyChanges(s Store) (cs []KeyChange, problem string, err error) {
	g, err := s.checkedSigners()
	if err != nil || g.problem != "" || len(g.past) > 0 || g.unfinished != "" {
		return g.past, g.problem, err
	}
	if _, err := os.Lstat(filepath.Join(s.Dir, SigningKeysName)); errors.Is(err, os.ErrNotExist) {
		if log, err := Changes(s); err == nil && slices.ContainsFunc(log, func(c Change) bool { return c.What == KeyReplaced }) {
			return nil, SigningKeysName + " is gone, though the log of changes says that this home's signing key was replaced", nil
		}
	}
	return nil, "", nil
}

// checkedSigners are the signers, with a fault that is too slow to look for at the end of every turn: a key that the list
// says was replaced is in force again, a backup's say. The one that replaced it signed lines here, and the next change would
// write over the only line that names it.
func (s Store) checkedSigners() (g signers, err error) {
	for range 3 {
		if g, err = s.signers(); err != nil || g.unfinished == "" || g.problem != "" || !s.signedHere(g.unfinished) {
			return g, err
		}
		if key, err := homePublicKey(s); err == nil && key == g.present { // else the change ended while this looked
			g.problem = fmt.Sprintf("%s says that this home's signing key was replaced by %s, which signed lines here, and the home has the earlier one again", SigningKeysName, g.unfinished)
			return g, nil
		}
	}
	return g, nil
}

// signedHere says whether a signed line of this home names the key. A file that cannot be read says nothing.
func (s Store) signedHere(key string) bool {
	paths, _ := filepath.Glob(filepath.Join(s.sessions(), "*.sigs"))
	return slices.ContainsFunc(append(paths, s.changesBase()+".sigs"), func(p string) bool {
		b, err := os.ReadFile(p)
		found := false
		if err == nil && bytes.Contains(b, []byte(strings.TrimPrefix(key, "ssh-ed25519 "))) {
			eachLine(b, func(_, _ int64, raw []byte) {
				var l SigLine
				found = found || json.Unmarshal(raw, &l) == nil && l.Key == key
			})
		}
		return found
	})
}

// EverOwnKey says whether key ("ssh-ed25519 <base64>") is this home's signing key or was: the present one, one that any line
// of the list names, sound or not, or one that signed a line here, since the list can be deleted.
func EverOwnKey(s Store, key string) bool {
	if now, err := homePublicKey(s); err == nil && now == key {
		return true
	}
	b, _ := os.ReadFile(filepath.Join(s.Dir, SigningKeysName))
	for _, raw := range bytes.Split(b, []byte("\n")) {
		var l keyChangeLine
		if json.Unmarshal(raw, &l) == nil {
			if m := reKeyChange.FindStringSubmatch(l.Line); m != nil && (key == "ssh-ed25519 "+m[2] || key == "ssh-ed25519 "+m[3]) {
				return true
			}
		}
	}
	return s.signedHere(key)
}

// ---------- the change ----------

// RotateKey replaces the home's signing key.
func RotateKey(s Store, now time.Time) (c KeyChange, err error) {
	if err := safefile.Home(s.Dir); err != nil {
		return c, err
	}
	if _, err := homePublicKey(s); err != nil {
		return c, fmt.Errorf("this home has no signing key that can be replaced: %w", err)
	}
	s.settleKeyChange()
	refused := func(problem string) error {
		return fmt.Errorf("nothing was changed: %s. Move %s out of %s and run this again; what earlier keys signed then no longer verifies with this home's key", problem, SigningKeysName, s.Dir)
	}
	if g, err := s.checkedSigners(); err != nil {
		return c, err
	} else if g.problem != "" {
		return c, refused(g.problem)
	}
	seen := map[string]lastSigned{}
	if _, err := s.lastLines(seen); err != nil { // read once before any hook has to wait
		return c, err
	}
	next, err := passlist.MakeNext(s.Dir)
	if err != nil && s.nextKey() == nextNoFile { // Windows says of a folder that it is one, not that it exists
		return c, fmt.Errorf("nothing was changed: %s", noFileText(s))
	}
	if errors.Is(err, os.ErrExist) {
		return c, errors.New("nothing was changed: another command is changing the key, or was stopped halfway; try again in half a minute")
	}
	if err != nil {
		return c, err
	}
	start, listed := time.Now(), false
	defer func() {
		if !listed {
			os.Remove(filepath.Join(s.Dir, passlist.NextKeyFile))
		}
	}()
	if err := s.appendsOver(start.Add(keyChangeHold), ""); err != nil {
		return c, err
	}
	g, err := s.signers()
	if err != nil {
		return c, err
	}
	if g.problem != "" {
		return c, refused(g.problem)
	}
	old, _, err := passlist.LoadOrCreateKey(s.Dir)
	if err != nil {
		return c, err
	}
	last, err := s.lastLines(seen)
	if err != nil {
		return c, err
	}
	prev := zeroPrev
	if n := len(g.past); n > 0 {
		prev = g.past[n-1].textHash
	}
	c = KeyChange{At: now, Old: g.present, New: claimrecord.AuthorizedKey(next.Private().Public().(ed25519.PublicKey))}
	text := keyChangeText(now, c.Old, c.New, last, prev)
	line, err := json.Marshal(keyChangeLine{Line: text, Last: last,
		Old: string(claimrecord.SignSSH(old.Private(), keyChangeNamespace, []byte(text))),
		New: string(claimrecord.SignSSH(next.Private(), keyChangeNamespace, []byte(text)))})
	if err != nil {
		return c, err
	}
	list, err := s.keptChanges(len(g.past))
	if err != nil {
		return c, err
	}
	if time.Since(start) > keyChangeHold { // a machine that slept: a hook may be about to drop this change
		return c, errors.New("nothing was changed: it took too long, and the hooks of running sessions wait for it; try again")
	}
	if err := writeAtomic(filepath.Join(s.Dir, SigningKeysName), append(append(list, line...), '\n')); err != nil {
		return c, err
	}
	listed = true // from here the next key is finished, never dropped
	if err := takeNext(s.Dir); err != nil {
		if key, kerr := homePublicKey(s); kerr == nil && key == c.New {
			return c, nil // a hook finished it first
		}
		if s.nextKey() == nextNone { // a hook dropped the new key, after the clock was put forward say, so the line names a key that nobody has
			return c, errors.Join(errors.New("nothing was changed: the new key was gone before it could take the earlier one's place; try again"), s.writeChanges(list))
		}
		return c, fmt.Errorf("the new key could not take the earlier one's place yet, which stays in force. The next hook finishes this change, or drops it when it cannot either; `onedroid key` says which key is in force then: %w", err)
	}
	return c, nil
}

// writeChanges writes the list as it was before a change, which is no list when there was none.
func (s Store) writeChanges(list []byte) error {
	path := filepath.Join(s.Dir, SigningKeysName)
	if len(list) == 0 {
		return os.Remove(path)
	}
	return writeAtomic(path, list)
}

// keptChanges are the first n lines of the list as they stand; one after them was stopped halfway.
func (s Store) keptChanges(n int) ([]byte, error) {
	if n == 0 {
		return nil, nil
	}
	b, err := os.ReadFile(filepath.Join(s.Dir, SigningKeysName))
	if err != nil {
		return nil, err
	}
	lines := bytes.Split(bytes.TrimSpace(b), []byte("\n"))
	if len(lines) < n {
		return nil, errors.New(SigningKeysName + " changed while it was read")
	}
	return append(bytes.Join(lines[:n], []byte("\n")), '\n'), nil
}

// lastSigned is the last signed line of a file of a given size and time.
type lastSigned struct {
	size int64
	at   time.Time
	sum  string
}

// lastLines is the hash of the last signed line of every session and of the log of changes, by fileKey. seen holds what an
// earlier call read; a file that has not changed since is not read again.
func (s Store) lastLines(seen map[string]lastSigned) (map[string]string, error) {
	paths, err := filepath.Glob(filepath.Join(s.sessions(), "*.sigs"))
	if err != nil {
		return nil, err
	}
	out := map[string]string{}
	for _, p := range append(paths, s.changesBase()+".sigs") {
		fi, err := os.Stat(p)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, err
		}
		l, had := seen[p]
		if !had || l.size != fi.Size() || !l.at.Equal(fi.ModTime()) {
			l = lastSigned{size: fi.Size(), at: fi.ModTime()}
			if l.sum, err = lastSigPrev(p); err != nil {
				if l.sum, err = lastWholeSig(p); err != nil {
					return nil, err
				}
			}
			seen[p] = l
		}
		if l.sum != zeroPrev {
			name := strings.TrimSuffix(filepath.Base(p), ".sigs")
			if p == s.changesBase()+".sigs" {
				name = fileKey(changesID)
			}
			out[name] = l.sum
		}
	}
	return out, nil
}

// lastWholeSig is lastSigPrev for a file whose last line is none, a torn one say: the lines before it still count.
func lastWholeSig(path string) (string, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	sum := zeroPrev
	eachLine(b, func(_, _ int64, raw []byte) {
		var l SigLine
		if json.Unmarshal(raw, &l) == nil && l.Line != "" {
			sum = shaOf([]byte(l.Line))
		}
	})
	return sum, nil
}

// ---------- hooks that sign at the same time ----------

// lockAppend takes the lock of a file of signed lines while no change of the key is under way. An append makes its lock and
// looks for the next key then; a change makes the next key and looks for locks then. So one of the two sees the other.
func (s Store) lockAppend(base string) (func(), error) {
	var stopped time.Time // since when this append tries to settle a stopped change
	for end := time.Now().Add(keyChangeHold + keyChangeStale + lockWait); ; time.Sleep(5 * time.Millisecond) {
		unlock, err := lock(base+".lock", lockWait, 5*time.Second)
		if err != nil {
			return nil, err
		}
		state := s.nextKey()
		if state == nextNone || state == nextNoFile || state == nextStopped && !stopped.IsZero() && time.Since(stopped) >= settleWait {
			return unlock, nil
		}
		unlock()
		if state == nextStopped {
			if stopped.IsZero() {
				stopped = time.Now()
			}
			s.settleKeyChange()
		} else if time.Now().After(end) {
			return nil, errors.New("the signing key is being replaced")
		}
	}
}

// nextState is what stands where the next key does while the key changes.
type nextState int

const (
	nextNone     nextState = iota
	nextUnderWay           // a change that runs, or one that was stopped a moment ago
	nextStopped            // one that was stopped halfway
	nextNoFile             // something that no change of ours puts there
)

func (s Store) nextKey() nextState {
	fi, err := os.Lstat(filepath.Join(s.Dir, passlist.NextKeyFile))
	if err != nil {
		return nextNone
	}
	if !fi.Mode().IsRegular() {
		return nextNoFile
	}
	// One from the future was made before the clock was put right: no change runs that long.
	if age := time.Since(fi.ModTime()); age > keyChangeStale || age < -keyChangeHold {
		return nextStopped
	}
	return nextUnderWay
}

func (s Store) keyChanging() bool { return s.nextKey() != nextNone }

func noFileText(s Store) string {
	return fmt.Sprintf("%s is no file, so nothing of onedroid's. Move it away: until then the signing key cannot be replaced", filepath.Join(s.Dir, passlist.NextKeyFile))
}

// checkNextKey names what a change of the key left behind. Hooks go on without it.
func checkNextKey(s Store, add func(sev, session, text string)) {
	switch s.nextKey() {
	case nextNoFile:
		add("problem", "", noFileText(s)+".")
	case nextStopped:
		add("note", "", "a change of the signing key was stopped halfway ("+filepath.Join(s.Dir, passlist.NextKeyFile)+"). The next hook finishes or drops it. When this note stays, it could not: the file, or "+SigningKeysName+" beside it, cannot be read or replaced.")
	}
}

// appendsOver waits until no append holds a lock; own is one that the caller holds. One older than 5 s is a crashed writer's
// (appendTo).
func (s Store) appendsOver(end time.Time, own string) error {
	for {
		locks, err := filepath.Glob(filepath.Join(s.sessions(), "*.lock"))
		if err != nil {
			return err
		}
		if !slices.ContainsFunc(append(locks, s.changesBase()+".lock"), func(p string) bool {
			fi, err := os.Lstat(p)
			return err == nil && p != own && time.Since(fi.ModTime()) <= 5*time.Second
		}) {
			return nil
		}
		if time.Now().After(end) {
			return errors.New("nothing was changed: a session is writing its record all the time; try again")
		}
		time.Sleep(2 * time.Millisecond)
	}
}

// settleKeyChange finishes a change that was stopped halfway, or drops it. It is finished when its line is written, nothing was
// signed since, and the next key can take its place. Else it is dropped, which is always right: nobody has signed with the new
// key, and a line that names a key the home never got says nothing (signers), and the next change writes over it.
func (s Store) settleKeyChange() {
	path := filepath.Join(s.Dir, passlist.NextKeyFile)
	if s.nextKey() != nextStopped {
		return
	}
	// One at a time: a second one could take the next key of a change that began after the first one was done.
	own := s.changesBase() + ".lock"
	unlock, err := lock(own, settleWait, 5*time.Second)
	if err != nil {
		return
	}
	defer unlock()
	if s.nextKey() != nextStopped {
		return
	}
	next, err := passlist.Next(s.Dir)
	if err == nil {
		cs, _, cerr := s.readKeyChanges()
		if cerr != nil {
			return // it may be the only copy of a key that the list names
		}
		if n := len(cs); n > 0 && cs[n-1].New == claimrecord.AuthorizedKey(next.Private().Public().(ed25519.PublicKey)) {
			if key, kerr := homePublicKey(s); kerr == nil && key == cs[n-1].Old && s.nothingSignedSince(cs[n-1], own) && takeNext(s.Dir) == nil {
				return
			}
		}
	}
	os.Remove(path)
}

// nothingSignedSince says whether the lines that a stopped change names are still the last ones. From here on appends wait, as
// they do for a change that runs, and those that did not wait for the stopped one are over.
func (s Store) nothingSignedSince(c KeyChange, own string) bool {
	now := time.Now()
	if os.Chtimes(filepath.Join(s.Dir, passlist.NextKeyFile), now, now) != nil || s.appendsOver(now.Add(settleWait), own) != nil {
		return false
	}
	last, err := s.lastLines(map[string]lastSigned{})
	if err != nil {
		return false
	}
	for file, sum := range last { // a session that was deleted since is no line
		if c.last[file] != sum {
			return false
		}
	}
	return true
}
