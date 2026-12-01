// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"fmt"
	"path/filepath"
	"regexp"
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
	cmds              map[string]string // every command of the session's transcript
	unknownSeq        int64             // the newest run of the same text whose folder is not known: it proves nothing, but it ran (0: none)
	unknownRan        string            // that call's whole command, as it ran
	unknownCd         bool              // the cited text names a folder the call's does not
}

// unknown is what to say of a run whose folder is not known: the call as the record has it, never as it is cited. A cited
// `cd X && Y` is not said to have run when only Y did.
func (rs runSet) unknown(show func(string) string) string {
	s := fmt.Sprintf("record #%d ran `%s`, but the folder it ran in is not known (another call of the same message may have changed folder, or Claude Code's transcript names none)", rs.unknownSeq, show(rs.unknownRan))
	if rs.unknownCd {
		s += ", so not that it ran in the folder you cite"
	}
	return s
}

// reMover is a command word that changes the folder. Not only where it can be one (`"cd"`, `cd\` and a line break, a
// `cd` inside `$(...)` or eval): a command that holds it anywhere may have.
var reMover = regexp.MustCompile(`\b(?:cd|chdir|pushd)\b`)

// folderHidden says whether the folders of this session's runs must not be shown. A folder is a computed path
// (filepath.Clean, or the shell's own), and a key in it that this changed (`A//B`, `A/`) no longer matches the person's
// registered key, so scrubbing the path does not hide it. The texts it was computed from decide: every command of the
// session that holds a word that changes the folder (reMover; the call's own too). The whole command is scrubbed, not
// the folder's text: a variable, a quote, a line continuation or a substitution can stand between the word and it.
// So a key or another secret anywhere in such a command hides every folder in this audit: it fails closed. What it does
// not see is a folder that no command of the session names (the session's first folder, kept over /clear, or moved by a
// person's own `! cd`).
func (rs runSet) folderHidden(clean func(string) string) bool {
	for _, c := range rs.cmds {
		if reMover.MatchString(c) && clean(c) != c {
			return true
		}
	}
	return false
}

// notShown is said in the place of a folder that folderHidden hides.
const notShown = "in another folder, which is not shown (a command that names it holds a key or another secret)"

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
	rs.cmds = cmds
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
			_, text := splitCd(trimEnds(cited), "")
			rs.unknownSeq, rs.unknownRan = en.Sequence, trimEnds(ran)
			rs.unknownCd = trimEnds(cited) != trimEnds(ran) && text != trimEnds(cited)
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
