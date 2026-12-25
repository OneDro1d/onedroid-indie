// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"fmt"
	"io"
	"strings"
	"unicode/utf8"

	"github.com/OneDro1d/onedroid-indie/internal/recorder"
	"github.com/OneDro1d/onedroid-indie/internal/shellcmd"
	"github.com/OneDro1d/onedroid-indie/internal/verdict"
	"github.com/OneDro1d/onedroid-indie/record"
)

// Matching a claimed command to the session record's tool calls (onedroid witness).
//
// A claim cites one command; the agent often ran it chained (`cd dir && go test ./... && go vet ./...`, `a; b`,
// `a | b`). The matcher is internal/shellcmd, the one the verdict uses too, and it works as an allowlist: a command is a
// plain match only when it is a top-level simple command that must have run (the whole line, a part after `&&` when the
// record shows the call succeeded, a part after `;` when no earlier part can stop the line, behind assignments that
// cannot change what runs, with trailing pipes and redirections). A part that cannot have run is not a match (after
// `||`, `false &&`, exit, exec, in a branch or function that never runs, in a heredoc body, a comment or an argument).
// Anything else that holds the command (inside if/while/for/case, `{ }`, `( )`, `$( )`, a called function, behind
// timeout, nice, env, xargs, sudo or `!`, in the background, after a set -e) is a match WITH a note saying that whether
// it ran is not proven by the record. A call with arguments beyond the claimed command (`-run X`, a path filter) or with
// settings such as GOFLAGS is a match with a note naming them. A part after `&&` ran only if what came before
// succeeded: a note, unless the record shows the call succeeded and the line joins its parts with `&&` alone. The
// record folds line breaks to spaces, so a comment or a heredoc is read to the end of the line, or to its delimiter
// word: what follows is never matched on the strength of a guess. (The legacy test pointer, a test name, is looked up as
// text inside the summary: namesCommand.)
//
// The record keeps the first 200 characters of a command (recorder.oneLine). A part after the cut is not in the
// record: it is read from Claude Code's transcript on this machine when that holds the call (by tool_use id), and the
// output says so; otherwise the output says the record cut the command.

// recordCut is how many characters of a command the record keeps (recorder summaryText).
const recordCut = 200

// shellTokens splits a command line into words and operators (shellcmd.Tokens).
func shellTokens(s string) []string { return shellcmd.Tokens(s) }

// commandText is the command a tool call's summary holds: "Bash: <cmd>" or "refused: Bash: <cmd>" give <cmd>, and cut
// says the record cut it (the summary ends with "…").
func commandText(summary string) (cmd string, cut, ok bool) {
	s := strings.TrimPrefix(strings.TrimPrefix(summary, "refused, session paused: "), "refused: ")
	i := strings.Index(s, ": ")
	if i <= 0 || (s[:i] != "Bash" && s[:i] != "PowerShell") {
		return "", false, false
	}
	cmd = s[i+2:]
	if k, c := strings.CutSuffix(cmd, "…"); c {
		return k, true, true
	}
	return cmd, false, true
}

// foldCommand folds white space to one space, as the record does.
func foldCommand(s string) string { return strings.Join(strings.Fields(s), " ") }

// cmdMatch is the outcome of matching a claimed command to one tool call.
type cmdMatch struct {
	Found, Cut, AfterCut bool
	Notes                []string // caveats the witness must see with a match
	Skipped              string   // why a place where the claim occurs is not a match
}

const msgExtra = "ran with extra arguments: "

// matchLine matches the cited command in a command line (shellcmd). succeeded: the record shows the call succeeded.
func matchLine(line, claimed string, succeeded bool) cmdMatch {
	var m cmdMatch
	for _, h := range shellcmd.Find(line, claimed) {
		if h.Never != "" {
			m.Skipped = h.Never
			continue
		}
		notes := h.Unproven(succeeded)
		if len(h.Extra) > 0 {
			notes = append(notes, msgExtra+strings.Join(h.Extra, " ")+" (a narrower run than the one cited)")
		}
		notes = append(notes, h.Notes...)
		if !m.Found || len(notes) < len(m.Notes) {
			m.Found, m.Notes = true, notes
		}
	}
	if m.Found {
		m.Skipped = ""
	}
	return m
}

// matchCommandDetail says whether a tool call's summary holds the claimed command as one of its commands, and with
// what caveats. Cut reports a match on a cut summary's kept start (the claim is longer than the kept text and begins
// with it); AfterCut, that the summary was cut and the claim was not found in the kept part (it may lie after the cut).
func matchCommandDetail(summary, claimed string, succeeded bool) cmdMatch {
	if len(shellTokens(foldCommand(claimed))) == 0 {
		return cmdMatch{}
	}
	cmd, wasCut, ok := commandText(summary)
	if !ok {
		return cmdMatch{}
	}
	text := cmd
	if wasCut {
		text = "" // the last word may have been cut in the middle: never matched on its own
		if i := strings.LastIndex(cmd, " "); i >= 0 {
			text = cmd[:i]
		}
	}
	m := matchLine(text, claimed, succeeded)
	if m.Found {
		return m
	}
	if wasCut {
		// legacy rule: the claimed command begins with the (long enough) text the record kept
		if utf8.RuneCountInString(cmd) >= cutPrefixMin && strings.HasPrefix(foldCommand(claimed), cmd) {
			m.Found, m.Cut = true, true
			return m
		}
		m.AfterCut = true
	}
	return m
}

// matchCommand is matchCommandDetail without the caveats, for a call whose success the record does not show.
func matchCommand(summary, claimed string) (found, cut, afterCut bool) {
	m := matchCommandDetail(summary, claimed, false)
	return m.Found, m.Cut, m.AfterCut
}

// fullCmds caches Claude Code's transcript commands by transcript path.
var fullCmds = map[string]map[string]string{}

// fullCmdsLeftOut says, by the same path, that the read of it left a command out (verdict.FullCommandsLeftOut).
var fullCmdsLeftOut = map[string]bool{}

// unbacked caches, by the same path, why the session's signed record does not back a call (recordWhy).
var unbacked = map[string]map[string]string{}

// recordWhy is why the session's signed record does not back the command or the output Claude Code's transcript shows for
// call id: "" when it does.
func recordWhy(session, id string) string {
	path, err := verdict.TranscriptPath(session)
	if err != nil {
		return ""
	}
	if _, ok := unbacked[path]; !ok {
		unbacked[path] = verdict.Unbacked(path, recorder.SignedCalls(recorder.Store{Dir: recorder.Home()}, session, path))
	}
	return unbacked[path][id]
}

// transcriptCommands returns the full Bash commands of the session's Claude Code transcript, by tool_use id.
func transcriptCommands(session string) (map[string]string, error) {
	path, err := verdict.TranscriptPath(session)
	if err != nil {
		return nil, err
	}
	if m, ok := fullCmds[path]; ok {
		return m, nil
	}
	m, leftOut, err := verdict.FullCommandsLeftOut(path)
	if err != nil {
		return nil, err
	}
	fullCmds[path], fullCmdsLeftOut[path] = m, leftOut
	return m, nil
}

// transcriptLeftOut says whether transcriptCommands left a command of the session out.
func transcriptLeftOut(session string) bool {
	path, err := verdict.TranscriptPath(session)
	return err == nil && fullCmdsLeftOut[path]
}

// transcriptCallDirs returns the folder each Bash call of the session ran in, by tool_use id, from Claude Code's
// transcript (none for a call whose line has no cwd: the caller takes the session's folder then).
func transcriptCallDirs(session string) map[string]string {
	path, err := verdict.TranscriptPath(session)
	if err != nil {
		return map[string]string{}
	}
	m, err := verdict.CallDirs(path)
	if err != nil {
		return map[string]string{}
	}
	return m
}

// callDir is the folder call id ran in, as the transcript says; "" (unknown) when its line has no cwd. An unknown
// folder proves no folder: a command is then the same only with an absolute `cd <folder> &&` on both sides.
func callDir(dirs map[string]string, id string) string { return dirs[id] }

// evHit is one tool call that holds the cited command. transcriptCmd is set when the match is in Claude Code's
// transcript (the part after the record's cut), not in the signed record.
type evHit struct {
	en            recordEntry
	m             cmdMatch
	transcriptCmd string
}

// cmdEvidence is everything the record (and, for a cut command, the transcript) holds for one cited command.
type cmdEvidence struct {
	hits       []evHit
	skipped    []string      // places the command occurs that are not a match, with the reason
	cutCalls   []recordEntry // calls the record cut, where the part cited may lie after the cut
	mismatched []recordEntry // cut calls whose transcript command does not start like the signed record's
	later      []recordEntry // calls that hold the command but came after the block's turn end: not evidence for it
	refused    []recordEntry // calls that hold the command but were refused by the kit: they did not run
	nbash      int
	terr       error
}

// laterNote is what the witness is told of a call that came after the claims block's turn end.
const laterNote = "ran after the claims block was written"

// maxHits is how many matching calls are shown.
const maxHits = 3

// transcriptOnly says whether a cited command is matched only in Claude Code's transcript, not in the signed record.
func transcriptOnly(entries []recordEntry, command string, upTo int64) bool {
	if command == "" {
		return false
	}
	ev := gatherCommandEvidence(entries, command, upTo)
	return len(ev.hits) > 0 && ev.hits[0].transcriptCmd != ""
}

// maxShownCommand bounds the transcript command printed.
const maxShownCommand = 2000

// showCommandEvidence prints what the record holds for a cited command (or, with legacy, a test name).
func showCommandEvidence(w io.Writer, entries []recordEntry, command, test string, upTo int64) {
	if command == "" {
		legacyTestEvidence(w, entries, test)
		return
	}
	ev := gatherCommandEvidence(entries, command, upTo)
	shown := ev.hits
	if len(shown) > maxHits {
		shown = shown[:maxHits]
	}
	for _, en := range ev.refused {
		fmt.Fprintf(w, "    record #%d: %s (refused by the kit: this call did not run, so it is no evidence that the command ran)\n", en.Sequence, en.Summary)
	}
	for _, en := range ev.later {
		fmt.Fprintf(w, "    record #%d: %s (%s: it is not evidence for this block)\n", en.Sequence, en.Summary, laterNote)
	}
	for _, h := range shown {
		fmt.Fprintf(w, "    record #%d: %s\n", h.en.Sequence, h.en.Summary)
		if h.transcriptCmd != "" {
			shown := h.transcriptCmd
			if r := []rune(shown); len(r) > maxShownCommand {
				shown = string(r[:maxShownCommand]) + "… (shown cut)"
			}
			fmt.Fprintf(w, "    transcript command: %s\n", shown)
			fmt.Fprintf(w, "    (the record keeps only the first %d characters of this command; the part you cite is after the cut, and is matched in the whole command in Claude Code's transcript on this machine, which is not the signed record; it starts with the text the record kept)\n", recordCut)
		}
		for _, n := range h.m.Notes {
			fmt.Fprintf(w, "    note: %s\n", n)
		}
		if h.m.Cut {
			fmt.Fprintln(w, "    (the record keeps only the start of this command: the rest is not checked here)")
		}
	}
	if len(ev.hits) > 0 {
		for _, en := range ev.mismatched {
			fmt.Fprintf(w, "    the transcript does not match the signed record for record #%d: its command does not start with the text the record kept, so it was not used for that call\n", en.Sequence)
		}
		return
	}
	fmt.Fprintln(w, "    no tool call in this session's record names it (the output hash cannot be checked here: re-run it)")
	if ev.nbash == 0 {
		fmt.Fprintln(w, "    why: the record holds no Bash tool call at all")
		return
	}
	fmt.Fprintf(w, "    why: %d Bash command(s) in the record; each was read as a shell command line (split at &&, ||, ;, | and into groups, conditions and wrappers), and none has this command as a top-level command that ran (a call that only mentions the text, in an argument, a quoted string, a comment or a heredoc, does not count; one that holds it inside a condition, a group or a substitution is shown with a note, not as a plain match)\n", ev.nbash)
	for _, sk := range ev.skipped {
		fmt.Fprintf(w, "    why: %s\n", sk)
	}
	for _, en := range ev.mismatched {
		fmt.Fprintf(w, "    why: the transcript does not match the signed record for record #%d: its command does not start with the text the record kept, so it was not used for that call\n", en.Sequence)
	}
	if len(ev.cutCalls) > 0 {
		var ids []string
		for _, en := range ev.cutCalls {
			ids = append(ids, fmt.Sprintf("#%d", en.Sequence))
		}
		why := "Claude Code's transcript holds no matching command for them"
		if ev.terr != nil {
			why = "Claude Code's transcript could not be read here (" + oneLineErr(ev.terr) + ")"
		}
		fmt.Fprintf(w, "    why: the record keeps only the first %d characters of a command, and %d call(s) were cut (record %s): the part you cite may be after the cut, and %s\n",
			recordCut, len(ev.cutCalls), strings.Join(ids, ", "), why)
	}
}

// callSucceeded: the record holds a tool result for the call (Claude Code's PostToolUse, which a failed call does not
// send) and no tool failure.
func callSucceeded(entries []recordEntry, call recordEntry) bool {
	if call.ToolUseID == "" {
		return false
	}
	ok := false
	for _, en := range entries {
		if en.ToolUseID != call.ToolUseID {
			continue
		}
		switch en.Kind {
		case record.KindToolFailure:
			return false
		case record.KindToolResult:
			ok = true
		}
	}
	return ok
}

func oneLineErr(err error) string { return foldCommand(err.Error()) }

// legacyTestEvidence is the matching a test pointer has always had: the name inside a summary.
func legacyTestEvidence(w io.Writer, entries []recordEntry, needle string) {
	hits := 0
	for _, en := range entries {
		if en.Kind != record.KindToolCall {
			continue
		}
		if found, cut := namesCommand(en.Summary, needle); found {
			fmt.Fprintf(w, "    record #%d: %s\n", en.Sequence, en.Summary)
			if cut {
				fmt.Fprintln(w, "    (the record keeps only the start of this command: the rest is not checked here)")
			}
			if hits++; hits == 3 {
				break
			}
		}
	}
	if hits == 0 {
		fmt.Fprintln(w, "    no tool call in this session's record names it (the output hash cannot be checked here: re-run it)")
	}
}
