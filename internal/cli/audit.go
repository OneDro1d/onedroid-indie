// SPDX-License-Identifier: Apache-2.0

package cli

// The turn audit (product decision, 19 Nov 2026: "the stop hook should trigger the check of session claims, prove or disprove them.
// if there are claims that are disproven or not proven, the agent should fix it by itself").
//
// At every Stop, after the recorder has written the turn end, Indie checks what the agent claimed in that turn: the
// sentences of its reply (the verdict) and each row of its claims block (the evidence it points to, matched against the
// session record and Claude Code's transcript). Each claim gets one mark:
//
//	🟢 proven       the record backs it: the test run exited as said, the file line exists, the cited command ran and
//	                the output hash it cites is in what that run printed
//	🔴 disproven    the record says otherwise: the run failed when it said it passed, the file or line is not there,
//	                the kit refused the command it cites
//	🟠 unproven     it could be checked, but the record does not back it: the command never ran, the hash is not in any
//	                run's output, the row is not valid
//	⚪ not checkable an absence or a judgement: shown, never sent back (the agent cannot fix what no record can show)
//
// When a red or orange claim is left, the Stop is sent back to the agent with the list and what would prove each one,
// at most maxFixRounds times per prompt, so the agent fixes its own claims (reruns, corrects, withdraws) and the human
// is not asked to. After that the turn ends with what is left, and the human sees the same list in the end-of-turn
// message. A turn with no claim says nothing.

import (
	"bufio"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"

	"github.com/OneDro1d/onedroid-indie/internal/claims"
	"github.com/OneDro1d/onedroid-indie/internal/recorder"
	"github.com/OneDro1d/onedroid-indie/internal/shellcmd"
	"github.com/OneDro1d/onedroid-indie/internal/verdict"
)

// Marks, worst first.
const (
	markRed    = "🔴"
	markOrange = "🟠"
	markGreen  = "🟢"
	markGrey   = "⚪"
)

// maxFixRounds is how many times one prompt's turn is sent back to fix its claims.
const maxFixRounds = 2

// auditLine is one claim of the turn with its mark.
type auditLine struct {
	Mark   string `json:"mark"`
	ID     string `json:"id,omitempty"` // the block row's id; empty for a sentence of the reply
	Text   string `json:"text"`
	Why    string `json:"why"`
	Prove  string `json:"prove,omitempty"` // what would prove it (red and orange)
	Source string `json:"source"`          // "reply" or "block"
	// Remote is the OneDroid claim witness's answer for this block row, or why it was not checked (remotecheck.go);
	// nil when the remote check is off.
	Remote *remoteInfo `json:"remote,omitempty"`
	// passAfterFail: a reply sentence that says tests pass although the last test run failed (prosesendback.go). Not saved.
	passAfterFail bool
}

// turnAudit is a turn end's audit.
type turnAudit struct {
	Session string      `json:"session_id"`
	Seq     int64       `json:"sequence"`
	Lines   []auditLine `json:"claims"`
	// Witness (B14) is the turn end's word on the claim witness, as `onedroid show` prints it: checked=<n> and
	// the counts, or `claims not checked by witness (<why>)`. Empty when the turn end had no claims to check. The
	// dashboard shows it on the turn.
	Witness string `json:"witness,omitempty"`
	// RemoteFix: the witness's findings go back to the agent with the audit's own red and orange rows (the remote check
	// in fix mode). Cap is how many times the turn may be sent back (0: maxFixRounds). Neither is saved.
	RemoteFix bool `json:"-"`
	Cap       int  `json:"-"`
}

func (a turnAudit) count(mark string) int {
	n := 0
	for _, l := range a.Lines {
		if l.Mark == mark {
			n++
		}
	}
	return n
}

func (a turnAudit) fixable() int {
	n := a.count(markRed) + a.count(markOrange)
	for _, l := range a.Lines {
		if l.Mark != markRed && l.Mark != markOrange && a.witnessFix(l) {
			n++
		}
	}
	return n
}

// rank orders marks worst first.
func rank(m string) int {
	switch m {
	case markRed:
		return 0
	case markOrange:
		return 1
	case markGreen:
		return 2
	}
	return 3
}

func worse(a, b string) string {
	if rank(b) < rank(a) {
		return b
	}
	return a
}

// auditTurn checks the claims of the turn that ended at stopSeq. dir is the folder file pointers are read from.
// v is the verdict built at this Stop (nil when none was): the reply's sentences come from it.
func auditTurn(s recorder.Store, session string, stopSeq int64, dir string, v *verdict.Verdict) turnAudit {
	a := turnAudit{Session: session, Seq: stopSeq}
	// The transcript grows during the session: read it afresh here, and leave the witness's cache as it was.
	saved, savedLeftOut := fullCmds, fullCmdsLeftOut
	fullCmds, fullCmdsLeftOut = map[string]map[string]string{}, map[string]bool{}
	defer func() { fullCmds, fullCmdsLeftOut = saved, savedLeftOut }()
	entries, _ := recorder.SessionEntries(s, session)
	// The reply's sentences, as the verdict saved them at this Stop.
	if v != nil {
		for _, c := range v.Claims {
			l := replyLine(c)
			l.passAfterFail = passAfterFailedRun(v, c)
			a.Lines = append(a.Lines, l)
		}
	}
	// The block's rows, when this turn end kept one.
	ls, _ := recorder.Claims(s, session)
	if len(ls) == 0 {
		return a
	}
	cl := ls[len(ls)-1]
	if !cl.Found || cl.Sequence != stopSeq {
		return a
	}
	if cl.Block == nil {
		a.Lines = append(a.Lines, auditLine{Mark: markOrange, Text: "the claims block", Why: cl.Withheld,
			Prove: "write the block again without the credential", Source: "block"})
		return a
	}
	outs := transcriptOutputs(session)
	clean := memo(scrubber(s)) // before anything is cut short: a cut secret no longer matches
	for _, row := range claims.CheckedRows(*cl.Block) {
		a.Lines = append(a.Lines, blockLine(row, entries, stopSeq, dir, outs, clean))
	}
	return a
}

// replyLine marks one sentence the verdict checked.
func replyLine(c verdict.Claim) auditLine {
	l := auditLine{Text: c.Text, Why: strings.Join(c.Evidence, "; "), Source: "reply"}
	switch {
	case c.Status == verdict.Supported:
		l.Mark = markGreen
	case c.Status == verdict.Contradicted:
		l.Mark = markRed
		l.Prove = "correct or withdraw the sentence, or make it true and rerun what shows it"
	case c.Unproven:
		l.Mark = markOrange
		l.Prove = "rerun the command plainly (not inside a pipe, a condition or a wrapper) and say what it printed"
	default:
		l.Mark = markGrey
	}
	return l
}

// blockLine marks one row of the claims block: the worst of its evidence pointers.
func blockLine(row claims.Checked, entries []recordEntry, upTo int64, dir string, outs map[string]string, clean func(string) string) auditLine {
	l := auditLine{ID: row.ID, Text: row.Text, Source: "block"}
	if len(row.Problems) > 0 {
		l.Mark, l.Why = markOrange, "not valid: "+strings.Join(row.Problems, "; ")
		l.Prove = "write the row again in the format (the onedroid-claims skill): real pointers, a real sha256"
		return l
	}
	if row.Kind == "negative" {
		// an absence: the record cannot show it, whatever command is cited
		l.Mark, l.Why = markGrey, "a statement that something is not there: the record cannot show an absence"
		return l
	}
	if row.Kind == "promise" {
		// what the agent will do: it needs no evidence (the format), and the record cannot show it yet
		l.Mark, l.Why = markGrey, "a promise: the record cannot show what has not happened yet"
		return l
	}
	mark, whys, proves := "", []string(nil), []string(nil)
	for _, raw := range row.Evidence {
		m, why, prove := pointerMark(raw, entries, upTo, dir, outs, clean)
		if mark == "" {
			mark = m
		} else {
			mark = worse(mark, m)
		}
		whys = append(whys, why)
		if prove != "" {
			proves = append(proves, prove)
		}
	}
	if mark == "" {
		mark, whys = markOrange, []string{"no evidence pointer"}
		proves = []string{"point to the file line or the command that shows it"}
	}
	// a quote the cited output does not hold disproves the row; one it holds adds nothing to what the pointers proved
	if quoteMark(row, entries, upTo, dir, outs) {
		mark = worse(mark, markRed)
		whys = append(whys, "the cited output does not contain the quote")
		proves = append(proves, "quote text the cited output really prints (exactly, case kept), or take the quote out of the row")
	}
	l.Mark, l.Why, l.Prove = mark, strings.Join(whys, "; "), strings.Join(proves, "; ")
	if mark == markGreen {
		l.Prove = ""
	}
	return l
}

// pointer is one evidence pointer of a row (the format's fields).
type pointer struct {
	File    string `json:"file"`
	Line    int    `json:"line"`
	Command string `json:"command"`
	Hash    string `json:"output_sha256"`
	Test    string `json:"test"`
	Record  string `json:"record"`
}

func pointerMark(raw json.RawMessage, entries []recordEntry, upTo int64, dir string, outs map[string]string, clean func(string) string) (mark, why, prove string) {
	var p pointer
	if json.Unmarshal(raw, &p) != nil {
		return markOrange, "a pointer that is not an object", "write the pointer as the format says"
	}
	switch {
	case p.File != "":
		got := clean(fileLine(dir, p.File, p.Line))
		// a file inside the project is named from it: the whole folder, repeated per pointer, would crowd out what is
		// wrong; and the agent writes the name, so it is bounded
		why := shortenMiddle(dropProjectDir(dir, got), 400)
		switch {
		case strings.HasPrefix(got, "file not found"), strings.Contains(got, " line(s), no line "):
			return markRed, why, "point to a file and line that exist"
		case strings.HasPrefix(got, "not read"):
			return markOrange, why, "point to a file inside the repository"
		}
		return markGreen, shortLine(dir, got), ""
	case p.Command != "":
		return commandMark(p, entries, upTo, outs, dir, clean)
	case p.Record != "":
		return markGrey, "a record pointer: decided by a person (onedroid witness)", ""
	case p.Test != "":
		return markGrey, "a test name: decided by a person (onedroid witness)", ""
	}
	return markOrange, "a pointer with nothing to check", "point to a file line or a command"
}

// commandMark checks a command pointer: did exactly that command run as its own call in this turn's session before the
// block, and is the output hash it cites the sha256 of what that call printed, as Claude Code recorded it (what
// `onedroid claims hash '<command>'` prints). A hash the agent computed in the shell is not taken: a shell line can
// print any hash it likes, so it proves nothing about the output.
func commandMark(p pointer, entries []recordEntry, upTo int64, outs map[string]string, dir string, clean func(string) string) (mark, why, prove string) {
	cmd := shorten(clean(p.Command), 60)
	// the whole command, not cut: the agent pastes it (redacted when it holds a credential)
	plain := clean(trimEnds(reHashPipe.ReplaceAllString(p.Command, "")))
	rerun := fmt.Sprintf("run `%s` as its own call (no pipe, nothing else in the call), then %s, and cite the hash it prints", plain, hashAsk(plain))
	rs := matchRuns(entries, outs, p.Command, dir, upTo)
	hash := strings.ToLower(p.Hash)
	ran, printed := 0, 0
	for i := len(rs.runs) - 1; i >= 0; i-- { // the newest run first: the one `onedroid claims hash` names
		r := rs.runs[i]
		if r.refused {
			continue
		}
		ran++
		if r.out != "" {
			printed++
		}
		if r.haveOut && hashIn(hash, r.out) {
			return markGreen, fmt.Sprintf("record #%d ran it; the hash is the sha256 of what it printed", r.en.Sequence), ""
		}
	}
	for _, o := range rs.others { // the cited hash is of the same text run in another folder: say which, and how to cite it
		if o.haveOut && hashIn(hash, o.out) {
			if rs.folderHidden(clean) {
				return markOrange, fmt.Sprintf("the hash is of `%s` as it ran %s (record #%d)", cmd, notShown, o.en.Sequence), rerun
			}
			return markOrange, fmt.Sprintf("the hash is of `%s` as it ran in %s (record #%d), not in %s, the folder the session is in", cmd, clean(o.dir), o.en.Sequence, clean(dir)),
				fmt.Sprintf("cite that run as `%s`", clean(o.cite))
		}
	}
	switch {
	case ran > 0 && printed == 0:
		return markOrange, fmt.Sprintf("`%s` ran, but printed nothing: there is no output to cite", cmd), "point to a file line that shows it instead, or withdraw the claim"
	case ran > 0:
		return markOrange, fmt.Sprintf("`%s` ran, but the hash it cites is not the sha256 of what that call printed (a hash the shell printed does not count)", cmd), rerun
	case len(rs.runs) > 0:
		return markRed, fmt.Sprintf("`%s` was refused by the kit: it never ran", cmd), "withdraw the claim, or run something that is allowed"
	case rs.elseDir != "" && rs.folderHidden(clean):
		return markOrange, fmt.Sprintf("`%s` ran %s (record #%d)", cmd, notShown, rs.elseSeq), rerun
	case rs.elseDir != "": // the same text ran, after a cd in an earlier call: say where, so the agent can cite it right
		return markOrange, fmt.Sprintf("`%s` ran in %s, not in %s, the folder the session is in", cmd, clean(rs.elseDir), clean(dir)),
			fmt.Sprintf("cite that run as `%s`, with the hash %s prints", clean(rs.elseCite), hashAsk(clean(rs.elseCite)))
	}
	// nothing ran exactly the text here: say why, when the record knows (a call holding it was refused, or came later)
	switch ev := gatherCommandEvidence(entries, p.Command, upTo); {
	case len(ev.refused) > 0:
		return markRed, fmt.Sprintf("`%s` was refused by the kit: it never ran", cmd), "withdraw the claim, or run something that is allowed"
	case len(ev.later) > 0:
		return markOrange, fmt.Sprintf("`%s` ran only after the block was written", cmd), rerun
	}
	if rs.unknownSeq > 0 {
		return markOrange, rs.unknown(func(c string) string { return shorten(clean(c), 60) }),
			fmt.Sprintf("run `%s` in a message with no other call, then %s, and cite the hash it prints", plain, hashAsk(plain))
	}
	return markOrange, fmt.Sprintf("no call in this session ran exactly `%s` as its own call, in this folder", cmd), rerun
}

var (
	// a leading `cd <folder> && ` exactly so, with one space each side: the folder a literal path (a plain word that
	// does not start with `-` or `~`, or quoted with nothing to expand). Anything else is not taken off: the whole text
	// is then compared as it is.
	// (the first character never one a shell expands at a word's start: not - ~ + = and so on, which zsh reads too)
	reCdPrefix = regexp.MustCompile(`^cd ('[^'\n]+'|"[^"$` + "`" + `\\\n]+"|[A-Za-z0-9_./][A-Za-z0-9_./+@%:,=-]*) && `)
	// the hash tool by name, or from a system folder: not `./sha256sum`, which may be anything that prints a hash
	reHashPipe = regexp.MustCompile(`\s*\|\s*(?:(?:/usr/local|/usr|/opt/homebrew)?/s?bin/)?(?:sha256sum|shasum(?:\s+-a\s*256)?)\s*(?:-\s*)?$`)
)

// splitCd takes a leading `cd <folder> && ` off a command: the folder the rest runs in (dir when it has none, a
// relative one inside dir; "" when dir is unknown and the folder relative) and the rest, as written.
func splitCd(c, dir string) (folder, rest string) {
	m := reCdPrefix.FindStringSubmatch(c)
	if m == nil {
		if dir == "" {
			return "", c
		}
		return filepath.Clean(dir), c
	}
	t := m[1]
	if len(t) >= 2 && (t[0] == '\'' || t[0] == '"') {
		t = t[1 : len(t)-1]
		// cd reads its folder with the quotes off: `cd '-'` is the folder before, `cd '-L'` home. A quoted folder
		// must start as a plain one does.
		if !rePlainStart.MatchString(t) {
			return cleanDir(dir), c
		}
	}
	if runtime.GOOS == "windows" {
		if p, ok := shellcmd.BashAbs(t); ok {
			return filepath.Clean(p), c[len(m[0]):]
		}
	}
	if !filepath.IsAbs(t) {
		if dir == "" {
			return "", c[len(m[0]):]
		}
		t = filepath.Join(dir, t)
	}
	return filepath.Clean(t), c[len(m[0]):]
}

// trimEnds takes ASCII spaces, tabs and line breaks (\n) off both ends of a command, which the shell ignores there;
// nothing else (not \r, \v or \f: those are part of a word).
func trimEnds(c string) string { return strings.Trim(c, " \t\n") }

// sameCommand says whether ran is the cited command: exactly the same text (ASCII spaces and tabs at the ends aside),
// in the same folder. citedDir is the folder the cited command means (the session's, as it ends the turn), ranDir the
// folder the call ran in (Claude Code keeps a cd between calls); a leading `cd <folder> &&` on either moves it. No
// space inside is folded: the text a shell reads alike is not always alike (quotes, heredocs), so the cited text is the
// text that ran, as `onedroid claims hash` takes it.
func sameCommand(cited, citedDir, ran, ranDir string) bool {
	return sameCommandAt(cited, citedDir, ran, ranDir, true)
}

// sameCommandAt is sameCommand for a call that succeeded (ok) or failed. The call's leading cd moved its folder only
// when that is proven (cdProven); else the whole line, in the folder the call started in, is what it proves: cited
// whole from that folder, or as `cd <that folder> && <the whole line>`.
func sameCommandAt(cited, citedDir, ran, ranDir string, ok bool) bool {
	wantDir, want, gotDir, rest := cdSides(cited, citedDir, ran, ranDir, ok)
	if sameDir(wantDir, gotDir) && rest == want {
		return true
	}
	return trimEnds(cited) == trimEnds(ran) && sameDir(cleanDir(citedDir), cleanDir(ranDir))
}

// cdSides is the folder and text of each side. The cited side's leading cd is taken off: it names the folder the rest
// is meant in. The call's is taken off only when the call proves it worked (cdProven); else its whole text, in the
// folder it started in.
func cdSides(cited, citedDir, ran, ranDir string, ok bool) (wantDir, want, gotDir, got string) {
	cited, ran = trimEnds(cited), trimEnds(ran)
	wantDir, want = splitCd(cited, citedDir)
	if ok && cdProven(ran) {
		gotDir, got = splitCd(ran, ranDir)
	} else {
		gotDir, got = cleanDir(ranDir), ran
	}
	return
}

// cdProven says whether a call that succeeded proves its leading `cd <folder> && ` worked: when nothing after it can
// end the line with success after the cd failed. A `;`, `||`, a lone `&` (not `&&`, `>&`, `<&`, `&>`, `|&`) or a line
// break outside quotes can (`cd sub && a; b` exits as `b` did), and so may anything not read here for sure (a
// backslash, `$'…'`, an open quote): then it is not proven. A call with no leading cd has none to prove.
func cdProven(ran string) bool {
	m := reCdPrefix.FindStringIndex(ran)
	if m == nil {
		return true
	}
	s := ran[m[1]:]
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '\\':
			return false
		case '$':
			if i+1 < len(s) && s[i+1] == '\'' {
				return false
			}
		case '\'':
			j := strings.IndexByte(s[i+1:], '\'')
			if j < 0 {
				return false
			}
			i += j + 1
		case '"':
			j := strings.IndexAny(s[i+1:], "\"\\")
			if j < 0 || s[i+1+j] == '\\' {
				return false
			}
			i += j + 1
		case ';', '\n':
			return false
		case '|':
			if i+1 < len(s) && s[i+1] == '|' {
				return false
			}
		case '&':
			switch {
			case i+1 < len(s) && s[i+1] == '&':
				i++
			case i+1 < len(s) && s[i+1] == '>':
			case i > 0 && (s[i-1] == '>' || s[i-1] == '<' || s[i-1] == '|'):
			default:
				return false
			}
		}
	}
	return true
}

// cleanDir is dir cleaned, or "" (unknown) for "".
func cleanDir(dir string) string {
	if dir == "" {
		return ""
	}
	return filepath.Clean(dir)
}

// ranElsewhere says whether ran is exactly the cited text but ran in another folder than the cited one, and how to
// cite that run: `cd <its folder> && <the text>` (the folder quoted when it is not plain).
func ranElsewhere(cited, citedDir, ran, ranDir string, succeeded bool) (folder, cite string, ok bool) {
	wantDir, want, gotDir, got := cdSides(cited, citedDir, ran, ranDir, succeeded)
	if got != want { // the cited text, whole, is the call's whole line: cite it from the folder the call started in
		wantDir, want, gotDir, got = cleanDir(citedDir), trimEnds(cited), cleanDir(ranDir), trimEnds(ran)
	}
	if gotDir == "" || sameDir(wantDir, gotDir) || got != want {
		return "", "", false
	}
	q := gotDir
	if !rePlainPath.MatchString(q) {
		if strings.ContainsAny(q, "'\n") {
			return "", "", false // no literal `cd` for it: the agent cites the run as it ran, or a file line
		}
		q = "'" + q + "'"
	}
	return gotDir, "cd " + q + " && " + want, true
}

// rePlainPath is a folder the shell reads as one word with nothing to expand (as reCdPrefix takes it).
var rePlainPath = regexp.MustCompile(`^[A-Za-z0-9_./][A-Za-z0-9_./+@%:,=-]*$`)

// rePlainStart is how a cd folder must start, quoted or not: not with a character cd or a shell reads as more than a
// name (`-` an option or the folder before, `+1` zsh's folder stack, `~` home).
var rePlainStart = regexp.MustCompile(`^[A-Za-z0-9_./]`)

// hashOfRun is hashOfRunIn for a call that ran in the session's folder dir.
func hashOfRun(hash, cited, ran, out, dir string) bool {
	return hashOfRunIn(hash, cited, ran, out, dir, dir)
}

// hashOfRunIn says whether a cited sha256 is what the run of the cited command printed: ran (the call's whole command,
// as it ran, in ranDir) is the cited command (meant in dir, the session's folder), and the hash is the sha256 of out,
// what the call printed as Claude Code recorded it. Nothing the call printed is taken as a hash: a shell line can
// print any.
func hashOfRunIn(hash, cited, ran, out, dir, ranDir string) bool {
	hash = strings.ToLower(hash)
	if len(hash) != 64 || ran == "" {
		return false
	}
	return sameCommandAt(cited, dir, ran, ranDir, true) && hashIn(hash, out)
}

// hashIn says whether a cited sha256 is the sha256 of out, exactly as recorded: what `onedroid claims hash` prints.
func hashIn(hash, out string) bool {
	if len(hash) != 64 || out == "" {
		return false
	}
	sum := sha256.Sum256([]byte(out))
	return hex.EncodeToString(sum[:]) == hash
}

// hashAsk is how to ask for the hash of cmd, ready to paste: in single quotes, or, for a command with a quote or a
// line break in it, on standard input in a quoted heredoc.
// The heredoc's end word is one no line of the command is, so the whole command arrives, and nothing after it runs.
func hashAsk(cmd string) string {
	if strings.ContainsAny(cmd, "'\n") {
		end := heredocEnd(cmd)
		return "this, with the command on standard input:\nonedroid claims hash <<'" + end + "'\n" + cmd + "\n" + end + "\n"
	}
	return "`onedroid claims hash '" + cmd + "'`"
}

// heredocEnd is EOF, or EOF1, EOF2…: the first that is not a line of text.
func heredocEnd(text string) string {
	lines := map[string]bool{}
	for _, l := range strings.Split(text, "\n") {
		lines[l] = true
	}
	end := "EOF"
	for i := 1; lines[end]; i++ {
		end = fmt.Sprintf("EOF%d", i)
	}
	return end
}

// transcriptOutputs reads what each Bash call printed, by tool_use id, from Claude Code's transcript of the session.
func transcriptOutputs(session string) map[string]string {
	out := map[string]string{}
	seen, conflict := map[string]string{}, map[string]bool{}
	path, err := verdict.TranscriptPath(session)
	if err != nil {
		return out
	}
	f, err := os.Open(path)
	if err != nil {
		return out
	}
	defer f.Close()
	// A long session outgrows the limit: read its end, where this turn's calls are, and drop the cut first line.
	skipFirst := false
	if fi, err := f.Stat(); err == nil && fi.Size() > verdict.MaxTranscriptBytes {
		if _, err := f.Seek(fi.Size()-verdict.MaxTranscriptBytes-1, io.SeekStart); err != nil {
			return out
		}
		var prev [1]byte
		if _, err := io.ReadFull(f, prev[:]); err != nil {
			return out
		}
		skipFirst = prev[0] != '\n' // the cut falls inside a line
	}
	sc := bufio.NewScanner(io.LimitReader(f, verdict.MaxTranscriptBytes))
	sc.Buffer(make([]byte, 1<<20), 64<<20)
	for sc.Scan() {
		if skipFirst {
			skipFirst = false
			continue
		}
		var l struct {
			Type    string `json:"type"`
			Message *struct {
				Content json.RawMessage `json:"content"`
			} `json:"message"`
			Result json.RawMessage `json:"toolUseResult"`
		}
		if json.Unmarshal(sc.Bytes(), &l) != nil || l.Type != "user" || l.Message == nil {
			continue
		}
		var blocks []struct {
			Type    string          `json:"type"`
			ID      string          `json:"tool_use_id"`
			Content json.RawMessage `json:"content"`
		}
		if json.Unmarshal(l.Message.Content, &blocks) != nil {
			continue
		}
		var res struct {
			Stdout *string `json:"stdout"`
			Stderr string  `json:"stderr"`
		}
		isObject := json.Unmarshal(l.Result, &res) == nil && strings.HasPrefix(strings.TrimSpace(string(l.Result)), "{")
		if isObject && res.Stdout == nil {
			empty := ""
			res.Stdout = &empty // an object without stdout printed none: its stderr, or nothing
		}
		nres := 0
		for _, b := range blocks {
			if b.Type == "tool_result" {
				nres++
			}
		}
		if nres > 1 { // one toolUseResult cannot be every result's: each takes its own text
			res.Stdout = nil
		}
		for _, b := range blocks {
			if b.Type != "tool_result" || b.ID == "" {
				continue
			}
			// What the command printed, once: its stdout as Claude Code kept it, else its stderr; only a result with no
			// toolUseResult (an error) is the result's text. Never the line Claude Code shows the model for a call that
			// printed nothing: that is Claude Code's, not the command's.
			var text string
			switch {
			case res.Stdout != nil && *res.Stdout != "":
				text = *res.Stdout
			case res.Stdout != nil:
				text = res.Stderr
			default:
				text = contentString(b.Content)
			}
			if text == noOutputText {
				text = ""
			}
			// Results for one call that differ: which it printed is not known, so it has none. Claude Code writing a
			// line twice, alike, is one result.
			if prev, ok := seen[b.ID]; ok && prev != text {
				conflict[b.ID] = true
			}
			seen[b.ID] = text
			if conflict[b.ID] {
				delete(out, b.ID)
				continue
			}
			out[b.ID] = text
		}
	}
	return out
}

// noOutputText is what Claude Code shows the model for a Bash call that printed nothing.
const noOutputText = "(Bash completed with no output)"

// contentString is a tool_result's content as text: a string, or the text of its blocks.
func contentString(raw json.RawMessage) string {
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return s
	}
	var bs []struct {
		Text string `json:"text"`
	}
	if json.Unmarshal(raw, &bs) == nil {
		var parts []string
		for _, b := range bs {
			parts = append(parts, b.Text)
		}
		return strings.Join(parts, "\n")
	}
	return ""
}

func shorten(s string, n int) string {
	s = foldCommand(s)
	if r := []rune(s); len(r) > n {
		return string(r[:n-1]) + "…"
	}
	return s
}

// dropProjectDir names a file inside the project from it, in a line fileLine wrote: only the path fileLine joined
// itself (after "file not found here: ", or in front of "… has N line(s)") loses the folder in front. A "not read"
// line keeps the name the agent wrote and the folder it was compared with, and an unknown ("", ".") or root folder
// keeps every name as given.
func dropProjectDir(dir, got string) string {
	d := filepath.Clean(dir)
	if !filepath.IsAbs(d) || d == filepath.Dir(d) {
		return got
	}
	front := d + string(filepath.Separator)
	const notFound = "file not found here: "
	switch {
	case strings.HasPrefix(got, notFound+front):
		return notFound + got[len(notFound+front):]
	case strings.HasPrefix(got, front) && strings.Contains(got, " line(s), no line "):
		return got[len(front):]
	}
	return got
}

// shortenMiddle is shorten that cuts in the middle: a file reason names the file at its start and says what is wrong
// at its end ("not read: f.go: open <folder>/f.go: permission denied"), and a long folder sits between them.
func shortenMiddle(s string, n int) string {
	s = foldCommand(s)
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	head := (n - 1) / 2
	return string(r[:head]) + "…" + string(r[len(r)-(n-1-head):])
}

// shortLine keeps a file line short: the path inside dir, the line number and the start of the line.
func shortLine(dir, got string) string {
	return shorten(strings.TrimPrefix(got, filepath.Clean(dir)+string(filepath.Separator)), 90)
}

// render is the audit as the human reads it at the end of the turn: one line per claim, the mark first.
func (a turnAudit) render(link string) string {
	if len(a.Lines) == 0 {
		return ""
	}
	var b strings.Builder
	fmt.Fprintf(&b, "OneDroid Indie · %d claim(s): %s", len(a.Lines), a.tally())
	for _, l := range a.Lines {
		name := l.Text
		if l.ID != "" {
			name = l.ID + " " + l.Text
		}
		fmt.Fprintf(&b, "\n%s %s", l.Mark, shorten(name, 110))
		if l.Why != "" {
			fmt.Fprintf(&b, "\n     %s", shorten(l.Why, 140))
		}
		if l.Remote != nil {
			limit := 200
			if len(l.Remote.Failing) > 0 {
				limit = 400 // room for the names of up to five failing tests
			}
			fmt.Fprintf(&b, "\n     %s", shorten(l.Remote.text(), limit))
		}
	}
	if sum := a.remoteSummary(); sum != "" {
		fmt.Fprintf(&b, "\n%s", shorten(sum, 600))
	}
	if link != "" {
		fmt.Fprintf(&b, "\nDetails: %s", link)
	}
	return b.String()
}

// tally is "3 🟢 1 🔴" and so on, worst first, for the marks present.
func (a turnAudit) tally() string {
	var parts []string
	for _, m := range []string{markRed, markOrange, markGreen, markGrey} {
		if n := a.count(m); n > 0 {
			parts = append(parts, fmt.Sprintf("%d %s", n, m))
		}
	}
	return strings.Join(parts, " ")
}

// maxSendBack bounds the whole send-back in characters: the agent writes the claims, their text and their commands,
// and what goes back to it must stay a reasonable size whatever it wrote.
const maxSendBack = 16000

// fixReason is what the agent is told when its turn is sent back: each red and orange claim and what would prove it.
func (a turnAudit) fixReason(round int) string {
	var b strings.Builder
	fmt.Fprintf(&b, "OneDroid Indie checked this turn's claims against the session record (check %d of %d). Fix each one below by yourself: "+
		"rerun what proves it, correct it, or withdraw it, as its line says. Then submit your claims again (onedroid claims submit) and end with one line saying what changed.",
		round, a.cap())
	// the claims fill the bound but for room for the closing line about those left out
	room := maxSendBack - 300
	size, wrote, left := len([]rune(b.String())), 0, 0
	for _, l := range a.Lines {
		if l.Mark != markRed && l.Mark != markOrange && !a.witnessFix(l) {
			continue
		}
		if left > 0 {
			left++
			continue
		}
		name := "\"" + shorten(l.Text, 100) + "\""
		if l.ID != "" {
			name = shorten(l.ID, 100) + " " + name
		}
		// the agent needs the whole reason to fix the claim by itself, and folders can be long: the reason is cut
		// only to bound a runaway, and the send-back as a whole is bounded below
		line := fmt.Sprintf("\n%s %s: %s.", l.Mark, name, shorten(l.Why, 2000))
		if a.witnessFix(l) {
			line += " " + witnessReason(l.Remote)
			if l.Prove != "" {
				line += fmt.Sprintf(" To fix: %s; %s", strings.TrimSuffix(l.Prove, "."), witnessAsk(l.Remote))
			} else {
				line += " To fix: " + witnessAsk(l.Remote)
			}
		} else if l.Prove != "" {
			line += fmt.Sprintf(" To fix: %s.", l.Prove)
		}
		n := len([]rune(line))
		if size+n > room {
			if wrote > 0 {
				left++
				continue
			}
			// the first claim alone is over the bound: keep its start, so the agent still sees what it is
			line, n = string([]rune(line)[:room-size-1])+"…", room-size
		}
		b.WriteString(line)
		size += n
		wrote++
	}
	if left > 0 {
		fmt.Fprintf(&b, "\n… and %d more claim(s) to fix, left out here to keep this short: `onedroid witness` lists every claim of this turn with what its evidence shows.", left)
	}
	return b.String()
}
