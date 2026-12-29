// SPDX-License-Identifier: Apache-2.0

package recorder

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/OneDro1d/onedroid-indie/record"
)

// StaleAfter is how long a session may go without any event before a missing session_end counts
// as a collection gap. Shorter would flag a live session: several Claude Code sessions run at once
// and a session may sit idle for hours, then resume.
const StaleAfter = 24 * time.Hour

// Session is one recorded session, as `onedroid sessions` lists it.
type Session struct {
	ID      string
	File    string
	Start   time.Time
	Last    time.Time
	Ended   bool
	Events  int
	Gaps    int
	Flagged bool // a collection_gap already says the session ended without session_end
	// LastPrompt and LastReply are the text of the last prompt and of the last turn's final
	// message as the record keeps them: redacted and cut at the summary's length.
	LastPrompt, LastReply string
	held                  bool // its last pause entry has no resume entry after it
}

// Paused reports whether a person has paused the session, from what was read of its record and from its pause file.
func (ss Session) Paused(s Store) bool {
	if ss.held {
		return true
	}
	p, err := pausedState(s, ss.ID)
	return err != nil || p != nil
}

// promptPrefix starts a prompt entry's summary (hook.go, UserPromptSubmit).
const promptPrefix = "prompt: "

// stopSummary is a turn end's summary (hook.go, Stop): "turn ended", then " | name: value" for the
// verdict and the claims, then ": " and the final message when there is one.
var stopSummary = regexp.MustCompile(`(?s)^turn ended(?: \| [a-z][a-z ]*: [^|:]*)*: (.*)$`)

// replyOf returns the final message a turn end's summary carries, or "" when it carries none.
func replyOf(summary string) string {
	if m := stopSummary.FindStringSubmatch(summary); m != nil {
		return m[1]
	}
	return ""
}

// Open reports whether the session has neither ended nor been flagged as ended without a
// session_end.
func (s Session) Open() bool { return !s.Ended && !s.Flagged }

const noEndSummary = "session ended without a session_end hook event"

// Sessions lists the store's sessions, newest first.
func Sessions(s Store) ([]Session, error) {
	files, err := filepath.Glob(filepath.Join(s.sessions(), "*.jsonl"))
	if err != nil {
		return nil, err
	}
	var out []Session
	for _, f := range files {
		if strings.HasSuffix(f, ".manifests.jsonl") {
			continue
		}
		ss, err := readSession(f)
		if err != nil {
			continue
		}
		out = append(out, ss)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Start.After(out[j].Start) })
	return out, nil
}

func readSession(path string) (Session, error) {
	sc := sessionScan{ss: Session{File: path}}
	err := scan(path, sc.add)
	return sc.result(err)
}

// sessionScan is what readSession gathers from a session file, one entry at a time, so a reader can
// carry on where it stopped (SessionCache).
type sessionScan struct {
	ss    Session
	tally gapTally
}

func (sc *sessionScan) add(e record.Entry) {
	ss := &sc.ss
	sc.tally.add(e)
	if ss.ID == "" {
		ss.ID = e.SessionID
	}
	if ss.Start.IsZero() || e.TSAgent.Before(ss.Start) {
		ss.Start = e.TSAgent
	}
	if e.TSAgent.After(ss.Last) {
		ss.Last = e.TSAgent
	}
	ss.Events++
	switch e.Kind {
	case record.KindSessionEnd:
		ss.Ended = true
	case record.KindPause, record.KindResume:
		ss.held = e.Kind == record.KindPause
	case record.KindCollectionGap:
		if e.Summary == noEndSummary {
			ss.Flagged = true
		}
	case record.KindPrompt:
		ss.LastPrompt = strings.TrimPrefix(e.Summary, promptPrefix)
	case record.KindAssistantMessage:
		if r := replyOf(e.Summary); r != "" {
			ss.LastReply = r
		}
	}
}

func (sc sessionScan) result(err error) (Session, error) {
	ss := sc.ss
	ss.Gaps = sc.tally.n()
	if ss.ID == "" && err == nil {
		err = errors.New("empty session file")
	}
	return ss, err
}

// clone is a copy that adding to never changes sc (the tally's pending list is its own).
func (sc sessionScan) clone() sessionScan {
	sc.tally.pending = append([]int64(nil), sc.tally.pending...)
	return sc
}

// maxLine is the longest line scan reads; a longer one makes the session file unreadable, as for
// bufio.Scanner with this buffer.
const maxLine = 4 << 20

// SessionCache lists the sessions as Sessions does, but reads of each session file only what it
// gained since the last call: a session file is only ever appended to, and the page lists the
// sessions again every few seconds (product decision, 22 Nov 2026: the sessions page was slow). A file is
// taken as unchanged while its identity, size and modification time are; a file that grew is read on
// only when its first bytes and the bytes before the point read up to are still what was read. A file
// replaced, shrunk, or changed without growing (with a new modification time) is read again whole. Not
// seen: a rewrite to the same size that puts the modification time back, and a change confined to the
// middle that leaves both checked ranges alone; the recorder only appends. The zero value is ready; it
// is safe for concurrent use.
type SessionCache struct {
	mu    sync.Mutex
	files map[string]*cachedSession
}

type cachedSession struct {
	fi   os.FileInfo // the file as it was when last read
	scan sessionScan // the entries of the whole lines read so far
	off  int64       // bytes of whole lines read
	size int64       // bytes read, the last line's part without a newline too
	ss   Session     // what a whole read gave: scan, plus a last line without a newline
	err  error       // why the session is not listed now
	long bool        // a whole line was too long: the session is not listed, as for scan
	// head and before are the file's first markLen bytes and the markLen bytes before off, as read: when
	// they are still there, the file was appended to; when not, it was made again, truncated or rewritten.
	head, before []byte
}

// markLen is how many bytes at the start of a session file, and before the point read up to, show that
// what was read is still the file's.
const markLen = 4096

// readAt is up to n bytes of h at off.
func readAt(h *os.File, off int64, n int) []byte {
	b := make([]byte, n)
	m, _ := h.ReadAt(b, off)
	return b[:m]
}

// mark keeps the bytes kept checks.
func (x *cachedSession) mark(h *os.File) {
	n := x.off
	if n > markLen {
		n = markLen
	}
	x.head = readAt(h, 0, int(n))
	x.before = readAt(h, x.off-n, int(n))
}

// kept reports whether the bytes read so far are still the file's, at its start and before off. A file
// deleted and made again (it may get the same inode back), truncated and written again, or rewritten in
// place differs there. A change inside the middle that leaves both alone is not seen: the record's files
// are only ever appended to, and every one starts with its session's first entry.
func (x *cachedSession) kept(h *os.File) bool {
	return bytes.Equal(readAt(h, 0, len(x.head)), x.head) &&
		bytes.Equal(readAt(h, x.off-int64(len(x.before)), len(x.before)), x.before)
}

// Sessions lists the store's sessions, newest first, as Sessions(s) does.
func (c *SessionCache) Sessions(s Store) ([]Session, error) {
	files, err := filepath.Glob(filepath.Join(s.sessions(), "*.jsonl"))
	if err != nil {
		return nil, err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	seen := map[string]*cachedSession{}
	var out []Session
	for _, f := range files {
		if strings.HasSuffix(f, ".manifests.jsonl") {
			continue
		}
		x := c.read(f)
		if x == nil {
			continue
		}
		seen[f] = x
		if x.err == nil {
			out = append(out, x.ss)
		}
	}
	c.files = seen // a file gone is forgotten
	sort.Slice(out, func(i, j int) bool { return out[i].Start.After(out[j].Start) })
	return out, nil
}

// read brings f's entry up to date; nil when f cannot be read now.
func (c *SessionCache) read(f string) *cachedSession {
	fi, err := os.Stat(f)
	if err != nil {
		return nil
	}
	x := c.files[f]
	if x != nil && os.SameFile(x.fi, fi) && fi.Size() == x.size && fi.ModTime().Equal(x.fi.ModTime()) {
		return x // unchanged
	}
	h, err := os.Open(f)
	if err != nil {
		return nil
	}
	defer h.Close()
	// Read on from where the last read stopped only when the file was appended to: the same file, longer,
	// with the bytes read still there. Anything else, a file that had a line too long included, is read
	// again whole.
	if x == nil || x.long || !os.SameFile(x.fi, fi) || fi.Size() <= x.size || !x.kept(h) {
		x = &cachedSession{scan: sessionScan{ss: Session{File: f}}}
	}
	x.fi = fi
	if _, err := h.Seek(x.off, io.SeekStart); err != nil {
		return nil
	}
	br := bufio.NewReaderSize(h, 64<<10)
	var tail []byte
	for {
		line, rerr := br.ReadBytes('\n')
		if n := len(line); n > 0 && line[n-1] == '\n' {
			if n-1 >= maxLine {
				x.long, x.err = true, bufio.ErrTooLong
				break
			}
			addLine(&x.scan, line[:n-1])
			x.off += int64(n)
		} else {
			tail = line
		}
		if rerr != nil {
			break
		}
	}
	x.size = x.off + int64(len(tail))
	x.mark(h)
	if x.long {
		// The read stopped at the long line, so off is not the file's size: the size taken before reading is,
		// and while it and the time stay the same the file is not read again.
		x.size = fi.Size()
		return x
	}
	if len(tail) >= maxLine { // a last line too long so far: not listed, read again as it grows
		x.err = bufio.ErrTooLong
		return x
	}
	sc := x.scan
	if len(tail) > 0 { // a last line without a newline, perhaps still being written: counted, not kept
		sc = x.scan.clone()
		addLine(&sc, tail)
	}
	x.ss, x.err = sc.result(nil)
	return x
}

// addLine adds one line's entry, as scan does: a line that is not an entry is skipped.
func addLine(sc *sessionScan, line []byte) {
	line = bytes.TrimSuffix(line, []byte{'\r'})
	var e record.Entry
	if json.Unmarshal(line, &e) == nil && e.SessionID != "" {
		sc.add(e)
	}
}

// scan calls fn for every entry of a session file, in file (= sequence) order. A line that is not
// an entry is skipped.
func scan(path string, fn func(record.Entry)) error {
	f, _, err := openRegular(path)
	if err != nil {
		return err
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 64<<10), 4<<20)
	for sc.Scan() {
		var e record.Entry
		if json.Unmarshal(sc.Bytes(), &e) == nil && e.SessionID != "" {
			fn(e)
		}
	}
	return sc.Err()
}

// FlagOpen writes a collection_gap into every session other than except that has no session_end,
// has not been flagged yet and has been silent for StaleAfter (silence is never shown as
// "nothing happened"). It returns how many it flagged.
//
// It runs inside a hook call, so it reads no session file unless it must: a session that ended
// has an .ended marker, and only a session file older than StaleAfter is opened, for its id.
func FlagOpen(s Store, now time.Time, except string) int {
	files, err := filepath.Glob(filepath.Join(s.sessions(), "*.jsonl"))
	if err != nil {
		return 0
	}
	n := 0
	for _, f := range files {
		if strings.HasSuffix(f, ".manifests.jsonl") {
			continue
		}
		base := strings.TrimSuffix(f, ".jsonl")
		if _, err := os.Stat(base + ".ended"); err == nil {
			continue
		}
		fi, err := os.Lstat(f) // a link or a FIFO is never a record (the third check of #28, N1)
		if err != nil || !fi.Mode().IsRegular() || now.Sub(fi.ModTime()) < StaleAfter {
			continue
		}
		id := firstSessionID(f)
		if id == "" || id == except {
			continue
		}
		e := record.Entry{Agent: Agent, SessionID: id, Kind: record.KindCollectionGap,
			Summary: noEndSummary, TSAgent: now.UTC()}
		if s.Append(id, []record.Entry{e}, nil) == nil {
			n++
		}
	}
	return n
}

func firstSessionID(path string) string {
	id := ""
	f, _, err := openRegular(path)
	if err != nil {
		return ""
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 64<<10), 4<<20)
	if sc.Scan() {
		var e record.Entry
		if json.Unmarshal(sc.Bytes(), &e) == nil {
			id = e.SessionID
		}
	}
	return id
}

// ends reports whether entries close their session: a session_end, or the gap that says the
// session ended without one.
func ends(entries []record.Entry) bool {
	for _, e := range entries {
		if e.Kind == record.KindSessionEnd || e.Kind == record.KindCollectionGap && e.Summary == noEndSummary {
			return true
		}
	}
	return false
}

// Find returns the one session whose id starts with prefix.
func Find(s Store, prefix string) (Session, error) {
	list, err := Sessions(s)
	if err != nil {
		return Session{}, err
	}
	var hit []Session
	for _, ss := range list {
		if strings.HasPrefix(ss.ID, prefix) {
			hit = append(hit, ss)
		}
	}
	switch len(hit) {
	case 0:
		return Session{}, errors.New("no recorded session starts with " + prefix)
	case 1:
		return hit[0], nil
	}
	return Session{}, errors.New("more than one recorded session starts with " + prefix + ": give more of the id")
}

// EntriesChecked is Entries, also naming the lines of the session file that are not entries (1-based), which
// Entries skips without a word. A check that must fail closed on a damaged record (scope check) reads them.
func EntriesChecked(ss Session) ([]record.Entry, []int, error) {
	f, _, err := openRegular(ss.File)
	if err != nil {
		return nil, nil, err
	}
	defer f.Close()
	var out []record.Entry
	var bad []int
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 64<<10), 4<<20)
	for n := 1; sc.Scan(); n++ {
		line := bytes.TrimSuffix(sc.Bytes(), []byte{'\r'})
		if len(bytes.TrimSpace(line)) == 0 {
			continue
		}
		var e record.Entry
		if json.Unmarshal(line, &e) != nil || e.SessionID == "" {
			bad = append(bad, n)
			continue
		}
		out = append(out, e)
	}
	return out, bad, sc.Err()
}

// Entries returns a session's entries in sequence order.
func Entries(ss Session) ([]record.Entry, error) {
	var out []record.Entry
	err := scan(ss.File, func(e record.Entry) { out = append(out, e) })
	return out, err
}
