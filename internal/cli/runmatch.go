// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"path/filepath"
	"strings"

	"github.com/OneDro1d/onedroid-indie/internal/verdict"
	"github.com/OneDro1d/onedroid-indie/record"
)

// cmdRun is one call that ran exactly the cited text in the cited folder.
type cmdRun struct {
	en      recordEntry
	out     string // what it printed, as Claude Code recorded it
	haveOut bool   // its result is in the transcript
	refused bool   // the kit refused it: it never ran
	dir     string // for a run in another folder: that folder, and how to cite it there
	cite    string
}

// runSet is every run of a cited command (oldest first), the runs of the same text in other folders, and the newest
// of those.
type runSet struct {
	runs              []cmdRun
	others            []cmdRun
	elseSeq           int64
	elseDir, elseCite string
	unknownSeq        int64 // the newest run of the same text whose folder is not known: it proves nothing, but it ran (0: none)
}

// matchRuns finds the runs of the cited command, meant in dir (the folder the session is in): each call of the
// session's signed record, up to upTo (0: all), whose whole command in Claude Code's transcript is exactly the cited
// text (sameCommand) in the folder the call ran in, and which the record backs (the record's own text of the call is
// the transcript's, folded). `onedroid claims hash` and the turn audit both decide by this, so they cannot disagree.
func matchRuns(entries []recordEntry, outs map[string]string, cited, dir string, upTo int64) runSet {
	rs := runSet{elseSeq: -1}
	if len(entries) == 0 {
		return rs
	}
	session := entries[0].SessionID
	cmds, _ := transcriptCommands(session)
	dirs := transcriptCallDirs(session)
	for _, en := range entries {
		if en.Kind != record.KindToolCall || en.ToolUseID == "" || (upTo > 0 && en.Sequence > upTo) {
			continue
		}
		ran, ok := cmds[en.ToolUseID]
		if !ok || !recordBacks(en, ran) {
			continue
		}
		rdir := callDir(dirs, en.ToolUseID)
		if rdir == verdict.ConflictingCwd { // written on two lines that differ: which ran is not known
			continue
		}
		refused := strings.HasPrefix(en.Summary, "refused")
		succeeded := callSucceeded(entries, en) // from the signed record: a failed call's cd may not have run
		if sameCommandAt(cited, dir, ran, rdir, succeeded) {
			o, have := outs[en.ToolUseID]
			rs.runs = append(rs.runs, cmdRun{en: en, out: o, haveOut: have, refused: refused})
			continue
		}
		if f, c, ok := ranElsewhere(cited, dir, ran, rdir, succeeded); ok && !refused {
			o, have := outs[en.ToolUseID]
			rs.others = append(rs.others, cmdRun{en: en, out: o, haveOut: have, dir: f, cite: c})
			rs.elseSeq, rs.elseDir, rs.elseCite = en.Sequence, f, c
			continue
		}
		if rdir == "" && !refused && sameText(cited, dir, ran, succeeded) {
			rs.unknownSeq = en.Sequence
		}
	}
	return rs
}

// sameText says whether ran, a call whose folder is not known, is the cited command's text, the folder aside. It decides
// what is said about the call, never a mark.
func sameText(cited, dir, ran string, succeeded bool) bool {
	_, want, _, got := cdSides(cited, dir, ran, "", succeeded)
	return got == want || trimEnds(cited) == trimEnds(ran)
}

// unknownFolder is why a call that ran proves nothing, and what to do: said by `claims hash` and the turn audit alike.
const unknownFolder = "the folder it ran in is not known (another call of the same message may have changed folder, or Claude Code's transcript names none)"

// recordBacks says whether the signed record's text of a call is the transcript's whole command, folded as the record
// folds it (its start, when the record cut it): the transcript is Claude Code's file, the record is the kit's.
func recordBacks(en recordEntry, ran string) bool {
	kept, wasCut, ok := commandText(en.Summary)
	if !ok {
		return false
	}
	f := foldCommand(ran)
	return (!wasCut && f == kept) || (wasCut && strings.HasPrefix(f, kept))
}

// sameDir says whether two folders are the same folder: the same path, or the same once symlinks are resolved. An
// unknown folder ("") is never the same as any.
func sameDir(a, b string) bool {
	if a == "" || b == "" {
		return false
	}
	if a == b {
		return true
	}
	ra, err1 := filepath.EvalSymlinks(a)
	rb, err2 := filepath.EvalSymlinks(b)
	return err1 == nil && err2 == nil && ra == rb
}
