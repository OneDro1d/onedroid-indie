// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"fmt"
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
	// unbacked: why the signed record does not back what the transcript shows of this call: it proves nothing then
	unbacked string
}

// runSet is every run of a cited command (oldest first), the runs of the same text in other folders, and the newest
// of those.
type runSet struct {
	runs              []cmdRun
	others            []cmdRun
	elseSeq           int64
	elseDir, elseCite string
	cmds              map[string]string // every command of the session's transcript
	leftOut           bool              // and some were left out of it
	unknownSeq        int64             // the newest run of the same text whose folder is not known: it proves nothing, but it ran (0: none)
	unknownRan        string            // that call's whole command, as it ran
	unknownCd         bool              // the cited text names a folder the call's does not
}

// unknown is what to say of a run whose folder is not known: the call as the record has it, never as it is cited. A cited
// `cd X && Y` is not said to have run when only Y did.
func (rs runSet) unknown(show func(string) string) string {
	s := fmt.Sprintf("record #%d ran `%s`, but the folder it ran in is not known (another call of the same message may have changed folder, or Claude Code's transcript names none, or two)", rs.unknownSeq, show(rs.unknownRan))
	if rs.unknownCd {
		s += ", so not that it ran in the folder you cite"
	}
	return s
}

// folderHidden says whether the folders of this session's runs must not be shown. A folder is a computed path
// (filepath.Clean, or the shell's own), and a key in it that this changed (`A//B`, `A/`) no longer matches the person's
// registered key, so scrubbing the path does not hide it. The commands it was computed from decide, and which did is not
// known for sure (a `cd`, a function, a script that is sourced): every command of the session. When one holds a key or
// another secret, was redacted already, or is not kept, no folder is shown. It fails closed, and costs only the place in
// a message. Not seen: a key in no one command whole (cut by a quote, a backslash or two variables), and a folder no
// command names (the first one, or one kept over /clear).
func (rs runSet) folderHidden(clean func(string) string) bool {
	if rs.leftOut {
		return true
	}
	for _, c := range rs.cmds {
		if strings.Contains(c, "[REDACTED") || clean(c) != c {
			return true
		}
	}
	return false
}

// notShown is said in the place of a folder that folderHidden hides.
const notShown = "in another folder, which is not shown (a command of this session holds a key or another secret, or is not kept whole)"

// matchRuns finds the runs of the cited command, meant in dir (the folder the session is in): each call of the
// session's signed record, up to upTo (0: all), whose whole command in Claude Code's transcript is exactly the cited
// text (sameCommand) in the folder the call ran in, and which the record backs (the record's own text of the call is
// the transcript's, folded). `onedroid claims hash` and the turn audit both decide by this, so they cannot disagree.
func matchRuns(entries []recordEntry, outs map[string]verdict.CallOutput, cited, dir string, upTo int64) runSet {
	rs := runSet{elseSeq: -1}
	if len(entries) == 0 {
		return rs
	}
	session := entries[0].SessionID
	cmds, _ := transcriptCommands(session)
	dirs := transcriptCallDirs(session)
	rs.cmds, rs.leftOut = cmds, transcriptLeftOut(session)
	for _, en := range entries {
		if en.Kind != record.KindToolCall || en.ToolUseID == "" || (upTo > 0 && en.Sequence > upTo) {
			continue
		}
		ran, ok := cmds[en.ToolUseID]
		if !ok || !recordBacks(en, ran) {
			continue
		}
		rdir := callDir(dirs, en.ToolUseID)
		conflicting := rdir == verdict.ConflictingCwd // written on two lines that differ: which ran is not known
		refused := strings.HasPrefix(en.Summary, "refused")
		succeeded := callSucceeded(entries, en) // from the signed record: a failed call's cd may not have run
		if !conflicting && sameCommandAt(cited, dir, ran, rdir, succeeded) {
			o, have, why := outputOf(outs, en.ToolUseID)
			rs.runs = append(rs.runs, cmdRun{en: en, out: o, haveOut: have, refused: refused, unbacked: why})
			continue
		}
		if f, c, ok := ranElsewhere(cited, dir, ran, rdir, succeeded); ok && !refused && !conflicting {
			o, have, why := outputOf(outs, en.ToolUseID)
			rs.others = append(rs.others, cmdRun{en: en, out: o, haveOut: have, dir: f, cite: c, unbacked: why})
			rs.elseSeq, rs.elseDir, rs.elseCite = en.Sequence, f, c
			continue
		}
		if (rdir == "" || conflicting) && !refused && sameText(cited, dir, ran, succeeded) {
			_, text := splitCd(trimEnds(cited), "")
			rs.unknownSeq, rs.unknownRan = en.Sequence, trimEnds(ran)
			rs.unknownCd = trimEnds(cited) != trimEnds(ran) && text != trimEnds(cited)
		}
	}
	return rs
}

// outputOf is what a call printed and why the signed record does not back it. A call the reader does not name was not
// compared.
func outputOf(outs map[string]verdict.CallOutput, id string) (out string, have bool, why string) {
	o, have := outs[id]
	if !have {
		return "", false, "its result in Claude Code's transcript was not held against the session's signed record"
	}
	return o.Text, true, o.Why
}

// sameText says whether ran, a call whose folder is not known, is the cited command's text, the folder aside. It decides
// what is said about the call, never a mark.
func sameText(cited, dir, ran string, succeeded bool) bool {
	_, want, _, got := cdSides(cited, dir, ran, "", succeeded)
	return got == want || trimEnds(cited) == trimEnds(ran)
}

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
