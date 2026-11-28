// Package account adds up the turns one checkout owns over a range of transcript bytes: from
// a base reading state (the mark, or a commit's start) to the end of every file, within a
// time budget. It reads, attributes (internal/attrib) and tallies; it writes nothing itself.
package account

import (
	"path/filepath"
	"strings"
	"time"

	"github.com/OneDro1d/onedroid-indie/internal/attrib"
	"github.com/OneDro1d/onedroid-indie/internal/mark"
	"github.com/OneDro1d/onedroid-indie/internal/prices"
	"github.com/OneDro1d/onedroid-indie/internal/transcript"
)

// Self is the checkout asking.
type Self struct {
	Top  string       // the checkout's top folder (as git prints it)
	Repo *attrib.Repo // its repository (rule 4, the branch)
	// LazyRepo: Repo is nil and is read (attrib.Open, several git calls) only when a message
	// first reaches rule 4, so a commit with nothing new to read starts no git for it.
	LazyRepo bool
	Res      *attrib.Resolver
	Roots    []string // Claude Code projects folders
}

// Key is the checkout's id among owners.
// It is the real folder (symbolic links resolved), the same key attrib's Resolver gives owners.
func (s Self) Key() string { return attrib.RealKey(s.Top) }

// Result is one run.
type Result struct {
	Store   *transcript.Store
	Tally   *mark.Tally
	Partial bool // the budget ran out; Store and Tally are progress, not a range to commit
	Bytes   int64
}

// Window bounds a run: lines stamped before Since or at or after Until are skipped; reading
// stops at Deadline. Zero values do not bound.
type Window struct {
	Since, Until, Deadline time.Time
}

// Run reads on from store (which it advances) and adds this checkout's shares into tally.
func Run(self Self, store *transcript.Store, tally *mark.Tally, w Window) Result {
	if tally == nil {
		tally = mark.NewTally()
	}
	tr := &attrib.Tracker{Res: self.Res}
	res := transcript.Scan(self.Roots, store, transcript.Options{Since: w.Since, Until: w.Until, Deadline: w.Deadline, Final: true, Observer: tr})
	me := self.Key()
	var branchOwner func(cwd, branch string) string
	if self.Repo != nil {
		branchOwner = self.Repo.BranchOwner
	} else if self.LazyRepo {
		var repo *attrib.Repo
		tried := false
		branchOwner = func(cwd, branch string) string {
			if cwd == "" || branch == "" {
				return "" // rule 4 needs both; no need to read the repository
			}
			if !tried {
				tried = true
				repo, _ = attrib.Open(self.Top)
			}
			if repo == nil {
				return ""
			}
			return repo.BranchOwner(cwd, branch)
		}
	}
	for _, m := range res.Messages {
		fs := store.Files[m.File]
		if fs == nil {
			fs = &transcript.FileState{}
		}
		owners, rule := tr.Owners(fs, m, branchOwner)
		if len(owners) == 0 {
			tally.Unowned.Add(m.Tokens)
			continue
		}
		share, ok := attrib.Share(m.Tokens, owners, me)
		if !ok {
			tally.Others.Add(m.Tokens)
			continue
		}
		var rest transcript.Tokens
		rest = m.Tokens
		rest = minus(rest, share)
		tally.Others.Add(rest)
		day := "unknown"
		if !m.At.IsZero() {
			day = m.At.UTC().Format("2006-01-02")
		}
		tally.Add(prices.Key(m.Model, m.Fast), day, string(rule), mainTranscript(m), share, !m.Adjust)
	}
	// Every message read is attributed: the turns none can still need leave the state.
	for _, fs := range store.Files {
		if fs != nil && len(fs.Turns) > 0 {
			attrib.PruneTurns(fs)
		}
	}
	tally.Skips.Resumed += res.Skips.Resumed
	tally.Skips.Synthetic += res.Skips.Synthetic
	tally.Skips.Malformed += res.Skips.Malformed
	tally.Skips.Early += res.Skips.Early
	return Result{Store: store, Tally: tally, Partial: res.Partial, Bytes: res.Bytes}
}

func minus(a, b transcript.Tokens) transcript.Tokens {
	return transcript.Tokens{Input: a.Input - b.Input, Output: a.Output - b.Output, CacheRead: a.CacheRead - b.CacheRead, CacheWrite5m: a.CacheWrite5m - b.CacheWrite5m, CacheWrite1h: a.CacheWrite1h - b.CacheWrite1h}
}

// mainTranscript is the session's own transcript for a message: its file, or for a
// sub-agent's file the <session>.jsonl beside the session folder above subagents/.
func mainTranscript(m transcript.Message) string {
	if !m.Sub {
		return m.File
	}
	dir := filepath.Dir(m.File)
	for i := 0; i < 6; i++ {
		if filepath.Base(dir) == m.Session {
			return dir + ".jsonl"
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			break
		}
		dir = parent
	}
	return ""
}

// PromptKey reads a session's first prompt for a ticket key (find gets the text, answers the
// key). The text is not kept; only the key comes back.
func PromptKey(mainFile string, find func(text string) string) string {
	if mainFile == "" || find == nil {
		return ""
	}
	session := strings.TrimSuffix(filepath.Base(mainFile), ".jsonl")
	key := ""
	transcript.FirstPrompt(transcript.File{Path: mainFile, Session: session}, 4<<20, func(text string) {
		key = find(text)
	})
	return key
}
