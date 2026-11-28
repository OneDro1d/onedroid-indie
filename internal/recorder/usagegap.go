// SPDX-License-Identifier: Apache-2.0

package recorder

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	tx "github.com/OneDro1d/onedroid-indie/internal/transcript"
	"github.com/OneDro1d/onedroid-indie/record"
)

// A Stop hook reads at most usageReadCap bytes of the transcript, and the count resumes at the next hook, so a
// capped read is a deferral, not a loss. The record is append-only (and signed), so the deferral cannot be taken
// back: it is written once per session as a collection_gap, and when SessionEnd later counts the usage in full a
// second entry, usageResolved, closes it. A closing is written only when the usage provably covers the transcript:
// every assistant message of it (and of its sub-agents' transcripts) has a usage row, and the transcript is not
// smaller than the deferral had read. Both entries carry numbers so a reader can check that: the deferral says how
// far the read got ("read_to" bytes of "size"), the closing says how big the transcript was ("covers") and how many
// messages it counted. gapTally lets a closing cancel only the earlier deferrals it covers; a closing with nothing to
// close changes nothing, and every ordinary gap keeps counting. A count that is not proven at SessionEnd writes its
// own, ordinary gap that says what is missing.
const (
	usageDeferredPrefix = "usage count deferred at Stop:"
	usageDeferredText   = usageDeferredPrefix + " the transcript was read only up to the per-hook size or time cap; " +
		"the rest is counted at the next hook or at SessionEnd (deferred, not lost)"
	usageResolved = "usage counted in full at SessionEnd: the deferral recorded at Stop is closed"
)

// usageCoverBudget bounds the full scan that proves the coverage at SessionEnd; a scan that hits it proves nothing.
var usageCoverBudget = 20 * time.Second

// numAfter reads the integer that follows key (for example "read_to=") in a summary.
func numAfter(s, key string) (int64, bool) {
	i := strings.Index(s, key)
	if i < 0 {
		return 0, false
	}
	j := i + len(key)
	k := j
	for k < len(s) && s[k] >= '0' && s[k] <= '9' {
		k++
	}
	n, err := strconv.ParseInt(s[j:k], 10, 64)
	return n, err == nil
}

// gapTally counts a record's collection_gap entries as a person should see them: a deferred-usage gap counts until a
// later usageResolved entry that covers it closes it, and the closing entry itself is not a gap.
type gapTally struct {
	other   int
	pending []int64 // bytes read when each standing deferral was recorded
}

func (g *gapTally) add(e record.Entry) {
	if e.Kind != record.KindCollectionGap {
		return
	}
	switch {
	case strings.HasPrefix(e.Summary, usageDeferredPrefix):
		to, _ := numAfter(e.Summary, "read_to=")
		g.pending = append(g.pending, to)
	case strings.HasPrefix(e.Summary, usageResolved):
		covers, ok := numAfter(e.Summary, "covers=")
		if !ok {
			return // a closing that does not say what it covers closes nothing
		}
		kept := g.pending[:0]
		for _, to := range g.pending {
			if to > covers {
				kept = append(kept, to)
			}
		}
		g.pending = kept
	default:
		g.other++
	}
}

func (g gapTally) n() int { return g.other + len(g.pending) }

// countedGaps are the collection_gap entries of es that still stand, in order.
func countedGaps(es []record.Entry) []record.Entry {
	var out []record.Entry
	for _, e := range es {
		switch {
		case e.Kind != record.KindCollectionGap:
		case strings.HasPrefix(e.Summary, usageDeferredPrefix):
			out = append(out, e)
		case strings.HasPrefix(e.Summary, usageResolved):
			covers, ok := numAfter(e.Summary, "covers=")
			if !ok {
				continue
			}
			kept := out[:0]
			for _, o := range out {
				to, _ := numAfter(o.Summary, "read_to=")
				if !strings.HasPrefix(o.Summary, usageDeferredPrefix) || to > covers {
					kept = append(kept, o)
				}
			}
			out = kept
		default:
			out = append(out, e)
		}
	}
	return out
}

func tallyOfEntries(es []record.Entry) gapTally {
	var g gapTally
	for _, e := range es {
		g.add(e)
	}
	return g
}

// usageProgress is where the saved read of the session's main transcript stands: the offset and the size seen.
func usageProgress(s Store, session, transcriptPath string) (offset, size int64) {
	b, err := os.ReadFile(filepath.Join(UsageDir(s), fileKey(session)) + ".state.json")
	if err != nil {
		return 0, 0
	}
	var st usageState
	if json.Unmarshal(b, &st) != nil || st.Files[transcriptPath] == nil {
		return 0, 0
	}
	f := st.Files[transcriptPath]
	return f.Offset, f.Size
}

// usageLostFile names a transcript the saved state lists that is now missing, or smaller than its saved offset. A
// listed file was there at a hook; at offset 0 it was listed but not reached before the hook's time budget ran out,
// so none of it was counted. The coverage scan only walks files that exist, so what was never counted from such a
// file is invisible to it: coverage is not proven. "" when every listed file is still at least as large as its offset.
func usageLostFile(s Store, session string) string {
	b, err := os.ReadFile(filepath.Join(UsageDir(s), fileKey(session)) + ".state.json")
	if err != nil {
		return ""
	}
	var st usageState
	if json.Unmarshal(b, &st) != nil {
		return ""
	}
	var lost []string
	for p, f := range st.Files {
		if f == nil {
			continue
		}
		if fi, err := os.Stat(p); err != nil || fi.Size() < max(f.Offset, f.Size) {
			lost = append(lost, filepath.Base(p))
		}
	}
	sort.Strings(lost)
	return strings.Join(lost, ", ")
}

// deferUsage records that a Stop hook counted only part of the transcript: once per standing deferral, however many
// capped Stops follow. A deferral that a closing entry has closed does not stand: a session resumed after SessionEnd
// that is capped again records a new one.
func deferUsage(s Store, session, transcriptPath string, now time.Time) {
	if es, err := sessionEntries(s, session); err == nil && len(tallyOfEntries(es).pending) > 0 {
		return
	}
	off, size := usageProgress(s, session, transcriptPath)
	gap(s, session, now, fmt.Sprintf("%s [read_to=%d size=%d]", usageDeferredText, off, size))
}

// usageCoverage scans the session's transcripts in full (no per-hook cap) and says how many assistant messages carry
// tokens and how many of them have no row in the session's usage rows. A scan that cannot finish is an error: not
// proven.
func usageCoverage(s Store, session, transcriptPath string) (total, missing int, err error) {
	have := map[string]bool{}
	if f, oerr := os.Open(filepath.Join(UsageDir(s), fileKey(session)+".jsonl")); oerr == nil {
		defer f.Close()
		sc := bufio.NewScanner(f)
		sc.Buffer(make([]byte, 1<<20), 16<<20)
		for sc.Scan() {
			var u record.UsageRow
			if json.Unmarshal(sc.Bytes(), &u) == nil {
				have[u.MessageID] = true
			}
		}
		if err := sc.Err(); err != nil {
			return 0, 0, err
		}
	} else if !errors.Is(oerr, os.ErrNotExist) {
		return 0, 0, oerr
	}
	deadline := time.Now().Add(usageCoverBudget)
	seen := map[string]bool{}
	for _, f := range usageFiles(transcriptPath, session) {
		var st tx.FileState
		res, rerr := tx.ReadFile(f, &st, tx.Options{Final: true, Deadline: deadline})
		if rerr != nil {
			if errors.Is(rerr, os.ErrNotExist) && f.Sub {
				continue
			}
			return 0, 0, rerr
		}
		if res.Partial || res.Capped {
			return 0, 0, errors.New("the scan hit its time bound")
		}
		for _, m := range res.Messages {
			if m.Adjust || seen[m.ID] {
				continue
			}
			seen[m.ID] = true
			total++
			if !have[m.ID] {
				missing++
			}
		}
	}
	return total, missing, nil
}

// resolveUsage closes a Stop deferral once SessionEnd has counted the usage in full, and only when that is proven:
// the usage rows cover every assistant message of the transcript and the transcript is not smaller than the
// deferral had read. It writes nothing for a session with no deferral standing; when the proof fails it writes an
// ordinary gap that says what is missing and leaves the deferral standing.
func resolveUsage(s Store, session, transcriptPath string, now time.Time) {
	es, err := sessionEntries(s, session)
	if err != nil {
		return
	}
	pending := tallyOfEntries(es).pending
	if len(pending) == 0 {
		return
	}
	if lost := usageLostFile(s, session); lost != "" {
		gap(s, session, now, "usage not counted in full at SessionEnd: a transcript a hook had listed is now missing or smaller than what was read, so its coverage could not be proven: "+lost)
		return
	}
	total, missing, err := usageCoverage(s, session, transcriptPath)
	switch {
	case err != nil:
		gap(s, session, now, "usage not counted in full at SessionEnd: the coverage of the transcript could not be proven: "+errClass(err))
		return
	case missing > 0:
		gap(s, session, now, fmt.Sprintf("usage not counted in full at SessionEnd: %d of %d assistant messages in the transcript have no usage row", missing, total))
		return
	}
	var size int64
	if fi, err := os.Stat(transcriptPath); err == nil {
		size = fi.Size()
	}
	var most int64
	for _, to := range pending {
		if to > most {
			most = to
		}
	}
	if size < most {
		gap(s, session, now, fmt.Sprintf("usage not counted in full at SessionEnd: the transcript is %d bytes, smaller than the %d bytes a Stop had read", size, most))
		return
	}
	gap(s, session, now, fmt.Sprintf("%s [covers=%d msgs=%d]", usageResolved, size, total))
}
