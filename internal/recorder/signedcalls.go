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
	whyChanged      = "the session's record changed while it was read"
)

// SignedCalls is what the session's signed record says of its Bash calls and file edits, for the verdict to hold the
// transcript against. A call backs something only when its entries, and everything after them, are covered by signed
// lines that verify in one chain, and a hash counts only from manifests that they cover too. An entry no such line covers
// may count against a claim, never for it: it leaves its call unbacked, and once the call has a signed entry nothing else
// is read from an unsigned one, so where the call stands is what its signed entries say. A record whose end no signed line
// covers backs nothing: what stood there may have been a later call. It never fails: what cannot be read backs nothing,
// and Why says so.
func SignedCalls(s Store, session string) *verdict.Recorded {
	base := filepath.Join(s.sessions(), fileKey(session))
	r, tail := signedCalls(s, session, base)
	open := tail.open(tail.man)
	// The end is also unsigned while a hook that runs at the same time appends (a sub-agent's call): read it again once
	// that is over.
	quiet := 0 // looks in a row with no append under way
	for end := time.Now().Add(appendWait); open; time.Sleep(20 * time.Millisecond) {
		if _, err := os.Lstat(base + ".lock"); err != nil {
			quiet++
		} else {
			quiet = 0
		}
		had := tail.man
		r, tail = signedCalls(s, session, base)
		open = tail.open(had)
		if quiet == 2 || time.Now().After(end) {
			break
		}
	}
	if open && r.Why == "" {
		r.Why = whyOpenEnd
	}
	return r
}

// appendWait is how long SignedCalls waits for an append to end; a var so a test can lower it.
var appendWait = 3 * time.Second

// unsignedTail: rec, the record's last entries are not covered by a signed line; man, the size of the manifests, and
// manSigned, how far signed lines cover them.
type unsignedTail struct {
	rec            bool
	manSigned, man int64
}

// open says whether the end is not signed, for a reader whose last look saw had bytes of manifests. An append writes the
// manifests first, so those that came since then may wait for their signature; those that were there may not.
func (t unsignedTail) open(had int64) bool { return t.rec || t.manSigned < min(had, t.man) }

// signedCalls reads the record once.
func signedCalls(s Store, session, base string) (r *verdict.Recorded, tail unsignedTail) {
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
	var entries, manifests span
	if r.Why == "" {
		if g, err := s.signers(); err != nil {
			r.Why = whyNoKey
		} else {
			entries, manifests = signedSpan(session, g, sigs, rec, man)
			tail = unsignedTail{entries.to != int64(len(rec)), manifests.to, int64(len(man))}
			if tail.rec {
				r.Why = whyOpenEnd
			}
		}
	}

	hashes, output := map[string]string{}, map[string]bool{}
	eachLine(man, func(start, end int64, line []byte) {
		var m record.Manifest
		if manifests.covers(start, end) && json.Unmarshal(line, &m) == nil {
			hashes[m.EvidenceRef], output[m.EvidenceRef] = m.SHA256Whole, m.Kind == record.EvidenceToolOutput
		}
	})
	last := int64(-1)
	bySigned := map[string]bool{} // the calls with a signed entry
	subs, noted := false, false   // a sub-agent has started; an entry of a call says that it is a sub-agent's
	eachLine(rec, func(start, end int64, line []byte) {
		var e record.Entry
		if json.Unmarshal(line, &e) != nil {
			return
		}
		signed := entries.covers(start, end)
		if signed {
			last = max(last, e.Sequence)
			subs = subs || e.Kind == record.KindSubagentStart
			noted = noted || e.ToolUseID != "" && e.AgentInstanceID != ""
		}
		if e.ToolUseID == "" || !verdict.RecordsTool(e.ToolName) {
			return
		}
		c, known := r.Calls[e.ToolUseID]
		if signed && known && !bySigned[e.ToolUseID] {
			// what unsigned entries said of it (its place above all) is forgotten; that they are there is not
			c = verdict.RecordedCall{Unsigned: whyBroken}
		}
		bySigned[e.ToolUseID] = bySigned[e.ToolUseID] || signed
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
		if c.At.IsZero() { // the entry of the call itself is not there, or not signed
			c.Seq, c.At = e.Sequence, e.TSAgent
		}
		c.SubAgent = c.SubAgent || signed && e.AgentInstanceID != ""
		c.MaybeSub = c.MaybeSub || subs && !noted
		if c.Unsigned == "" && !signed {
			c.Unsigned = whyBroken
		}
		r.Calls[e.ToolUseID] = c
	})
	if r.Why == "" && next > last+1 {
		r.Why = whyCutOff
	}
	return r, tail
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

// span is a part of a file, from its first byte to the byte after its last.
type span struct{ from, to int64 }

func (s span) covers(start, end int64) bool { return start >= s.from && end <= s.to }

// signedSpan is the part of the record, and of its manifests, after the last break in the signature lines: from the first
// byte to the last that valid lines, each following the one before, cover. Empty when the last line does not hold.
// (VerifySession names every problem for a person; this keeps only what still holds.)
func signedSpan(session string, g signers, sigs, rec, man []byte) (entries, manifests span) {
	own, at := g.ownLines(fileKey(session), sigs), -1
	prev := zeroPrev
	var rEnd, mEnd, nextSeq int64
	eachLine(sigs, func(_, _ int64, raw []byte) {
		if len(raw) == 0 {
			return
		}
		at++
		// nothing up to here holds; the next line then starts past rEnd, so what follows it may hold again
		broken := func() { entries, manifests = span{int64(len(rec)), 0}, span{int64(len(man)), 0} }
		var l SigLine
		if json.Unmarshal(raw, &l) != nil {
			broken()
			return
		}
		sum := sha256.Sum256([]byte(l.Line))
		follows := prev
		prev = hex.EncodeToString(sum[:])
		m := reSigText.FindStringSubmatch(l.Line)
		if m == nil || !own(at, l.Key) || m[1] != fileKey(session) ||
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
			entries.from, manifests.from = rOff, mOff // what was before this line may have been cut or changed: only what follows holds
		}
		rEnd, mEnd, nextSeq = rOff+rLen, mOff+mLen, next
		entries.to, manifests.to = rEnd, mEnd
	})
	return entries, manifests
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
