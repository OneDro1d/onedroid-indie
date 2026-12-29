// SPDX-License-Identifier: Apache-2.0

package recorder

import (
	"bytes"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/OneDro1d/onedroid-indie/claimrecord"
	"github.com/OneDro1d/onedroid-indie/internal/passlist"
	"github.com/OneDro1d/onedroid-indie/internal/verdict"
	"github.com/OneDro1d/onedroid-indie/record"
)

// Why a call's entries back nothing.
const (
	whyNoRecord   = "Indie has no signed record of this session, and Claude Code's transcript alone proves nothing"
	whyNoKey      = "this home has no signing key, so the session's record cannot be checked"
	whyUnreadable = "the session's signed record could not be read"
	whyBroken     = "the session's record is not signed without a break from this call on (onedroid sessions verify says where)"
	whyOpenEnd    = "the session's record is not signed without a break up to its end (onedroid sessions verify says where)"
	whyCutOff     = "entries were cut off the end of the session's signed record"
	// for a reader of single entries (SplitEntries): the part before the break is not signed, the rest is
	whyBrokenBefore = "the session's record is not signed without a break from its start (onedroid sessions verify says where)"
	whyNoSignatures = "the session's record has no signatures (onedroid sessions verify)"
)

// SignedCalls is what the session's signed record says of its Bash calls and file edits, for the verdict to hold the
// transcript against. A call backs something only when its entries, and everything after them, are covered by signed
// lines that verify in one chain. An entry no such line covers may count against a claim, never for it: that a sub-agent
// made the call, that the kit refused it, and when it was made are taken from signed entries only. A record whose end no
// signed line covers backs nothing: what stood there may have been a later call. It never fails: what cannot be read
// backs nothing, and Why says so.
func SignedCalls(s Store, session string) *verdict.Recorded {
	base := filepath.Join(s.sessions(), fileKey(session))
	r, openEnd := signedCalls(s, session, base)
	// The end is also unsigned while a hook that runs at the same time appends (a sub-agent's call): read it again once
	// that is over.
	for end := time.Now().Add(appendWait); openEnd; time.Sleep(20 * time.Millisecond) {
		_, err := os.Lstat(base + ".lock")
		r, openEnd = signedCalls(s, session, base)
		if err != nil || time.Now().After(end) {
			break
		}
	}
	return r
}

// appendWait is how long SignedCalls waits for an append to end; a var so a test can lower it.
var appendWait = 3 * time.Second

// signedCalls reads the record once. openEnd: its last entries are not covered by a signed line.
func signedCalls(s Store, session, base string) (r *verdict.Recorded, openEnd bool) {
	r = &verdict.Recorded{Calls: map[string]verdict.RecordedCall{}}
	// An append writes the manifests, the record, its signature line and then .seq. They are read the other way round,
	// so an append that runs meanwhile only leaves bytes at the end that no signature line read here covers.
	next := int64(0)
	if b, err := os.ReadFile(base + ".seq"); err == nil {
		next, _ = strconv.ParseInt(strings.TrimSpace(string(b)), 10, 64)
	}
	sigs, serr := os.ReadFile(base + ".sigs")
	rec, rerr := os.ReadFile(base + ".jsonl")
	man, merr := os.ReadFile(base + ".manifests.jsonl")
	switch {
	case errors.Is(rerr, os.ErrNotExist) || errors.Is(serr, os.ErrNotExist):
		r.Why = whyNoRecord
	case rerr != nil || serr != nil || merr != nil && !errors.Is(merr, os.ErrNotExist):
		r.Why = whyUnreadable
	}
	from, to := int64(0), int64(0)
	if r.Why == "" {
		if key, err := homePublicKey(s); err != nil {
			r.Why = whyNoKey
		} else {
			from, to = signedSpan(session, key, sigs, rec, man)
			if openEnd = to != int64(len(rec)); openEnd {
				r.Why = whyOpenEnd
			}
		}
	}

	hashes, output := map[string]string{}, map[string]bool{}
	eachLine(man, func(_, _ int64, line []byte) {
		var m record.Manifest
		if json.Unmarshal(line, &m) == nil {
			hashes[m.EvidenceRef], output[m.EvidenceRef] = m.SHA256Whole, m.Kind == record.EvidenceToolOutput
		}
	})
	last := int64(-1)
	eachLine(rec, func(start, end int64, line []byte) {
		var e record.Entry
		if json.Unmarshal(line, &e) != nil {
			return
		}
		last = max(last, e.Sequence)
		if e.ToolUseID == "" || !verdict.RecordsTool(e.ToolName) {
			return
		}
		c, known := r.Calls[e.ToolUseID]
		signed := start >= from && end <= to
		switch e.Kind {
		case record.KindToolCall:
			in := hashes[e.EvidenceRef]
			if known && c.Input != "" && c.Input != in {
				c.Unsigned = "the session's signed record holds this call twice, with two commands"
			}
			c.Tool, c.Seq, c.At, c.Input = e.ToolName, e.Sequence, e.TSAgent, in
			c.Refused = signed && strings.HasPrefix(e.Summary, "refused")
		case record.KindToolResult:
			out := hashes[e.EvidenceRef]
			if c.Answered && !c.Failed && c.Output != out {
				c.Unsigned = "the session's signed record holds two results of this call"
			}
			if c.Answered = true; !c.Failed {
				c.Done, c.DoneAt, c.Output = e.Sequence, e.TSAgent, out
			}
		case record.KindToolFailure:
			c.Answered, c.Failed, c.Done, c.DoneAt, c.Output = true, true, e.Sequence, e.TSAgent, "" // a result written beside it does not undo it
			if output[e.EvidenceRef] {                                                               // an older record has a hash of the whole hook payload here
				c.Output = hashes[e.EvidenceRef]
			}
		default:
			return
		}
		if c.At.IsZero() {
			c.At = e.TSAgent
		}
		c.SubAgent = c.SubAgent || signed && e.AgentInstanceID != ""
		if c.Unsigned == "" && !signed {
			c.Unsigned = whyBroken
		}
		r.Calls[e.ToolUseID] = c
	})
	if r.Why == "" && next > last+1 {
		r.Why = whyCutOff
	}
	return r, openEnd
}

// homePublicKey is the public key this home signs its records with. It never makes one.
func homePublicKey(s Store) (string, error) {
	if _, err := os.Stat(filepath.Join(s.Dir, "passlist.key")); err != nil {
		return "", err
	}
	k, _, err := passlist.LoadOrCreateKey(s.Dir)
	if err != nil {
		return "", err
	}
	return claimrecord.AuthorizedKey(k.Private().Public().(ed25519.PublicKey)), nil
}

// eachLine calls fn with each line of b, without its line break, and where it starts and ends in b (the break included).
func eachLine(b []byte, fn func(start, end int64, line []byte)) {
	for at := 0; at < len(b); {
		end := len(b)
		if i := bytes.IndexByte(b[at:], '\n'); i >= 0 {
			end = at + i + 1
		}
		fn(int64(at), int64(end), bytes.TrimSpace(b[at:end]))
		at = end
	}
}

// signedSpan is the part of the record after the last break in its signature lines: from the first byte to the last
// that valid lines, each following the one before, cover. Empty when the last line does not hold. (VerifySession names
// every problem for a person; this keeps only what still holds.)
func signedSpan(session, key string, sigs, rec, man []byte) (from, to int64) {
	prev := zeroPrev
	var rEnd, mEnd, nextSeq int64
	eachLine(sigs, func(_, _ int64, raw []byte) {
		if len(raw) == 0 {
			return
		}
		// nothing up to here holds; the next line then starts past rEnd, so what follows it may hold again
		broken := func() { from, to = int64(len(rec)), 0 }
		var l SigLine
		if json.Unmarshal(raw, &l) != nil {
			broken()
			return
		}
		sum := sha256.Sum256([]byte(l.Line))
		follows := prev
		prev = hex.EncodeToString(sum[:])
		m := reSigText.FindStringSubmatch(l.Line)
		if m == nil || l.Key != key || m[1] != fileKey(session) ||
			claimrecord.VerifySSH(l.Key, SigNamespace, []byte(l.Line), []byte(l.Signature)) != nil {
			broken()
			return
		}
		var n [6]int64
		for i, g := range []int{2, 3, 4, 5, 7, 8} {
			x, err := strconv.ParseInt(m[g], 10, 64)
			if err != nil {
				broken()
				return
			}
			n[i] = x
		}
		first, next, rOff, rLen, mOff, mLen := n[0], n[1], n[2], n[3], n[4], n[5]
		if !holds(rec, rOff, rLen, m[6]) || !holds(man, mOff, mLen, m[9]) {
			broken()
			return
		}
		if follows != m[10] || first != nextSeq || rOff != rEnd || mOff != mEnd {
			from = rOff // what was before this line may have been cut or changed: only what follows holds
		}
		rEnd, mEnd, nextSeq = rOff+rLen, mOff+mLen, next
		to = rEnd
	})
	return from, to
}

// holds says whether data's bytes off to off+size have this sha256.
func holds(data []byte, off, size int64, sum string) bool {
	n := int64(len(data))
	if off > n || size > n-off {
		return false
	}
	h := sha256.Sum256(data[off : off+size])
	return hex.EncodeToString(h[:]) == sum
}
