// SPDX-License-Identifier: Apache-2.0

package recorder

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/OneDro1d/onedroid-indie/record"
)

// SplitEntries reads a session's entries and parts them by the record's signatures: signed holds those that signed lines
// cover which verify in one chain, unsigned the others. An unsigned entry may count against a claim, never for it. why
// says what is wrong with the record as a whole, "" when nothing is: a signed entry still stands then, but what came
// after it may be missing.
func SplitEntries(s Store, session string) (signed, unsigned []record.Entry, why string) {
	base := filepath.Join(s.sessions(), fileKey(session))
	onceAppended(base, func() bool {
		signed, unsigned, why = splitEntries(s, session, base)
		return why == whyOpenEnd
	})
	return signed, unsigned, why
}

// PrefixSigned says why signed lines that verify in one chain do not cover the first bytes of a session's record, prefix, from
// its first byte to its last; "" when they do. It asks for bytes and not for entries: what cannot be read as an entry, or
// names another number than its own, is part of a hash of prefix all the same. What stands after prefix does not matter
// unless it breaks the chain.
func PrefixSigned(s Store, session string, prefix []byte) (why string) {
	base := filepath.Join(s.sessions(), fileKey(session))
	onceAppended(base, func() bool {
		var rec []byte
		var entries span
		rec, entries, _, why = readSigned(s, session, base)
		switch {
		case why != "" && why != whyOpenEnd && why != whyBrokenBefore:
			return false
		case !bytes.HasPrefix(rec, prefix):
			why = whyChanged
		case entries.covers(0, int64(len(prefix))):
			why = ""
		}
		return why == whyOpenEnd
	})
	return why
}

// onceAppended calls look until it does not say that the record's end is open. As in SignedCalls: the end is also unsigned
// while a hook appends, so two looks in a row with no append under way decide.
func onceAppended(base string, look func() (open bool)) {
	open, quiet := look(), 0
	for end := time.Now().Add(appendWait); open; time.Sleep(20 * time.Millisecond) {
		if _, err := os.Lstat(base + ".lock"); err != nil {
			quiet++
		} else {
			quiet = 0
		}
		open = look()
		if quiet == 2 || time.Now().After(end) {
			break
		}
	}
}

// readSigned reads the record once: its bytes, the part of them that signed lines cover, and the number the next entry gets.
func readSigned(s Store, session, base string) (rec []byte, entries span, next int64, why string) {
	// the files in the order signedCalls reads them, for the same reason
	if b, err := os.ReadFile(base + ".seq"); err == nil {
		next, _ = strconv.ParseInt(strings.TrimSpace(string(b)), 10, 64)
	}
	sigs, serr := os.ReadFile(base + ".sigs")
	rec, rerr := os.ReadFile(base + ".jsonl")
	man, merr := os.ReadFile(base + ".manifests.jsonl")
	switch key, kerr := homePublicKey(s); {
	case errors.Is(rerr, os.ErrNotExist) || errors.Is(serr, os.ErrNotExist):
		why = whyNoSignatures
	case rerr != nil || serr != nil || merr != nil && !errors.Is(merr, os.ErrNotExist):
		why = whyUnreadable
	case kerr != nil:
		why = whyNoKey
	default:
		if entries, _ = signedSpan(session, key, sigs, rec, man); entries.to != int64(len(rec)) {
			why = whyOpenEnd
		} else if entries.from > 0 {
			why = whyBrokenBefore
		}
	}
	return rec, entries, next, why
}

func splitEntries(s Store, session, base string) (signed, unsigned []record.Entry, why string) {
	rec, entries, next, why := readSigned(s, session, base)
	last := int64(-1)
	eachLine(rec, func(start, end int64, line []byte) {
		var e record.Entry
		if json.Unmarshal(line, &e) != nil {
			return
		}
		if entries.covers(start, end) {
			last = max(last, e.Sequence)
			signed = append(signed, e)
		} else {
			unsigned = append(unsigned, e)
		}
	})
	if (why == "" || why == whyBrokenBefore) && next > last+1 { // of the two a cut end is the one to know
		why = whyCutOff
	}
	return signed, unsigned, why
}
