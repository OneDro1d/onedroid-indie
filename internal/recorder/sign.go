// SPDX-License-Identifier: Apache-2.0

package recorder

// sign.go — the session record signed where it is written.
//
// Every append to sessions/<id>.jsonl (and its .manifests.jsonl) adds one line to sessions/<id>.sigs, under the same
// session lock. The line signs, with this home's key (<home>/passlist.key, the key `onedroid key` prints), the exact
// bytes just appended to each file: where they start, how many, their sha256, and the sha256 of the previous signed
// line. So:
//
//   - a changed, inserted or removed byte anywhere in a signed range fails that range's hash;
//   - a removed or reordered signature line breaks the chain (prev) or leaves bytes no line covers;
//   - bytes appended by anything but the recorder are not covered by any line, and verify says so.
//
// What it does NOT prove, stated by verify: who held the key. The key is a file in the home the agent's own user can
// read, so an agent with a shell can sign a record it wrote itself ("integrity only" until the signer lives outside the
// agent's reach, docs/SIGNING.md). Cutting the end off both files and the .sigs together is not visible here; the
// plane's copy and its seals are what show that.
//
// The signature is an SSH signature (namespace onedroid-session), so one line checks with ssh-keygen alone:
//
//	ssh-keygen -Y check-novalidate -n onedroid-session -s <sig file> < <line file>
//
// The file ends in .sigs, not .jsonl: every reader that globs sessions/*.jsonl (the session list, the plane's sync)
// must not take it for a session.

import (
	"bufio"
	"bytes"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/OneDro1d/onedroid-indie/claimrecord"
	"github.com/OneDro1d/onedroid-indie/internal/passlist"
)

// SigFormat names a .sigs line's signed text; SigNamespace is its SSH signature namespace.
const (
	SigFormat    = "onedroid-session-sig/1"
	SigNamespace = "onedroid-session"
)

// zeroPrev is the prev of a session's first signed line.
var zeroPrev = strings.Repeat("0", 64)

// SigLine is one line of sessions/<id>.sigs.
type SigLine struct {
	Line      string `json:"line"`      // the signed text (sigText)
	Key       string `json:"key"`       // the signer's public key, "ssh-ed25519 <base64>"
	Signature string `json:"signature"` // the armored SSH signature over Line
}

// sigText is the signed text of one append. Every field is named so the line reads on its own.
func sigText(key string, first, next int64, rOff int64, rb []byte, mOff int64, mb []byte, prev string) string {
	rs, ms := sha256.Sum256(rb), sha256.Sum256(mb)
	return fmt.Sprintf("%s session=%s seq=%d..%d record=%d+%d:sha256:%s manifests=%d+%d:sha256:%s prev=sha256:%s",
		SigFormat, key, first, next, rOff, len(rb), hex.EncodeToString(rs[:]), mOff, len(mb), hex.EncodeToString(ms[:]), prev)
}

var reSigText = regexp.MustCompile(`^` + regexp.QuoteMeta(SigFormat) +
	` session=(\S+) seq=(\d+)\.\.(\d+) record=(\d+)\+(\d+):sha256:([0-9a-f]{64}) manifests=(\d+)\+(\d+):sha256:([0-9a-f]{64}) prev=sha256:([0-9a-f]{64})$`)

func fileSize(path string) (int64, error) {
	fi, err := os.Stat(path)
	if errors.Is(err, os.ErrNotExist) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	return fi.Size(), nil
}

// sigTail is how much of a .sigs file's end lastSigPrev reads: a line is under 1 KiB, so this always holds the last
// whole one, and an append costs the same however long the session.
const sigTail = 16 << 10

// lastSigPrev is the sha256 of the last signed text in a .sigs file, or zeroPrev when it has none.
func lastSigPrev(path string) (string, error) {
	f, err := os.Open(path)
	if errors.Is(err, os.ErrNotExist) {
		return zeroPrev, nil
	}
	if err != nil {
		return "", err
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil {
		return "", err
	}
	off := fi.Size() - sigTail
	if off < 0 {
		off = 0
	}
	b := make([]byte, fi.Size()-off)
	if _, err := f.ReadAt(b, off); err != nil && err != io.EOF {
		return "", err
	}
	lines := bytes.Split(bytes.TrimRight(b, "\n"), []byte("\n"))
	last := lines[len(lines)-1]
	if len(bytes.TrimSpace(last)) == 0 {
		return zeroPrev, nil
	}
	var l SigLine
	if err := json.Unmarshal(last, &l); err != nil {
		return "", fmt.Errorf("the last line of %s is not a signature line: %v", filepath.Base(path), err)
	}
	sum := sha256.Sum256([]byte(l.Line))
	return hex.EncodeToString(sum[:]), nil
}

// signAppend writes the .sigs line for one append. Called under the session lock, after both files were appended.
func (s Store) signAppend(base, key string, first, next int64, rOff int64, rb []byte, mOff int64, mb []byte) error {
	// The home's first record makes its key. A key made while any session in the home already has signed lines means
	// the old key went missing: say so, since every later line is signed by another identity (gates of #85 and #86).
	k, created, err := passlist.LoadOrCreateKey(s.Dir)
	if err != nil {
		return err
	}
	prev, err := lastSigPrev(base + ".sigs")
	if err != nil {
		return err
	}
	if created {
		// Any signed line already in this home, this session's or another's, means the old key went missing: a new
		// session started after the loss is logged too, not only the one it happened in.
		signed, _ := filepath.Glob(filepath.Join(s.sessions(), "*.sigs"))
		if prev != zeroPrev || len(signed) > 0 {
			s.logError("sign "+key, errors.New("this home's signing key was missing and a new one was made: lines signed before now are signed by the old key, the rest by the new one"))
		}
	}
	text := sigText(key, first, next, rOff, rb, mOff, mb, prev)
	priv := k.Private()
	l := SigLine{Line: text, Key: claimrecord.AuthorizedKey(priv.Public().(ed25519.PublicKey)),
		Signature: string(claimrecord.SignSSH(priv, SigNamespace, []byte(text)))}
	b, err := json.Marshal(l)
	if err != nil {
		return err
	}
	return appendFile(base+".sigs", append(b, '\n'))
}

// Verification is what VerifySession found.
type Verification struct {
	Session      string
	Lines        int      // signature lines read
	Key          string   // the key the lines are signed with (the first line's)
	Keys         []string // all keys that lines are signed with, in order: more than one when the home's key was replaced meanwhile
	RecordBytes  int64    // the size of sessions/<id>.jsonl
	SignedRecord int64    // how many of its bytes, from the start, signed lines cover without a break
	Problems     []string // anything that fails: a bad signature, a broken chain, a hash that differs, bytes no line covers
	Omitted      int      // problems found past MaxProblems, counted but not kept
}

// MaxProblems is how many problems a Verification keeps; the rest are counted in Omitted. A file of junk lines finds
// one per line, and listing a million of them helps nobody.
const MaxProblems = 100

func (v *Verification) add(p string) {
	if len(v.Problems) >= MaxProblems {
		v.Omitted++
		return
	}
	v.Problems = append(v.Problems, p)
}

// OK: every byte of both files is covered by a signed line that verifies, in one unbroken chain, by the expected key.
func (v Verification) OK() bool { return len(v.Problems) == 0 && v.Lines > 0 }

// VerifySession checks sessions/<id>.sigs against the session's two files. wantKey is the public key the lines must be
// signed with ("ssh-ed25519 <base64>"); empty means this home's own key, and each it had before up to the last line that key
// signed here (signingkeys.go).
func VerifySession(s Store, ss Session, wantKey string) (Verification, error) {
	v := Verification{Session: ss.ID}
	var g signers
	if wantKey == "" {
		// verify never makes a key: with none in this home there is nothing to check against but --key
		if _, err := os.Stat(filepath.Join(s.Dir, "passlist.key")); err != nil {
			return v, errors.New("this home has no signing key (passlist.key): pass the key the record should be signed with, --key \"ssh-ed25519 …\"")
		}
		var err error
		if g, err = s.signers(); err != nil {
			return v, err
		}
	} else {
		g.present = strings.TrimSpace(wantKey)
		if f := strings.Fields(wantKey); len(f) >= 2 {
			g.present = f[0] + " " + f[1] // a comment after the key is not part of it
		}
	}
	base := strings.TrimSuffix(ss.File, ".jsonl")
	rec, err := os.ReadFile(ss.File)
	if err != nil {
		return v, err
	}
	man, err := os.ReadFile(base + ".manifests.jsonl")
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return v, err
	}
	v.RecordBytes = int64(len(rec))
	sigs, err := os.ReadFile(base + ".sigs")
	if errors.Is(err, os.ErrNotExist) {
		v.add("no signature file: this session was recorded before the kit signed its record, or the file was removed")
		return v, nil
	}
	if err != nil {
		return v, err
	}
	own, earlier := g.ownLines(fileKey(ss.ID), sigs), false

	prev := zeroPrev
	var rEnd, mEnd, nextSeq int64
	broken := false // a break in the record's coverage: SignedRecord stops counting there
	r := bufio.NewReader(bytes.NewReader(sigs))
	for n := 1; ; n++ {
		raw, rerr := r.ReadBytes('\n')
		if len(bytes.TrimSpace(raw)) == 0 {
			if rerr == io.EOF {
				break
			}
			if rerr != nil {
				return v, rerr
			}
			continue
		}
		v.Lines++
		bad := func(format string, a ...any) {
			v.add(fmt.Sprintf("signature line %d: ", n) + fmt.Sprintf(format, a...))
		}
		var l SigLine
		if err := json.Unmarshal(raw, &l); err != nil {
			bad("not a signature line: %v", err)
			broken = true
			if rerr != nil {
				break
			}
			continue
		}
		if v.Key == "" {
			v.Key = l.Key
		}
		if !slices.Contains(v.Keys, l.Key) && len(v.Keys) < MaxProblems {
			v.Keys = append(v.Keys, l.Key)
		}
		if !own(v.Lines-1, l.Key) {
			bad("%s", g.notOwn(l.Key))
			earlier = true
		} else if err := claimrecord.VerifySSH(l.Key, SigNamespace, []byte(l.Line), []byte(l.Signature)); err != nil {
			bad("the signature does not verify: %v", err)
		}
		m := reSigText.FindStringSubmatch(l.Line)
		if m == nil {
			bad("the signed text is not in the %s form", SigFormat)
			broken = true
		} else {
			numBad := false
			num := func(i int) int64 {
				x, err := strconv.ParseInt(m[i], 10, 64)
				if err != nil {
					numBad = true
					return 0
				}
				return x
			}
			for _, i := range []int{2, 3, 4, 5, 7, 8} {
				num(i)
			}
			if numBad {
				// a number past int64 is no range of any file: name it, never compute with it
				bad("a number in the signed text is out of range")
				broken = true
				m = nil
			}
		}
		if m != nil {
			num := func(i int) int64 { x, _ := strconv.ParseInt(m[i], 10, 64); return x }
			if m[1] != fileKey(ss.ID) {
				bad("signs session %s, not %s", m[1], fileKey(ss.ID))
			}
			if m[10] != prev {
				bad("the chain is broken: it follows a line with sha256 %s, the line before it has %s", m[10], prev)
				broken = true
			}
			if num(2) != nextSeq {
				bad("covers sequences from %d, the line before ended at %d", num(2), nextSeq)
			}
			if num(3) < num(2) {
				// a line's own sequences run forwards, or it is no append the recorder made
				bad("its sequences run backwards: %d..%d", num(2), num(3))
			}
			check := func(what string, data []byte, off, size int64, sum string, end *int64) {
				if off != *end {
					bad("the %s range starts at byte %d, but the line before ended at byte %d: bytes %d to %d are not covered", what, off, *end, *end, off)
					if what == "record" {
						broken = true
					}
				}
				// off and size are each in [0, MaxInt64]; compare without adding them, so no sum overflows
				if n := int64(len(data)); off > n || size > n-off {
					bad("the %s range %d+%d runs past the file's end (%d bytes): the file was cut", what, off, size, len(data))
					if what == "record" {
						broken = true
					}
					*end = n // never off+size: it may not fit in an int64
					return
				} else if h := sha256.Sum256(data[off : off+size]); hex.EncodeToString(h[:]) != sum {
					bad("the %s bytes %d+%d changed since they were signed", what, off, size)
					if what == "record" {
						broken = true
					}
				}
				*end = off + size
			}
			check("record", rec, num(4), num(5), m[6], &rEnd)
			check("manifests", man, num(7), num(8), m[9], &mEnd)
			nextSeq = num(3)
			if !broken {
				v.SignedRecord = rEnd
			}
		}
		sum := sha256.Sum256([]byte(l.Line))
		prev = hex.EncodeToString(sum[:])
		if rerr != nil {
			break
		}
	}
	// The closing summary is always kept, past the cap: it is the line a reader needs most.
	if v.Lines == 0 {
		v.Problems = append(v.Problems, "the signature file holds no lines")
	}
	if earlier && g.problem != "" {
		v.Problems = append(v.Problems, "the keys this home had before are not known: "+g.problem)
	}
	if rEnd < int64(len(rec)) {
		v.Problems = append(v.Problems, fmt.Sprintf("the record's bytes %d to %d are not covered by any signed line", rEnd, len(rec)))
	}
	if mEnd < int64(len(man)) {
		v.Problems = append(v.Problems, fmt.Sprintf("the manifests' bytes %d to %d are not covered by any signed line", mEnd, len(man)))
	}
	return v, nil
}
