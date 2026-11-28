// SPDX-License-Identifier: Apache-2.0

package recorder

// usage.go — tokens and cost per assistant message, spooled for the plane. At each Stop and at
// SessionEnd the hook reads what the session's transcript (and its sub-agents' transcripts) added since the last read,
// prices each message at the kit's price list, and appends one record.UsageRow per message to usage/<session>.jsonl.
// `onedroid sync` sends the rows beside the entries (internal/plane). Nothing of the text is kept: counts, model, time,
// price row date, commit.
//
// One count per message (VR-I6): the transcript reader hands a message over once (internal/transcript: at Stop the
// last message stays open, since its next lines may not be written yet; SessionEnd hands everything over). When a later
// line of a message already handed over carried more output, the reader hands over the difference (Adjust): that is
// the message's next part.

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"math/big"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/OneDro1d/onedroid-indie/internal/gitx"
	"github.com/OneDro1d/onedroid-indie/internal/prices"
	tx "github.com/OneDro1d/onedroid-indie/internal/transcript"
	"github.com/OneDro1d/onedroid-indie/record"
)

// UsageDir holds usage/<session>.jsonl (the rows) and usage/<session>.state.json (where each transcript's reading stands).
func UsageDir(s Store) string { return filepath.Join(s.Dir, "usage") }

type usageState struct {
	Files map[string]*tx.FileState `json:"files"`           // transcript path → reading state
	Parts map[string]int           `json:"parts,omitempty"` // message id → last part written (ids still in a file's Done)
}

// usageReadCap is the most bytes of one transcript a single hook reads. The read resumes from the saved offset, so a
// larger file is counted over several hooks; a var so a test can lower it.
var usageReadCap int64 = 64 << 20

// usageBudget is the most time one hook spends reading transcripts; what is left waits for the next hook.
var usageBudget = 3 * time.Second

// errUsageCut says a transcript was only read up to the per-hook byte or time cap.
var errUsageCut = errors.New("transcript read cut at the per-hook size or time cap; counting resumes from the saved offset at the next hook")

// errUsageShrunk says a transcript is smaller than where its reading stood: it was cut or replaced.
var errUsageShrunk = errors.New("transcript is smaller than the saved read offset (cut or replaced): not counted again")

// usageFiles are the transcripts a session's usage is counted from: the main one and its sub-agents'.
func usageFiles(transcriptPath, session string) []tx.File {
	files := []tx.File{{Path: transcriptPath, Session: session}}
	subs, _ := filepath.Glob(filepath.Join(strings.TrimSuffix(transcriptPath, ".jsonl"), "subagents", "*.jsonl"))
	for _, p := range subs {
		files = append(files, tx.File{Path: p, Session: session, Sub: true})
	}
	return files
}

// spoolUsage reads what the session's transcripts added and appends the rows. final hands every open message over
// (SessionEnd). It answers how many rows it wrote.
func spoolUsage(s Store, session, transcriptPath string, final bool, now time.Time) (int, error) {
	if err := os.MkdirAll(UsageDir(s), 0o700); err != nil {
		return 0, err
	}
	base := filepath.Join(UsageDir(s), fileKey(session))
	unlock, err := lock(base+".lock", 500*time.Millisecond, 30*time.Second)
	if err != nil {
		return 0, err
	}
	defer unlock()
	st := usageState{Files: map[string]*tx.FileState{}, Parts: map[string]int{}}
	if b, err := os.ReadFile(base + ".state.json"); err == nil {
		json.Unmarshal(b, &st)
		if st.Files == nil {
			st.Files = map[string]*tx.FileState{}
		}
		if st.Parts == nil {
			st.Parts = map[string]int{}
		}
	}
	files := usageFiles(transcriptPath, session)
	// A transcript smaller than its saved offset, or than the size a hook saw, was cut or replaced: transcripts
	// only grow. Reading it from 0 would count its first messages twice and never the ones past the cut (or none
	// of a file a hook listed but did not reach), so nothing is read: a gap, with the state left as it was.
	for _, f := range files {
		if state := st.Files[f.Path]; state != nil {
			seen := max(state.Offset, state.Size)
			if fi, err := os.Stat(f.Path); err == nil && fi.Size() < seen {
				return 0, fmt.Errorf("%w: %s is %d bytes, a hook had seen %d", errUsageShrunk, filepath.Base(f.Path), fi.Size(), seen)
			}
		}
	}
	list := prices.Default()
	heads := map[string]string{}
	var rows []record.UsageRow
	deadline := time.Now().Add(usageBudget)
	cut := false
	for _, f := range files {
		state := st.Files[f.Path]
		if state == nil {
			state = &tx.FileState{}
			st.Files[f.Path] = state
		}
		res, err := tx.ReadFile(f, state, tx.Options{Final: final, Deadline: deadline, MaxBytes: usageReadCap})
		if err != nil {
			if errors.Is(err, fs.ErrNotExist) && f.Sub {
				continue
			}
			return 0, fmt.Errorf("reading %s: %w", filepath.Base(f.Path), err)
		}
		cut = cut || res.Partial || res.Capped
		for _, m := range res.Messages {
			u := record.UsageRow{SessionID: session, MessageID: m.ID, Model: m.Model, Fast: m.Fast, At: m.At.UTC(),
				Input: m.Tokens.Input, Output: m.Tokens.Output, CacheRead: m.Tokens.CacheRead, CacheWrite: m.Tokens.CacheWrite()}
			if m.Adjust {
				st.Parts[m.ID]++
				u.Part = st.Parts[m.ID]
			}
			if u.At.IsZero() {
				u.At = now.UTC()
			}
			if p, ok := list.At(prices.Key(m.Model, m.Fast), u.At); ok {
				u.CostUSD = costUSD(p.Entry, m.Tokens)
				u.PriceListDate = p.Entry.EffectiveFrom
			}
			if m.CWD != "" {
				h, ok := heads[m.CWD]
				if !ok {
					h, _ = gitx.RunTimeout(2*time.Second, m.CWD, "rev-parse", "HEAD")
					h = strings.TrimSpace(h)
					heads[m.CWD] = h
				}
				u.CommitSHA = h
			}
			if record.ValidateUsage(u) != nil {
				u.CommitSHA = "" // a working tree with no commit yet, or an odd HEAD: the row stands without it
			}
			if err := record.ValidateUsage(u); err != nil {
				continue
			}
			rows = append(rows, u)
		}
	}
	// keep part counters only for messages a reader can still adjust
	live := map[string]bool{}
	for _, state := range st.Files {
		for _, d := range state.Done {
			live[d.ID] = true
		}
	}
	for id := range st.Parts {
		if !live[id] {
			delete(st.Parts, id)
		}
	}
	if len(rows) > 0 {
		var buf []byte
		for _, u := range rows {
			b, _ := json.Marshal(u)
			buf = append(append(buf, b...), '\n')
		}
		if err := appendFile(base+".jsonl", buf); err != nil { // fsynced, like the record
			return 0, err
		}
	}
	b, _ := json.Marshal(st)
	if err := writeAtomic(base+".state.json", b); err != nil {
		return len(rows), err
	}
	if cut {
		return len(rows), errUsageCut // the rows so far stand; the caller records a collection_gap
	}
	return len(rows), nil
}

// costUSD prices tokens at a price row exactly (the row's dollars per million read as decimals), as a decimal string
// with at most 12 places.
func costUSD(e prices.Entry, t tx.Tokens) string {
	sum := new(big.Rat)
	for _, x := range []struct {
		n     int64
		price float64
	}{{t.Input, e.Input}, {t.Output, e.Output}, {t.CacheRead, e.CacheRead}, {t.CacheWrite5m, e.CacheWrite5m}, {t.CacheWrite1h, e.CacheWrite1h}} {
		p, ok := new(big.Rat).SetString(strconv.FormatFloat(x.price, 'f', -1, 64))
		if !ok {
			continue
		}
		sum.Add(sum, p.Mul(p, new(big.Rat).SetInt64(x.n)))
	}
	sum.Quo(sum, big.NewRat(1_000_000, 1))
	s := strings.TrimRight(sum.FloatString(12), "0")
	return strings.TrimSuffix(s, ".")
}
