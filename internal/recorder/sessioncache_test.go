// SPDX-License-Identifier: Apache-2.0

package recorder

import (
	"encoding/json"
	"fmt"
	"math/rand"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/OneDro1d/onedroid-indie/record"
)

// cacheMatches fails when the cache lists the sessions differently from a whole read.
func cacheMatches(t *testing.T, c *SessionCache, s Store, when string) {
	t.Helper()
	want, werr := Sessions(s)
	got, gerr := c.Sessions(s)
	if (werr == nil) != (gerr == nil) || !reflect.DeepEqual(got, want) {
		t.Fatalf("%s: cache\n%+v (%v)\nwhole read\n%+v (%v)", when, got, gerr, want, werr)
	}
}

func entryLine(t *testing.T, id string, i int, kind record.Kind, sum string) []byte {
	t.Helper()
	e := record.Entry{Agent: Agent, SessionID: id, Sequence: int64(i), Kind: kind, Summary: sum,
		TSAgent: time.Date(2026, 11, 23, 9, 0, 0, 0, time.UTC).Add(time.Duration(i) * time.Second)}
	b, err := json.Marshal(e)
	if err != nil {
		t.Fatal(err)
	}
	return append(b, '\n')
}

func appendBytes(t *testing.T, path string, b []byte) {
	t.Helper()
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.Write(b); err != nil {
		t.Fatal(err)
	}
	f.Close()
}

// The cache gives what a whole read gives after every kind of change: appends, a last line still
// being written, a gap opened and closed (the tally's pending list), a file replaced, shrunk or
// removed, a line that is not an entry, and a new file.
func TestSessionCacheMatchesWholeRead(t *testing.T) {
	s := store(t)
	dir := s.sessions()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	var c SessionCache
	a := filepath.Join(dir, "aaaa.jsonl")
	b := filepath.Join(dir, "bbbb.jsonl")
	cacheMatches(t, &c, s, "empty store")

	appendBytes(t, a, entryLine(t, "aaaa", 1, record.KindSessionStart, "start"))
	appendBytes(t, a, entryLine(t, "aaaa", 2, record.KindPrompt, "prompt: first"))
	cacheMatches(t, &c, s, "one file")

	appendBytes(t, a, entryLine(t, "aaaa", 3, record.KindCollectionGap, usageDeferredPrefix+" read_to=100"))
	cacheMatches(t, &c, s, "a gap opened")
	appendBytes(t, a, entryLine(t, "aaaa", 4, record.KindCollectionGap, usageResolved+" covers=200"))
	cacheMatches(t, &c, s, "the gap closed")

	// A last line without its newline yet: counted now, and not twice once it is whole.
	full := entryLine(t, "aaaa", 5, record.KindPrompt, "prompt: second")
	appendBytes(t, a, full[:len(full)-1])
	cacheMatches(t, &c, s, "a last line without a newline")
	appendBytes(t, a, []byte("\n"))
	cacheMatches(t, &c, s, "the last line completed")

	// Half a line being written: not an entry yet.
	half := entryLine(t, "aaaa", 6, record.KindSessionEnd, "end")
	appendBytes(t, a, half[:20])
	cacheMatches(t, &c, s, "half a line")
	appendBytes(t, a, half[20:])
	cacheMatches(t, &c, s, "the half line completed")

	appendBytes(t, a, []byte("not json\n\n"))
	appendBytes(t, b, entryLine(t, "bbbb", 1, record.KindSessionStart, "start"))
	cacheMatches(t, &c, s, "junk and a second file")

	// Replaced by a shorter file, then by a longer one with the same first bytes.
	if err := os.WriteFile(a+".new", entryLine(t, "aaaa", 1, record.KindSessionStart, "start"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(a+".new", a); err != nil {
		t.Fatal(err)
	}
	cacheMatches(t, &c, s, "replaced, shorter")
	var long []byte
	for i := 1; i <= 30; i++ {
		long = append(long, entryLine(t, "aaaa", i, record.KindPrompt, fmt.Sprintf("prompt: %d", i))...)
	}
	if err := os.WriteFile(a+".new", long, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(a+".new", a); err != nil {
		t.Fatal(err)
	}
	cacheMatches(t, &c, s, "replaced, longer")

	// Truncated in place.
	if err := os.Truncate(a, int64(len(long)/2)); err != nil {
		t.Fatal(err)
	}
	cacheMatches(t, &c, s, "truncated")

	os.Remove(b)
	cacheMatches(t, &c, s, "a file removed")
}

// A file made again in place between two reads, longer than before, is read whole, never on from the
// old point: deleted and created again (ext4 hands the same inode back), truncated and written again,
// or rewritten in place (round 1 of the #17 check found each listed as the old session).
func TestSessionCacheFileMadeAgainIsReadWhole(t *testing.T) {
	s := store(t)
	dir := s.sessions()
	os.MkdirAll(dir, 0o700)
	p := filepath.Join(dir, "aaaa.jsonl")
	lines := func(id string, n int) []byte {
		var b []byte
		for i := 1; i <= n; i++ {
			b = append(b, entryLine(t, id, i, record.KindPrompt, fmt.Sprintf("prompt: %s %d", id, i))...)
		}
		return b
	}
	for _, c := range []struct {
		name   string
		remake func([]byte)
	}{
		{"deleted and created again", func(b []byte) {
			os.Remove(p)
			os.WriteFile(p, b, 0o600)
		}},
		{"truncated and written again", func(b []byte) {
			os.Truncate(p, 0)
			appendBytes(t, p, b)
		}},
		{"rewritten in place", func(b []byte) {
			f, err := os.OpenFile(p, os.O_WRONLY, 0)
			if err != nil {
				t.Fatal(err)
			}
			f.WriteAt(b, 0)
			f.Close()
		}},
		{"truncated inside the last line, then grown", func(b []byte) {
			fi, _ := os.Stat(p)
			os.Truncate(p, fi.Size()-30)
			appendBytes(t, p, lines("dddd", 4)) // longer than before, same first bytes
		}},
	} {
		var c2 SessionCache
		os.Remove(p)
		appendBytes(t, p, lines("aaaa", 3))
		cacheMatches(t, &c2, s, c.name+": before")
		c.remake(lines("bbbb", 6))
		cacheMatches(t, &c2, s, c.name)
		appendBytes(t, p, lines("bbbb", 1))
		cacheMatches(t, &c2, s, c.name+": then appended")
	}
}

// A whole line over the scanner's limit leaves the session out, as a whole read does, and the file is
// read again whole when it changes, also when it shrinks to less than it was but more than the point
// read up to.
func TestSessionCacheLongLineThenTruncated(t *testing.T) {
	s := store(t)
	dir := s.sessions()
	os.MkdirAll(dir, 0o700)
	p := filepath.Join(dir, "llll.jsonl")
	first := entryLine(t, "llll", 1, record.KindSessionStart, "start")
	long := entryLine(t, "llll", 2, record.KindPrompt, "prompt: "+strings.Repeat("x", maxLine))
	appendBytes(t, p, append(append([]byte{}, first...), long...))
	var c SessionCache
	cacheMatches(t, &c, s, "a whole line too long")
	os.Truncate(p, int64(len(first)+100))
	cacheMatches(t, &c, s, "truncated inside the long line")
	os.Truncate(p, int64(len(first)))
	cacheMatches(t, &c, s, "truncated to the first line")
	appendBytes(t, p, entryLine(t, "llll", 3, record.KindPrompt, "prompt: short"))
	cacheMatches(t, &c, s, "a short line after")
}

// Random appends, truncations, deletions and replacements across several files, read only every few
// steps, so a file can be made again and grow between two reads.
func TestSessionCacheRandomChanges(t *testing.T) {
	s := store(t)
	dir := s.sessions()
	os.MkdirAll(dir, 0o700)
	var c SessionCache
	r := rand.New(rand.NewSource(17))
	for step := 0; step < 3000; step++ {
		id := fmt.Sprintf("r%d", r.Intn(3))
		p := filepath.Join(dir, id+".jsonl")
		switch op := r.Intn(100); {
		case op < 4:
			os.Remove(p)
		case op < 8:
			if fi, err := os.Stat(p); err == nil && fi.Size() > 0 {
				os.Truncate(p, r.Int63n(fi.Size()))
			}
		case op < 11:
			os.WriteFile(p+".new", entryLine(t, id, step, record.KindSessionStart, "start again"), 0o600)
			os.Rename(p+".new", p)
		default:
			k := []record.Kind{record.KindPrompt, record.KindCollectionGap, record.KindSessionEnd}[r.Intn(3)]
			b := entryLine(t, id, step, k, fmt.Sprintf("prompt: %d", step))
			appendBytes(t, p, b[:1+r.Intn(len(b))])
		}
		if step%3 == 0 {
			cacheMatches(t, &c, s, fmt.Sprintf("step %d", step))
		}
	}
}

// Random appends, a line at a time or cut anywhere, across several files, read between each.
func TestSessionCacheRandomAppends(t *testing.T) {
	s := store(t)
	dir := s.sessions()
	os.MkdirAll(dir, 0o700)
	var c SessionCache
	r := rand.New(rand.NewSource(7))
	kinds := []record.Kind{record.KindPrompt, record.KindAssistantMessage, record.KindCollectionGap, record.KindToolCall, record.KindSessionEnd}
	pending := map[string][]byte{}
	for step := 0; step < 400; step++ {
		id := fmt.Sprintf("s%d", r.Intn(4))
		path := filepath.Join(dir, id+".jsonl")
		if len(pending[id]) == 0 {
			k := kinds[r.Intn(len(kinds))]
			sum := "prompt: p"
			switch k {
			case record.KindAssistantMessage:
				sum = "turn ended: reply " + fmt.Sprint(step)
			case record.KindCollectionGap:
				sum = []string{noEndSummary, usageDeferredPrefix + " read_to=5", usageResolved + " covers=9", "other gap"}[r.Intn(4)]
			}
			pending[id] = entryLine(t, id, step, k, sum)
		}
		n := 1 + r.Intn(len(pending[id]))
		appendBytes(t, path, pending[id][:n])
		pending[id] = pending[id][n:]
		cacheMatches(t, &c, s, fmt.Sprintf("step %d", step))
	}
}
