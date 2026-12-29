// SPDX-License-Identifier: Apache-2.0

package recorder

import (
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
	signed, unsigned, why = splitEntries(s, session, base)
	// as SignedCalls: the end is also unsigned while a hook appends
	for end := time.Now().Add(appendWait); why == whyOpenEnd; time.Sleep(20 * time.Millisecond) {
		_, err := os.Lstat(base + ".lock")
		signed, unsigned, why = splitEntries(s, session, base)
		if err != nil || time.Now().After(end) {
			break
		}
	}
	return signed, unsigned, why
}

func splitEntries(s Store, session, base string) (signed, unsigned []record.Entry, why string) {
	next := int64(0) // the files in the order signedCalls reads them, for the same reason
	if b, err := os.ReadFile(base + ".seq"); err == nil {
		next, _ = strconv.ParseInt(strings.TrimSpace(string(b)), 10, 64)
	}
	sigs, serr := os.ReadFile(base + ".sigs")
	rec, rerr := os.ReadFile(base + ".jsonl")
	man, merr := os.ReadFile(base + ".manifests.jsonl")
	from, to := int64(0), int64(0)
	switch key, kerr := homePublicKey(s); {
	case errors.Is(rerr, os.ErrNotExist) || errors.Is(serr, os.ErrNotExist):
		why = whyNoSignatures
	case rerr != nil || serr != nil || merr != nil && !errors.Is(merr, os.ErrNotExist):
		why = whyUnreadable
	case kerr != nil:
		why = whyNoKey
	default:
		if from, to = signedSpan(session, key, sigs, rec, man); to != int64(len(rec)) {
			why = whyOpenEnd
		} else if from > 0 {
			why = whyBrokenBefore
		}
	}
	last := int64(-1)
	eachLine(rec, func(start, end int64, line []byte) {
		var e record.Entry
		if json.Unmarshal(line, &e) != nil {
			return
		}
		last = max(last, e.Sequence)
		if start >= from && end <= to {
			signed = append(signed, e)
		} else {
			unsigned = append(unsigned, e)
		}
	})
	if why == "" && next > last+1 {
		why = whyCutOff
	}
	return signed, unsigned, why
}
