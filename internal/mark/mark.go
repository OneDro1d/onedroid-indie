// Package mark keeps Valor's per-worktree state in <git dir>/valor/ (the main checkout's
// .git/valor/, a linked worktree's .git/worktrees/<name>/valor/). Numbers, folders and ids
// only; never text.
//
//	mark.json        the mark: the transcript reading state (a byte offset per file) from
//	                 which spend is "not in a commit yet". post-commit moves it.
//	pending.json     what prepare-commit-msg wrote for a commit attempt, with its id; the
//	                 mark moves only when post-commit finds that commit.
//	commits/<sha>    each commit's start: the reading state its range began at (an amend
//	                 counts from its commit's own start).
//	scan.json        a resumable scan from the mark (or a commit's start): progress kept when
//	                 the time budget runs out, so the next run goes on from there. Never in a
//	                 commit until a scan completes.
//	behind.json      the last hook ran out of time: its spend is pending.
//	lost.json        Valor lines a rewrite dropped (post-rewrite) or the author removed.
//	backfill.json    `onedroid init --backfill`: past spend, local-only estimates.
//	clock.json       the commit in progress: when it began and its deadline (one time budget
//	                 per commit, shared by its hooks).
//	resets.json      times the mark was unreadable and set again (spend not counted).
package mark

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/OneDro1d/onedroid-indie/internal/gitx"
	"github.com/OneDro1d/onedroid-indie/internal/transcript"
	"github.com/OneDro1d/onedroid-indie/internal/valorline"
)

const (
	markName     = "mark.json"
	pendingName  = "pending.json"
	scanName     = "scan.json"
	behindName   = "behind.json"
	lostName     = "lost.json"
	backfillName = "backfill.json"
	clockName    = "clock.json"
	resetsName   = "resets.json"
	commitsDir   = "commits"
	version      = 2
	// keptCommits bounds how many commit starts are kept (an amend needs only recent ones).
	keptCommits = 40
)

// Dir is the worktree's own Valor folder.
func Dir(worktree string) (string, error) {
	return gitx.Run(worktree, "rev-parse", "--path-format=absolute", "--git-path", "valor")
}

// ErrNone: no mark has been set in this worktree.
var ErrNone = errors.New("no Valor mark in this worktree")

// Mark is where unattributed spend starts: the reading state (a byte offset per transcript),
// when it was last moved, and Origin, when Valor started in this worktree (lines stamped
// before it are never counted; the offsets decide everything after).
type Mark struct {
	Version int               `json:"version"`
	At      time.Time         `json:"at"`
	Origin  time.Time         `json:"origin"`
	SetBy   string            `json:"set_by"`
	Store   *transcript.Store `json:"store"`
}

// Read reads the mark. A step-1a mark (a time, no reading state) reads with an empty store.
func Read(dir string) (Mark, error) {
	var m Mark
	err := readJSON(filepath.Join(dir, markName), &m)
	if os.IsNotExist(err) {
		return Mark{}, ErrNone
	}
	if err != nil || m.At.IsZero() {
		return Mark{}, fmt.Errorf("%w: %s", ErrUnreadable, filepath.Join(dir, markName))
	}
	if m.Store == nil || m.Store.Files == nil {
		m.Store = transcript.NewStore()
	}
	if m.Origin.IsZero() {
		m.Origin = m.At
	}
	return m, nil
}

// Write saves the mark.
func Write(dir string, m Mark) error {
	m.Version = version
	return writeJSON(filepath.Join(dir, markName), m)
}

// AtEnd is a reading state with every transcript under roots at its current end (as
// `onedroid init` sets the offsets to the end of each file, so the first commit does not scan
// the past).
func AtEnd(roots []string) *transcript.Store {
	s := transcript.NewStore()
	for _, r := range roots {
		for _, f := range transcript.List(r) {
			size := f.Size
			if !f.Stat {
				st, err := os.Stat(f.Path)
				if err != nil {
					continue
				}
				size = st.Size()
			}
			s.Files[f.Path] = &transcript.FileState{Offset: size, Size: size}
		}
	}
	return s
}

// SetIfNone sets the mark at now with every transcript at its end when there is none, and
// answers the mark in force (a step-1a mark with no reading state gets one).
// An unreadable mark is not "none": it is answered as ErrUnreadable and left in place, so
// nothing resets it without saying so (ResetUnreadable).
func SetIfNone(dir, by string, now time.Time, roots []string) (Mark, bool, error) {
	m, err := Read(dir)
	if err == nil {
		if len(m.Store.Files) == 0 {
			m.Store = AtEnd(roots)
			return m, false, Write(dir, m)
		}
		return m, false, nil
	}
	if errors.Is(err, ErrUnreadable) {
		return Mark{}, false, err
	}
	at := now.UTC().Truncate(time.Second)
	m = Mark{At: at, Origin: at, SetBy: by, Store: AtEnd(roots)}
	return m, true, Write(dir, m)
}

// ---------- the tally of a range ----------

// Tally is what a range holds for one checkout: its share per price key and per day (prices
// are dated), the rest, and what the ticket fallback needs. Numbers and paths only.
type Tally struct {
	ByModel  map[string]transcript.Tokens            `json:"by_model"`
	ByDay    map[string]map[string]transcript.Tokens `json:"by_day"`
	Messages int                                     `json:"messages"`
	Others   transcript.Tokens                       `json:"others"`  // other checkouts' shares
	Unowned  transcript.Tokens                       `json:"unowned"` // no owner at all
	ByRule   map[string]int64                        `json:"by_rule"` // this checkout's tokens by deciding rule
	Sessions map[string]int64                        `json:"sessions"`
	Skips    transcript.Skips                        `json:"skips"`
}

// NewTally is an empty tally.
func NewTally() *Tally {
	return &Tally{ByModel: map[string]transcript.Tokens{}, ByDay: map[string]map[string]transcript.Tokens{}, ByRule: map[string]int64{}, Sessions: map[string]int64{}}
}

// Add counts one message's share.
func (t *Tally) Add(key, day, rule, session string, tok transcript.Tokens, counted bool) {
	v := t.ByModel[key]
	v.Add(tok)
	t.ByModel[key] = v
	if t.ByDay[day] == nil {
		t.ByDay[day] = map[string]transcript.Tokens{}
	}
	d := t.ByDay[day][key]
	d.Add(tok)
	t.ByDay[day][key] = d
	t.ByRule[rule] += tok.Total()
	if session != "" {
		t.Sessions[session] += tok.Total()
	}
	if counted {
		t.Messages++
	}
}

// Total is every token of this checkout's share.
func (t *Tally) Total() int64 {
	var n int64
	for _, v := range t.ByModel {
		n += v.Total()
	}
	return n
}

// TopSession is the session (its main transcript) that gave the most tokens, or "".
func (t *Tally) TopSession() string {
	best, n := "", int64(-1)
	keys := make([]string, 0, len(t.Sessions))
	for k := range t.Sessions {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		if t.Sessions[k] > n {
			best, n = k, t.Sessions[k]
		}
	}
	return best
}

// ---------- pending ----------

// Pending is a commit attempt: what prepare-commit-msg computed and wrote.
type Pending struct {
	ID         string            `json:"id"`
	Created    time.Time         `json:"created"`
	HeadBefore string            `json:"head_before"` // HEAD when the attempt began ("" on an unborn branch)
	Amend      bool              `json:"amend"`
	AmendOf    string            `json:"amend_of,omitempty"` // the commit amended, when its start is known
	StartFrom  string            `json:"start_from"`         // "mark" or the sha whose start the range began at
	StartAt    time.Time         `json:"start_at"`
	Store      *transcript.Store `json:"store"` // the reading state at the end of the range
	Lines      []valorline.Line  `json:"lines"`
	Ticket     string            `json:"ticket,omitempty"`
	TicketFrom string            `json:"ticket_from,omitempty"`
	Inserted   bool              `json:"inserted"` // the lines are in the message file
}

// ReadPending reads the pending attempt, or nil.
func ReadPending(dir string) *Pending {
	var p Pending
	if readJSON(filepath.Join(dir, pendingName), &p) != nil || p.ID == "" {
		return nil
	}
	return &p
}

// WritePending saves the attempt.
func WritePending(dir string, p *Pending) error {
	return writeJSON(filepath.Join(dir, pendingName), p)
}

// ClearPending removes it.
func ClearPending(dir string) { _ = os.Remove(filepath.Join(dir, pendingName)) }

// ---------- commit starts ----------

// Start is where a commit's range began.
type Start struct {
	ID    string            `json:"id"`
	At    time.Time         `json:"at"`
	Store *transcript.Store `json:"store"`
}

// WriteStart keeps a commit's start, and prunes the oldest beyond keptCommits.
func WriteStart(dir, sha string, s Start) error {
	d := filepath.Join(dir, commitsDir)
	if err := writeJSON(filepath.Join(d, sha+".json"), s); err != nil {
		return err
	}
	ents, err := os.ReadDir(d)
	if err != nil || len(ents) <= keptCommits {
		return nil
	}
	type fi struct {
		name string
		mod  time.Time
	}
	var fs []fi
	for _, e := range ents {
		if info, err := e.Info(); err == nil && strings.HasSuffix(e.Name(), ".json") {
			fs = append(fs, fi{e.Name(), info.ModTime()})
		}
	}
	sort.Slice(fs, func(i, j int) bool { return fs[i].mod.Before(fs[j].mod) })
	for i := 0; i < len(fs)-keptCommits; i++ {
		_ = os.Remove(filepath.Join(d, fs[i].name))
	}
	return nil
}

// ReadStart reads a commit's start, or false.
func ReadStart(dir, sha string) (Start, bool) {
	var s Start
	if sha == "" || readJSON(filepath.Join(dir, commitsDir, sha+".json"), &s) != nil || s.Store == nil {
		return Start{}, false
	}
	if s.Store.Files == nil {
		s.Store.Files = map[string]*transcript.FileState{}
	}
	return s, true
}

// ---------- the resumable scan ----------

// Scan is a scan in progress from a base reading state.
type Scan struct {
	Base    string            `json:"base"` // BaseKey of the state it started from
	Store   *transcript.Store `json:"store"`
	Tally   *Tally            `json:"tally"`
	Partial bool              `json:"partial"`
	Updated time.Time         `json:"updated"`
}

// BaseKey identifies a base reading state (a hash of its JSON).
func BaseKey(s *transcript.Store) string {
	b, _ := json.Marshal(s)
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:12])
}

// ReadScan reads the scan in progress from base, or nil.
func ReadScan(dir, base string) *Scan {
	var s Scan
	if readJSON(filepath.Join(dir, scanName), &s) != nil || s.Base != base || s.Store == nil || s.Tally == nil {
		return nil
	}
	if s.Store.Files == nil {
		s.Store.Files = map[string]*transcript.FileState{}
	}
	return &s
}

// WriteScan saves it.
func WriteScan(dir string, s *Scan) error { return writeJSON(filepath.Join(dir, scanName), s) }

// ClearScan removes it.
func ClearScan(dir string) { _ = os.Remove(filepath.Join(dir, scanName)) }

// ---------- behind ----------

// Behind says the last hook ran out of time and left its spend pending.
type Behind struct {
	At     time.Time `json:"at"`
	Hook   string    `json:"hook"`
	Budget string    `json:"budget"`
}

// SetBehind records it.
func SetBehind(dir string, b Behind) { _ = writeJSON(filepath.Join(dir, behindName), b) }

// ReadBehind reads it, or nil.
func ReadBehind(dir string) *Behind {
	var b Behind
	if readJSON(filepath.Join(dir, behindName), &b) != nil || b.At.IsZero() {
		return nil
	}
	return &b
}

// ClearBehind removes it.
func ClearBehind(dir string) { _ = os.Remove(filepath.Join(dir, behindName)) }

// ---------- lost ----------

// Lost is a Valor line that no commit carries any more.
type Lost struct {
	Line   valorline.Line `json:"line"`
	Commit string         `json:"commit"` // the commit that had it
	Reason string         `json:"reason"`
	At     time.Time      `json:"at"`
}

// ReadLost reads every lost line.
func ReadLost(dir string) []Lost {
	var ls []Lost
	_ = readJSON(filepath.Join(dir, lostName), &ls)
	return ls
}

// AddLost appends lost lines, each (id, model, commit) once.
func AddLost(dir string, add []Lost) error {
	if len(add) == 0 {
		return nil
	}
	ls := ReadLost(dir)
	seen := map[string]bool{}
	for _, l := range ls {
		seen[l.Line.Key()+"\x00"+l.Commit] = true
	}
	for _, l := range add {
		k := l.Line.Key() + "\x00" + l.Commit
		if !seen[k] {
			seen[k] = true
			ls = append(ls, l)
		}
	}
	return writeJSON(filepath.Join(dir, lostName), ls)
}

// ---------- backfill ----------

// Backfill is past spend brought in by `onedroid init --backfill`: local-only estimates.
type Backfill struct {
	Made  time.Time `json:"made"`
	Since time.Time `json:"since"`
	Until time.Time `json:"until"`
	Tally *Tally    `json:"tally"`
	Note  string    `json:"note"`
}

// WriteBackfill saves it.
func WriteBackfill(dir string, b Backfill) error {
	return writeJSON(filepath.Join(dir, backfillName), b)
}

// ReadBackfill reads it, or nil.
func ReadBackfill(dir string) *Backfill {
	var b Backfill
	if readJSON(filepath.Join(dir, backfillName), &b) != nil || b.Tally == nil {
		return nil
	}
	return &b
}

// ---------- files ----------

// Clone is a deep copy of a reading state.
func Clone(s *transcript.Store) *transcript.Store {
	b, _ := json.Marshal(s)
	var c transcript.Store
	if json.Unmarshal(b, &c) != nil || c.Files == nil {
		return transcript.NewStore()
	}
	return &c
}

func readJSON(path string, v any) error {
	b, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	return json.Unmarshal(b, v)
}

func writeJSON(path string, v any) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	// A temp file of its own: `onedroid status` and a hook may write the same file at once, and
	// a shared temp name let one rename the other's half-written file into place.
	f, err := os.CreateTemp(filepath.Dir(path), filepath.Base(path)+".*.tmp")
	if err != nil {
		return err
	}
	tmp := f.Name()
	_, werr := f.Write(b)
	cerr := f.Close()
	if werr != nil || cerr != nil {
		os.Remove(tmp)
		if werr != nil {
			return werr
		}
		return cerr
	}
	if err := os.Chmod(tmp, 0o600); err != nil {
		os.Remove(tmp)
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		os.Remove(tmp)
		return err
	}
	return nil
}

// ---------- resets ----------

// Reset says the mark was unreadable and was set again at the end of every transcript: the
// spend between the old mark and that moment is in no commit and was not counted.
type Reset struct {
	At     time.Time `json:"at"`
	Reason string    `json:"reason"`
	KeptAs string    `json:"kept_as,omitempty"` // the unreadable file, kept for inspection
}

// ErrUnreadable: a mark file is there but cannot be read.
var ErrUnreadable = errors.New("the mark file is unreadable")

// ResetUnreadable sets a new mark when the one there cannot be read, keeps the unreadable
// file beside it, and records the reset (resets.json) so `onedroid status` says so. It never
// touches a readable mark.
func ResetUnreadable(dir, by string, now time.Time, roots []string) (Reset, error) {
	if _, err := Read(dir); !errors.Is(err, ErrUnreadable) {
		return Reset{}, errors.New("the mark is readable or absent: nothing to reset")
	}
	r := Reset{At: now.UTC(), Reason: "mark.json could not be read; the mark was set again at the end of every transcript, so spend since the last commit was not counted"}
	old := filepath.Join(dir, markName)
	kept := old + ".unreadable-" + now.UTC().Format("20060102T150405Z")
	if os.Rename(old, kept) == nil {
		r.KeptAs = kept
	}
	at := now.UTC().Truncate(time.Second)
	if err := Write(dir, Mark{At: at, Origin: at, SetBy: by + " (reset: unreadable mark)", Store: AtEnd(roots)}); err != nil {
		return r, err
	}
	rs := ReadResets(dir)
	rs = append(rs, r)
	return r, writeJSON(filepath.Join(dir, resetsName), rs)
}

// ReadResets reads every recorded reset.
func ReadResets(dir string) []Reset {
	var rs []Reset
	_ = readJSON(filepath.Join(dir, resetsName), &rs)
	return rs
}

// ---------- the commit's clock ----------

// Clock is one commit's time budget, shared by its hooks: prepare-commit-msg records when
// the commit began and its deadline; reading stops at the deadline whichever hook reads.
type Clock struct {
	Start    time.Time `json:"start"`
	Deadline time.Time `json:"deadline"`
	Budget   string    `json:"budget"`
}

// WriteClock records it.
func WriteClock(dir string, c Clock) error { return writeJSON(filepath.Join(dir, clockName), c) }

// ReadClock reads it, or nil.
func ReadClock(dir string) *Clock {
	var c Clock
	if readJSON(filepath.Join(dir, clockName), &c) != nil || c.Start.IsZero() {
		return nil
	}
	return &c
}

// ClearClock removes it.
func ClearClock(dir string) { _ = os.Remove(filepath.Join(dir, clockName)) }
