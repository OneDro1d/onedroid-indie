// SPDX-License-Identifier: Apache-2.0

// Package recorder is the kit's black box for Claude Code: each
// hook call appends record.Entry lines to one append-only JSONL file per session, under the
// user's own home. No daemon, no proxy, and no payload: a prompt, a tool input or a
// tool result is kept as a hash-only record.Manifest, never as text.
//
//	~/.valor/                     0700 (VALOR_HOME overrides)
//	  sessions/<id>.jsonl         0600 one record.Entry per line, sequence 0, 1, 2, ...
//	  sessions/<id>.manifests.jsonl  one hash-only record.Manifest per line, joined by evidence_ref
//	  sessions/<id>.seq           the next sequence number
//	  sessions/<id>.ended         present once the session ended, or was flagged as ended without one
//	  sessions/<id>.sigs          one signed line per append, over the bytes it added to both files (sign.go)
//	  changes.jsonl, .sigs, .seq  what was done to the guard itself, signed the same way (changes.go)
//	  signing-keys.jsonl          each change of the key that signs all this, once there was one (signingkeys.go)
//	  errors.log                  what could not be recorded even as a collection_gap
package recorder

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/OneDro1d/onedroid-indie/internal/safefile"
	"github.com/OneDro1d/onedroid-indie/record"
)

// Home is where the kit keeps its record: $VALOR_HOME, else ~/.valor.
func Home() string {
	if h := os.Getenv("VALOR_HOME"); h != "" {
		return h
	}
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return ".valor"
	}
	return filepath.Join(home, ".valor")
}

// Store is one record directory. By is what acts on it, for the entries that say so: "" a command, or "page" or "hook".
type Store struct{ Dir, By string }

func (s Store) sessions() string { return filepath.Join(s.Dir, "sessions") }

var reSafe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,127}$`)

// fileKey is the file name for a session id: the id itself when it is a plain name (Claude Code's
// ids are UUIDs), else a hash of it, so no id can name a path outside the store.
func fileKey(session string) string {
	if reSafe.MatchString(session) && !strings.Contains(session, "..") {
		return session
	}
	sum := sha256.Sum256([]byte(session))
	return "h-" + hex.EncodeToString(sum[:12])
}

func (s Store) ensure() error {
	if err := os.MkdirAll(s.sessions(), 0o700); err != nil {
		return err
	}
	os.Chmod(s.Dir, 0o700)
	return os.Chmod(s.sessions(), 0o700)
}

// createLock makes the lock file; a test replaces it, and the system it runs on.
var (
	createLock = func(path string) (*os.File, error) {
		return os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	}
	lockOS = runtime.GOOS
)

// lock takes the session's lock file, waiting at most wait. A lock older than stale is a crashed
// writer's and is taken over. Portable: an exclusive create, not flock, so the kit builds for
// Windows too. There, a file that another process is just deleting answers "access denied" rather than
// "exists": that is waited for like a held lock, and is the error only if it does not end.
func lock(path string, wait, stale time.Duration) (func(), error) {
	deadline := time.Now().Add(wait)
	for {
		f, err := createLock(path)
		if err == nil {
			f.Close()
			return func() { os.Remove(path) }, nil
		}
		if lockOS == "windows" && errors.Is(err, os.ErrPermission) {
			if time.Now().After(deadline) {
				return nil, err
			}
			time.Sleep(2 * time.Millisecond)
			continue
		}
		if !errors.Is(err, os.ErrExist) {
			return nil, err
		}
		fi, serr := os.Lstat(path)
		if serr == nil && !fi.Mode().IsRegular() {
			// A link or a directory where the lock file goes is not a crashed writer's lock: say so at
			// once (the hook reports it) rather than wait out the lock or remove what is not ours.
			return nil, fmt.Errorf("%s: %w", path, errNotRegular)
		}
		if serr == nil && over(fi.ModTime(), stale) {
			os.Remove(path)
			continue
		}
		if time.Now().After(deadline) {
			return nil, errors.New("session lock busy")
		}
		time.Sleep(2 * time.Millisecond)
	}
}

// over: a lock of this time is no running writer's. One from the future was made before the clock was put right.
func over(at time.Time, stale time.Duration) bool {
	age := time.Since(at)
	return age > stale || age < -stale
}

// Append numbers the entries in order and appends them, with their manifests, to the session's
// files, under the session's lock: a session's file order is always its sequence order.
func (s Store) Append(session string, entries []record.Entry, manifests []record.Manifest) error {
	_, err := s.appendSeq(session, entries, manifests)
	return err
}

// appendSeq is Append, returning the sequence number given to the first entry.
func (s Store) appendSeq(session string, entries []record.Entry, manifests []record.Manifest) (int64, error) {
	if err := s.ensure(); err != nil {
		return 0, err
	}
	key := fileKey(session)
	seq, _, err := s.appendTo(filepath.Join(s.sessions(), key), key, len(entries), func(i int, seq int64) ([]byte, error) {
		e := entries[i]
		e.Sequence = seq
		return json.Marshal(e)
	}, manifests, ends(entries))
	return seq, err
}

// appendTo adds n lines to base+".jsonl", numbered on from its last one, with their manifests and the signature line that
// names key. line makes the i-th from its sequence number; ended leaves the marker that the session is over.
// unsigned is why the lines have no signature; they are there all the same.
func (s Store) appendTo(base, key string, n int, line func(i int, seq int64) ([]byte, error), manifests []record.Manifest, ended bool) (first int64, unsigned, err error) {
	// An append holds the lock for a few fsyncs (appendFile), so hooks arriving together (parallel tool calls) queue
	// for longer than they did before: wait up to lockWait rather than drop an entry. Still far under Claude Code's
	// hook timeout, and under the 5 s after which a lock counts as a crashed writer's.
	unlock, err := s.lockAppend(base)
	if err != nil {
		return 0, nil, err
	}
	defer unlock()

	next := int64(0)
	if b, err := os.ReadFile(base + ".seq"); err == nil {
		next, _ = strconv.ParseInt(strings.TrimSpace(string(b)), 10, 64)
	}
	// Where this append starts in each file, for its signature line (sign.go).
	rOff, err := fileSize(base + ".jsonl")
	if err != nil {
		return 0, nil, err
	}
	// A writer that stopped after its entries reached the record but before .seq did would have the next append
	// number its entries again: carry on from the record's last entry instead.
	if last, ok := lastSequence(base+".jsonl", rOff); ok && last >= next && last < math.MaxInt64 {
		next = last + 1
	}
	first = next
	mOff, err := fileSize(base + ".manifests.jsonl")
	if err != nil {
		return 0, nil, err
	}
	var mb []byte
	if len(manifests) > 0 {
		for _, m := range manifests {
			line, err := json.Marshal(m)
			if err != nil {
				return 0, nil, err
			}
			mb = append(append(mb, line...), '\n')
		}
		if err := appendFile(base+".manifests.jsonl", mb); err != nil {
			return 0, nil, err
		}
	}
	var eb []byte
	for i := range n {
		b, err := line(i, next)
		if err != nil {
			return 0, nil, err
		}
		next++
		eb = append(append(eb, b...), '\n')
	}
	if err := appendFile(base+".jsonl", eb); err != nil {
		return 0, nil, err
	}
	// A signature that cannot be written never loses the record: the bytes stay, unsigned, and verify names them.
	if unsigned = s.signAppend(base, key, first, next, rOff, eb, mOff, mb); unsigned != nil {
		s.logError("sign "+key, unsigned)
	}
	if ended {
		appendFile(base+".ended", nil) // fsynced: a lost marker would show a finished session as open
	}
	return first, unsigned, writeAtomic(base+".seq", []byte(strconv.FormatInt(next, 10)+"\n"))
}

// readSeq reads a counter file: the number of the next line.
func readSeq(path string) (int64, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return 0, err
	}
	return strconv.ParseInt(strings.TrimSpace(string(b)), 10, 64)
}

// lastSequence reads the sequence of the record's last complete line, from the file's tail (size bytes long).
func lastSequence(path string, size int64) (int64, bool) {
	if size == 0 {
		return 0, false
	}
	f, err := os.Open(path)
	if err != nil {
		return 0, false
	}
	defer f.Close()
	const tail = 256 << 10 // an entry line is far shorter; a longer one means a full read
	start := size - tail
	if start < 0 {
		start = 0
	}
	b := make([]byte, size-start)
	if _, err := f.ReadAt(b, start); err != nil && !errors.Is(err, io.EOF) {
		return 0, false
	}
	b = bytes.TrimRight(b, "\n")
	i := bytes.LastIndexByte(b, '\n')
	if i < 0 && start > 0 {
		return 0, false
	}
	var e struct {
		Sequence *int64 `json:"sequence"`
	}
	if json.Unmarshal(b[i+1:], &e) != nil || e.Sequence == nil {
		return 0, false
	}
	return *e.Sequence, true
}

// Every write here reaches the disk before the hook returns (fsync). Without it, a machine that stops
// without a clean shutdown drops whatever sat in the page cache: on 17 Nov a gateway restart on the
// laptop stopped OpenShell's microVM and the record of the session open in tmux came back as 0-byte
// files (the guest's dirty pages wait up to 30 s). A hook is short-lived, so this is a handful of
// fsyncs per event.

// lockWait is how long a hook waits for a session's (or the alerts') lock.
const lockWait = 2 * time.Second

// errNotRegular: a store file is a symlink or not a regular file. The store never writes through a
// link: a link planted in VALOR_HOME must not send the record somewhere else.
var errNotRegular = safefile.ErrNotRegular

// appendFile appends b to path, fsynced, without following a link (safefile).
func appendFile(path string, b []byte) error { return safefile.AppendSync(path, b) }

func writeAtomicMode(path string, b []byte, perm os.FileMode) error {
	return safefile.WriteAtomic(path, b, perm)
}

// writeThroughLink is writeAtomic for a file the user owns outside the store (Claude Code's
// settings.json): when path is a symlink (a dotfile manager's link) the link is resolved first, so
// the temp file and the rename happen in the target's directory and the link itself survives, and an
// existing file keeps its permission bits. Files in the store never follow a link (writeAtomic).
func writeThroughLink(path string, b []byte) error {
	perm := os.FileMode(0o600)
	if real, err := filepath.EvalSymlinks(path); err == nil {
		path = real
		if fi, err := os.Stat(real); err == nil {
			perm = fi.Mode().Perm()
		}
	}
	return writeAtomicMode(path, b, perm)
}

// writeAtomic replaces path with b through a synced temp file beside it, mode 0600. A symlink at path
// is replaced, not followed.
func writeAtomic(path string, b []byte) error {
	return writeAtomicMode(path, b, 0o600)
}

// logError writes one line to errors.log: the last resort when not even a collection_gap could
// be written.
func (s Store) logError(what string, err error) {
	safefile.Home(s.Dir)
	line := fmt.Sprintf("%s %s: %v\n", time.Now().UTC().Format(time.RFC3339), what, err)
	appendFile(filepath.Join(s.Dir, "errors.log"), []byte(line))
}

func newUUID() string {
	var b [16]byte
	rand.Read(b[:])
	b[6] = b[6]&0x0f | 0x40
	b[8] = b[8]&0x3f | 0x80
	h := hex.EncodeToString(b[:])
	return h[0:8] + "-" + h[8:12] + "-" + h[12:16] + "-" + h[16:20] + "-" + h[20:32]
}
