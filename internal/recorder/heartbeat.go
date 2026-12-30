// SPDX-License-Identifier: Apache-2.0

package recorder

// The heartbeat and `onedroid doctor`: silence is never shown as "nothing happened".
// The record hooks fail open, so a hook that stops firing leaves no trace of its own. Claude
// Code's transcript is an independent witness: every tool call the main thread made is in it.
// At SessionEnd, and again whenever doctor runs, the two are compared; a call or result the hooks
// never saw becomes a collection_gap in the session's record, where `onedroid show` and the verdict's
// banner see it. Doctor also checks the install itself and each transcript's recorded hash.

import (
	"bufio"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/OneDro1d/onedroid-indie/internal/safefile"
	tx "github.com/OneDro1d/onedroid-indie/internal/transcript"
	"github.com/OneDro1d/onedroid-indie/record"
)

type coverage struct {
	calls, missCalls     int
	results, missResults int
	firstCall            string
	firstResult          string
	before               int // tool calls the transcript dates before the kit's first entry for the session
	refused              int // calls Claude Code refused before they ran (a <tool_use_error> result) that no hook saw: not gaps
	inFlight             int // calls and results of an open session not judged yet (see crossCheck)
	continued            int // calls copied from the session this one continues, which that one's record holds (continued.go)
}

// tLine and tBlock are the part of a transcript line the heartbeat reads.
type tLine struct {
	Type      string `json:"type"`
	Side      bool   `json:"isSidechain"`
	Timestamp string `json:"timestamp"`
	// Copied names the session a line was copied from, when Claude Code continued that one under a new id: the hooks of
	// its calls ran there. A result has no such mark in every copy, so it goes with its call.
	tx.Copied
	// ToolDenialKind is Claude Code's own mark on a tool result for a call that never ran: "permission-rule" (a hook
	// or a permission rule refused it), "user-rejected", "interrupted", "cancelled" (all four seen on this workspace,
	// 11 Nov). No PostToolUse fires for those; any non-empty value is excused.
	ToolDenialKind string `json:"toolDenialKind"`
	// ToolUseResult is the result Claude Code itself writes beside the message: a string "Error: ..." for a call it
	// turned down or that failed, an object (stdout, stderr, ...) for a Bash call that ran. A command cannot shape it.
	ToolUseResult json.RawMessage `json:"toolUseResult"`
	Message       *struct {
		Content json.RawMessage `json:"content"`
	} `json:"message"`
}

type tBlock struct {
	Type      string          `json:"type"`
	ID        string          `json:"id"`
	Name      string          `json:"name"`
	ToolUseID string          `json:"tool_use_id"`
	Content   json.RawMessage `json:"content"`
	IsError   bool            `json:"is_error"`
}

// Claude Code's fixed words for a tool call the person stopped or turned down: no PostToolUse
// fires for those, by design.
var stoppedWords = []string{"doesn't want to proceed", "Request interrupted", "was rejected", "interrupted by user"}

// crossCheck compares the main thread's tool calls and results in the transcript with the
// session's recorded entries. Sub-agents' own calls (sidechain lines) are left out: their
// transcripts are elsewhere. A call the transcript dates before the hooks were installed
// (installedAt, from `init --claude`; when that is unknown, the kit's first entry for the session)
// was never the kit's to see: it is counted apart, in before, not as a miss. A call made after the
// install that no hook recorded is a miss even if it came before the session's first entry: the
// hooks were there and did not run. A line without a readable timestamp is checked.
// In a session that continues another one, a copied call is looked for in the earlier records too
// (o.before): one that none of them holds is judged like any other.
func crossCheck(es []record.Entry, path string, o checkOpts) (coverage, error) {
	var c coverage
	since := o.installedAt
	if since.IsZero() {
		for _, e := range es {
			if hookWasThere(e) && (since.IsZero() || e.TSAgent.Before(since)) {
				since = e.TSAgent
			}
		}
	}
	// The three maps grow while the transcript is read: a copied call that an earlier session's record holds is added when its
	// line comes, before it is judged, and its result comes after it.
	have := recordedIn(es)
	called, resulted, refused := have.called, have.resulted, have.refused
	f, err := os.Open(path)
	if err != nil {
		return c, err
	}
	defer f.Close()
	type tResultSeen struct {
		id, ts  string
		excused bool // refused, stopped, or refused by another hook: no PostToolUse fires, by design
	}
	names, callTS := map[string]string{}, map[string]string{}
	var calls []string
	var results []tResultSeen
	seenCall, seenResult, beforeKit, notRun := map[string]bool{}, map[string]bool{}, map[string]bool{}, map[string]bool{}
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 1<<20), 64<<20)
	for sc.Scan() {
		var l tLine
		if json.Unmarshal(sc.Bytes(), &l) != nil || l.Message == nil || l.Side || (l.Type != "assistant" && l.Type != "user") {
			continue // api-request-blob lines repeat the conversation's blocks
		}
		var bs []tBlock
		if json.Unmarshal(l.Message.Content, &bs) != nil {
			continue
		}
		for _, b := range bs {
			switch {
			case l.Type == "assistant" && b.Type == "tool_use" && b.ID != "" && !seenCall[b.ID]:
				seenCall[b.ID] = true
				names[b.ID] = b.Name
				if o.before.take(have, l.Copied, b.ID) {
					c.continued++
				}
				if !called[b.ID] && datedBefore(l.Timestamp, since) {
					beforeKit[b.ID] = true
					c.before++
					continue
				}
				calls = append(calls, b.ID)
				callTS[b.ID] = l.Timestamp
			// Only results of the main thread's own calls: a sub-agent's results are not its to account for.
			case l.Type == "user" && b.Type == "tool_result" && seenCall[b.ToolUseID] && !beforeKit[b.ToolUseID] && !seenResult[b.ToolUseID]:
				seenResult[b.ToolUseID] = true
				// Refused by Claude Code before it ran and no hook saw it: counted apart, neither a call nor a result to judge.
				if !called[b.ToolUseID] && !resulted[b.ToolUseID] && toolUseRefused(b, l.ToolUseResult) {
					notRun[b.ToolUseID] = true
					continue
				}
				results = append(results, tResultSeen{b.ToolUseID, l.Timestamp,
					refused[b.ToolUseID] || l.ToolDenialKind != "" || stopped(b.Content) || hookRefused(b.Content)})
			}
		}
	}
	if err := sc.Err(); err != nil {
		return c, err
	}
	// While the session is open, a call with no result in the transcript yet is in flight: Claude Code writes the call
	// before PreToolUse runs, and the hook can wait on a permission prompt for as long as the person takes (62 s seen
	// on this workspace, 11 Nov). Once its result is in the transcript, PreToolUse has run. A call dated more than
	// StaleAfter ago, or not dated, is judged: the session has gone quiet, not paused on a prompt. A result is given
	// resultGrace for its PostToolUse, which runs right after it. An ended session is judged in full.
	for _, id := range calls {
		if notRun[id] {
			c.refused++
			continue
		}
		if o.open && !called[id] && !seenResult[id] && datedAfter(callTS[id], o.now.Add(-StaleAfter)) {
			c.inFlight++
			continue
		}
		c.calls++
		if !called[id] {
			c.missCalls++
			if c.firstCall == "" {
				c.firstCall = id + " (" + names[id] + ")"
			}
		}
	}
	for _, r := range results {
		if r.excused || resulted[r.id] {
			c.results++
			continue
		}
		if o.open && datedAfter(r.ts, o.now.Add(-resultGrace)) {
			c.inFlight++
			continue
		}
		c.results++
		c.missResults++
		if c.firstResult == "" {
			c.firstResult = r.id + " (" + names[r.id] + ")"
		}
	}
	return c, nil
}

// resultGrace: how long after a tool result line an open session's PostToolUse may take to be recorded.
const resultGrace = 2 * time.Minute

// checkOpts: what crossCheck needs besides the record and the transcript.
type checkOpts struct {
	installedAt time.Time // when the hooks were installed, or zero
	open        bool      // the session has not ended: its last calls may still be in flight
	now         time.Time
	before      *earlier // the records of the sessions this one continues
}

// sessionOpen: no SessionEnd since the session last started (or, with no start recorded, at all).
func sessionOpen(es []record.Entry) bool {
	open := true
	for _, e := range es {
		switch e.Kind {
		case record.KindSessionStart:
			open = true
		case record.KindSessionEnd:
			open = false
		}
	}
	return open
}

// installedAt: when `onedroid init --claude` first installed the hooks (claude-install.json), or zero.
func installedAt(s Store) time.Time {
	var st installState
	if b, err := os.ReadFile(statePath(s)); err == nil {
		json.Unmarshal(b, &st)
	}
	return st.InstalledAt
}

// datedBefore: the transcript line's timestamp is readable and earlier than since (a zero since: never).
func datedBefore(ts string, since time.Time) bool {
	if since.IsZero() || ts == "" {
		return false
	}
	t, err := time.Parse(time.RFC3339Nano, ts)
	return err == nil && t.Before(since)
}

// datedAfter: the transcript line's timestamp is readable and later than t.
func datedAfter(ts string, t time.Time) bool {
	at, err := time.Parse(time.RFC3339Nano, ts)
	return err == nil && at.After(t)
}

// hookRefused: a PreToolUse hook (another tool's, or the kit's own failing closed) refused the call, so it never ran
// and no PostToolUse fires. Claude Code writes that refusal as the tool result: "PreToolUse:<Tool> hook error: …".
// The text must START that way: a result that only mentions the words is a real result.
func hookRefused(content json.RawMessage) bool {
	var s string
	if json.Unmarshal(content, &s) != nil {
		var parts []struct {
			Type string `json:"type"`
			Text string `json:"text"`
		}
		if json.Unmarshal(content, &parts) != nil || len(parts) == 0 {
			return false
		}
		s = parts[0].Text
	}
	return strings.HasPrefix(s, "PreToolUse:") && strings.Contains(strings.SplitN(s, "\n", 2)[0], " hook error")
}

// toolUseRefused: Claude Code validated the call before running it and turned it down (an Edit whose old text is not in
// the file, an MCP tool that is not loaded); nothing ran, so no hook fires. All three marks must be there, because the
// text alone can be printed by a command that ran:
//   - the result is an error (is_error): a Bash call that ran and printed the tag exits 0, so it is not;
//   - its text STARTS with <tool_use_error>, as a plain string or as the first text block of a list (a result that only
//     mentions the tag is a real result);
//   - the line's toolUseResult, which Claude Code writes itself, is a string "Error: ..." and not "Error: Exit code N"
//     (a Bash call that ran and failed).
func toolUseRefused(b tBlock, toolUseResult json.RawMessage) bool {
	if !b.IsError {
		return false
	}
	var tur string
	if json.Unmarshal(toolUseResult, &tur) != nil || !strings.HasPrefix(tur, "Error: ") || strings.HasPrefix(tur, "Error: Exit code") {
		return false
	}
	var s string
	if json.Unmarshal(b.Content, &s) != nil {
		var parts []struct {
			Type string `json:"type"`
			Text string `json:"text"`
		}
		if json.Unmarshal(b.Content, &parts) != nil || len(parts) == 0 {
			return false
		}
		s = parts[0].Text
	}
	return strings.HasPrefix(s, "<tool_use_error>")
}

func stopped(content json.RawMessage) bool {
	text := string(content)
	var s string
	if json.Unmarshal(content, &s) == nil {
		text = s
	}
	for _, w := range stoppedWords {
		if strings.Contains(text, w) {
			return true
		}
	}
	return false
}

// heartbeatGaps: the collection_gap entries the comparison calls for at SessionEnd, minus any already in es. The
// session is ending, so every call and result is judged.
func heartbeatGaps(s Store, es []record.Entry, session, transcriptPath string, now time.Time) []record.Entry {
	out, _ := heartbeat(s, es, session, transcriptPath, now, false)
	return out
}

// heartbeat: the gaps, and the comparison they came from. open: the session has not ended (doctor on a live one).
func heartbeat(s Store, es []record.Entry, session, transcriptPath string, now time.Time, open bool) ([]record.Entry, coverage) {
	c, err := crossCheck(es, transcriptPath, checkOpts{installedAt: installedAt(s), open: open, now: now, before: newEarlier(s, session)})
	var texts []string
	switch {
	case err != nil:
		texts = append(texts, "heartbeat: the transcript could not be read to check the record against it")
	default:
		if c.missCalls > 0 {
			texts = append(texts, fmt.Sprintf("heartbeat: %d of %d tool calls in Claude Code's transcript never reached the PreToolUse hook (first: %s)", c.missCalls, c.calls, c.firstCall))
		}
		if c.missResults > 0 {
			texts = append(texts, fmt.Sprintf("heartbeat: %d of %d tool results in Claude Code's transcript never reached the PostToolUse hook (first: %s)", c.missResults, c.results, c.firstResult))
		}
	}
	have := map[string]bool{}
	for _, e := range es {
		if e.Kind == record.KindCollectionGap {
			have[e.Summary] = true
		}
	}
	var out []record.Entry
	for _, t := range texts {
		if t = summary(t); !have[t] {
			out = append(out, record.Entry{Agent: Agent, SessionID: session, Kind: record.KindCollectionGap, TSAgent: now.UTC(), Summary: t})
		}
	}
	return out, c
}

func sessionEntries(s Store, session string) ([]record.Entry, error) {
	var es []record.Entry
	err := scan(filepath.Join(s.sessions(), fileKey(session)+".jsonl"), func(e record.Entry) { es = append(es, e) })
	if errors.Is(err, os.ErrNotExist) {
		err = nil
	}
	return es, err
}

// transcriptFor finds Claude Code's transcript for a session: <config>/projects/*/<id>.jsonl.
func transcriptFor(session string) string {
	base := os.Getenv("CLAUDE_CONFIG_DIR")
	if base == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return ""
		}
		base = filepath.Join(home, ".claude")
	}
	if strings.ContainsAny(session, `/\*?[`) || strings.Contains(session, "..") {
		return ""
	}
	ms, _ := filepath.Glob(filepath.Join(base, "projects", "*", session+".jsonl"))
	if len(ms) == 0 {
		return ""
	}
	return ms[0]
}

// Finding is one thing doctor found.
type Finding struct {
	Severity string `json:"severity"` // critical, problem or note
	Session  string `json:"session,omitempty"`
	Text     string `json:"text"`
}

// Report is what doctor found, most severe first.
type Report struct {
	Settings string    `json:"settings"`
	Sessions int       `json:"sessions_checked"`
	Findings []Finding `json:"findings"`
}

// Problems reports whether anything worse than a note was found.
func (r Report) Problems() bool {
	for _, f := range r.Findings {
		if f.Severity != "note" {
			return true
		}
	}
	return false
}

// doctorSessions is how many of the most recent sessions doctor checks when none is named.
const doctorSessions = 20

// Doctor checks the install in settings, then the most recent sessions (or those whose id starts
// with only), and writes any heartbeat gap it finds into that session's record (once).
func Doctor(s Store, settings, only string, now time.Time) Report {
	return doctor(s, settings, only, now, true)
}

// Inspect finds what Doctor finds and writes nothing: a heartbeat gap is reported, not recorded.
// The page (`onedroid ui`) uses it, because the page is read-only on the record.
func Inspect(s Store, settings, only string, now time.Time) Report {
	return doctor(s, settings, only, now, false)
}

func doctor(s Store, settings, only string, now time.Time, write bool) Report {
	r := Report{Settings: settings}
	add := func(sev, session, text string) {
		r.Findings = append(r.Findings, Finding{Severity: sev, Session: session, Text: text})
	}
	checkInstall(settings, add)
	if only == "" {
		checkUnrecorded(s, settings, add)
	}

	list, err := Sessions(s)
	if err != nil {
		add("problem", "", "the record could not be read: "+errClass(err))
	}
	sort.Slice(list, func(i, j int) bool { return list[i].Last.After(list[j].Last) })
	n := 0
	for _, ss := range list {
		if only != "" && !strings.HasPrefix(ss.ID, only) {
			continue
		}
		if only == "" && n >= doctorSessions {
			break
		}
		n++
		checkSession(s, ss, now, write, add)
	}
	r.Sessions = n
	for _, l := range LostRecords(s) {
		if only == "" || l.Matches(only) {
			sev := "problem"
			if l.Accepted {
				sev = "note"
			}
			add(sev, l.Key, l.Text)
		}
	}

	if open := safefile.HomeOpen(s.Dir); open != "" {
		add("problem", "", fmt.Sprintf("%s holds the record and its signing key, and it %s. Indie closes it with each entry it writes, "+
			"so either none was written since or it could not. Close it with chmod 700, or keep the record in a folder of your own (VALOR_HOME)", s.Dir, open))
	}
	checkHome(s, only, now, write, add)
	if again, kerr := KeysToAddAgain(s); kerr == nil && len(again) > 0 {
		add("note", "", OlderKeysNotice(len(again))+" To add again: "+strings.Join(again, ", ")+".")
	}
	if fi, lerr := os.Lstat(filepath.Join(s.Dir, "errors.log")); lerr != nil || !fi.Mode().IsRegular() {
		// absent, or reported above as not a regular file: never read through it
	} else if b, err := os.ReadFile(filepath.Join(s.Dir, "errors.log")); err == nil && len(bytes.TrimSpace(b)) > 0 {
		lines := strings.Split(strings.TrimSpace(string(b)), "\n")
		add("problem", "", fmt.Sprintf("errors.log has %d line(s) of things not recorded even as a gap; the last: %s", len(lines), oneLine(lines[len(lines)-1])))
	}
	rank := map[string]int{"critical": 0, "problem": 1, "note": 2}
	sort.SliceStable(r.Findings, func(i, j int) bool { return rank[r.Findings[i].Severity] < rank[r.Findings[j].Severity] })
	return r
}

// checkStoreFiles: a link, or anything but a regular file, where the store keeps one of its files (errors.log, or a
// file of sessions/ or usage/) is a problem. The store never writes through it, so what it stands in front of is
// not recorded, and the hook can neither record nor log that: doctor is where a person finds out. Only the
// sessions whose id starts with only are named, when it is given; errors.log is always checked.
func checkStoreFiles(s Store, only string, add func(sev, session, text string)) {
	flag := func(path, session string) {
		if fi, err := os.Lstat(path); err == nil && !fi.Mode().IsRegular() {
			add("problem", session, fmt.Sprintf("%s is not a regular file (%s): the store does not write through a link, so "+
				"nothing is recorded there. Move it away and the next hook records again", path, fi.Mode().Type()))
		}
	}
	flag(filepath.Join(s.Dir, "errors.log"), "")
	for _, dir := range []string{s.sessions(), UsageDir(s)} {
		des, err := os.ReadDir(dir)
		if err != nil {
			continue
		}
		for _, de := range des {
			if de.Type().IsRegular() {
				continue
			}
			name := de.Name()
			session := name
			if i := strings.IndexByte(name, '.'); i > 0 {
				session = name[:i]
			}
			if only != "" && !strings.HasPrefix(session, only) {
				continue
			}
			flag(filepath.Join(dir, name), session)
		}
	}
}

func checkInstall(settings string, add func(sev, session, text string)) {
	raw, err := os.ReadFile(settings)
	if err != nil {
		add("problem", "", fmt.Sprintf("no Claude Code settings at %s, so nothing is recorded: run `onedroid init --claude`", settings))
		return
	}
	doc := map[string]any{}
	if err := json.Unmarshal(raw, &doc); err != nil {
		add("problem", "", fmt.Sprintf("%s is not valid JSON; Claude Code may ignore it and its hooks", settings))
		return
	}
	hooks, _ := doc["hooks"].(map[string]any)
	installed := false
	for _, ev := range ClaudeEvents {
		groups, _ := hooks[ev].([]any)
		installed = installed || hasOurs(groups)
	}
	if !installed {
		add("problem", "", fmt.Sprintf("none of the kit's hooks is in %s, so sessions are not recorded from it: run `onedroid init --claude` (hooks in a project's own .claude/settings.json are not checked)", settings))
		return
	}
	missingBin, noFolder := map[string][]string{}, false
	for _, ev := range ClaudeEvents {
		groups, _ := hooks[ev].([]any)
		var ours map[string]any
		for _, g := range groups {
			gm, _ := g.(map[string]any)
			hs, _ := gm["hooks"].([]any)
			for _, h := range hs {
				if isOurs(h) {
					ours, _ = h.(map[string]any)
				}
			}
		}
		if ours == nil {
			add("problem", "", fmt.Sprintf("%s hook is not installed in %s, so those events are not recorded: run `onedroid init --claude`", ev, settings))
			continue
		}
		cmd, _ := ours["command"].(string)
		bin := hookBinary(cmd, ev)
		noFolder = noFolder || !strings.Contains(cmd, homeFlag)
		// Windows has no executable bit: Go never reports one there, so every hook was "not executable".
		if fi, err := os.Stat(bin); err != nil || fi.IsDir() || runtime.GOOS != "windows" && fi.Mode().Perm()&0o111 == 0 {
			missingBin[bin] = append(missingBin[bin], ev)
		}
		if failClosed[ev] && ours["onFailure"] != "block" {
			add("problem", "", fmt.Sprintf("%s hook does not fail closed (onFailure is not \"block\"): a pause or an own-key block does not hold when the hook cannot run", ev))
		}
	}
	if noFolder {
		add("note", "", "the hooks' commands do not name the folder of the record, as an older onedroid wrote them: where a project's settings move it, prompts and tool calls are refused. Run `onedroid init --claude` once more")
	}
	for bin, evs := range missingBin {
		closed := false
		for _, ev := range evs {
			closed = closed || failClosed[ev]
		}
		if closed {
			add("critical", "", fmt.Sprintf("the hooks run %s, which is not there or not executable: Claude Code refuses every tool call and prompt until it is back, or until `onedroid uninstall --claude` (from another copy) removes the hooks", bin))
		} else {
			add("problem", "", fmt.Sprintf("the %s hook(s) run %s, which is not there or not executable: those events are not recorded", strings.Join(evs, ", "), bin))
		}
	}
}

// hookBinary is the program a hook command runs: what stands before " hook claude <event>".
func hookBinary(cmd, ev string) string {
	if i := strings.LastIndex(cmd, " hook claude "+ev); i >= 0 {
		cmd = cmd[:i]
	}
	return unquoteBinary(cmd)
}

// endedWithoutTranscript reports whether Claude Code wrote no transcript for the session, as opposed to one that
// existed and is gone: the record's last session_end ends with the marker the hook writes (hook.go,
// noTranscriptMarker), and the record holds no conversation. The reason Claude Code gives sits in the same summary,
// and a session id can be resumed after a no-prompt end, so the marker alone is not enough.
func endedWithoutTranscript(es []record.Entry) bool {
	last := ""
	for _, e := range es {
		if e.Kind == record.KindSessionEnd {
			last = e.Summary
		}
	}
	return strings.HasSuffix(last, noTranscriptMarker) && noConversation(es)
}

// emptyFile: the file exists and holds nothing but whitespace.
func emptyFile(p string) bool {
	b, err := os.ReadFile(p)
	return err == nil && len(bytes.TrimSpace(b)) == 0
}

func checkSession(s Store, ss Session, now time.Time, write bool, add func(sev, session, text string)) {
	es, err := Entries(ss)
	if err != nil {
		add("problem", ss.ID, "the session's record could not be read: "+errClass(err))
		return
	}
	// explained: the transcript, checked now, has every call and result since the install recorded, so a heartbeat
	// gap an earlier check wrote into the record (append-only) no longer stands: it is named in a note, not a problem.
	explained := false
	if tp := transcriptFor(ss.ID); tp != "" && emptyFile(tp) && !noConversation(es) {
		// An empty transcript has no tool calls, so the cross-check would find nothing missing and doctor said the
		// record matched it. On 17 Nov an OpenShell gateway restart left Claude Code's transcript 0 bytes (it does
		// not fsync) while the kit's record of the same session was whole.
		add("note", ss.ID, fmt.Sprintf("Claude Code's transcript for it is empty (%s) though the record holds its conversation "+
			"(%d entries): Claude Code has not written it yet (a session just started) or lost it, for example when the "+
			"machine stopped before it reached the disk, so the record could not be checked against it", tp, len(es)))
		checkTranscriptHash(s, ss, es, tp, now, add)
	} else if tp != "" {
		gaps, c := heartbeat(s, es, ss.ID, tp, now, sessionOpen(es))
		explained = c.calls+c.before > 0 && c.missCalls == 0 && c.missResults == 0
		if c.before > 0 {
			add("note", ss.ID, fmt.Sprintf("%d tool calls in Claude Code's transcript came before the hooks were installed (the session was already running), so they were not checked", c.before))
		}
		if c.continued > 0 {
			add("note", ss.ID, fmt.Sprintf("%d tool calls in Claude Code's transcript are from the session it continues, whose record holds them (not gaps)", c.continued))
		}
		if c.refused > 0 {
			// Nothing ran, so nothing is missing from the record: shown, never written into it.
			add("note", ss.ID, fmt.Sprintf("%d tool call(s) refused by Claude Code before they ran (not gaps): Claude Code turned them down before running them, so no hook fired and there was nothing to record", c.refused))
		}
		if len(gaps) > 0 {
			if !write {
				// Reported below with the record's own gaps, not written: Inspect is read-only.
			} else if err := s.Append(ss.ID, gaps, nil); err != nil {
				add("problem", ss.ID, "a heartbeat gap could not be written: "+errClass(err))
			}
			es = append(es, gaps...)
		}
		checkTranscriptHash(s, ss, es, tp, now, add)
	} else if endedWithoutTranscript(es) {
		add("note", ss.ID, "Claude Code wrote no transcript for it (a session without a prompt), so there was none to check its record against")
	} else {
		add("note", ss.ID, "Claude Code's transcript for it was not found (it keeps them 30 days by default), so its record was not checked against one")
	}
	var gs []string
	stale := 0
	for _, e := range countedGaps(es) {
		if explained && strings.HasPrefix(e.Summary, "heartbeat: ") && strings.Contains(e.Summary, " never reached the ") {
			stale++
			continue
		}
		gs = append(gs, e.Summary)
	}
	if stale > 0 {
		add("note", ss.ID, fmt.Sprintf("%d heartbeat gap(s) in the record were written by an earlier check; the same transcript checked now has every tool call and result since the install recorded (`onedroid show %s` still lists them)", stale, ss.ID))
	}
	if len(gs) > 0 {
		shown := gs
		if len(shown) > 3 {
			shown = shown[:3]
		}
		more := ""
		if len(gs) > 3 {
			more = fmt.Sprintf(" (and %d more: onedroid show %s)", len(gs)-3, ss.ID)
		}
		add("problem", ss.ID, fmt.Sprintf("%d gap(s) in the record: %s%s", len(gs), strings.Join(shown, " | "), more))
	}
}

// checkTranscriptHash: the transcript's hash recorded at the session's last end, against the file
// now. A session resumed since then appends to the same file, so only an ended session is checked.
func checkTranscriptHash(s Store, ss Session, es []record.Entry, tp string, now time.Time, add func(sev, session, text string)) {
	var last *record.Entry
	for i := range es {
		switch es[i].Kind {
		case record.KindTranscript:
			last = &es[i]
		case record.KindSessionStart:
			last = nil // resumed after that hash: the file has grown since, by design
		}
	}
	if last == nil || last.EvidenceRef == "" {
		return
	}
	want, size := "", int64(0)
	_ = scanManifests(filepath.Join(s.sessions(), fileKey(ss.ID)+".manifests.jsonl"), func(m record.Manifest) {
		if m.EvidenceRef == last.EvidenceRef {
			want, size = m.SHA256Whole, m.TotalSize
		}
	})
	if want == "" {
		return
	}
	_, m := transcript(ss.ID, tp, now)
	if m == nil {
		add("problem", ss.ID, "the transcript could not be read to check its recorded hash")
		return
	}
	if m.SHA256Whole != want && !grewWithoutConversation(tp, size, want) {
		add("problem", ss.ID, fmt.Sprintf("transcript changed since the session ended: the hash recorded at entry %d no longer matches %s", last.Sequence, tp))
	}
}

// grewWithoutConversation: the transcript's first size bytes still hash to want, and every line after them is Claude
// Code's own bookkeeping, not conversation (no "user" or "assistant" line). On a /clear Claude Code flushes the turn's
// last lines after the SessionEnd hook has read the file: queue-operation, attachment, system (stop_hook_summary,
// turn_duration) and cost-state, seen on this workspace 11 Nov. Nothing hashed was changed, and no message was added.
func grewWithoutConversation(path string, size int64, want string) bool {
	if size <= 0 {
		return false
	}
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer f.Close()
	h := sha256.New()
	if n, err := io.CopyN(h, f, size); err != nil || n != size || hex.EncodeToString(h.Sum(nil)) != want {
		return false
	}
	rest, err := io.ReadAll(io.LimitReader(f, maxTranscript))
	if err != nil {
		return false
	}
	for _, line := range bytes.Split(bytes.TrimSuffix(rest, []byte("\n")), []byte("\n")) {
		l, ok := exactKeys(line)
		if !ok {
			return false
		}
		var typ string
		if json.Unmarshal(l["type"], &typ) != nil || typ == "" || typ == "assistant" {
			return false
		}
		if typ == "user" && !localCommandLine(l["message"]) {
			return false
		}
	}
	return true
}

// exactKeys decodes a JSON object by its exact keys. Go's decoder matches a struct field's key without case, the last
// one winning, so `"type":"assistant", "TYPE":"system"` would read as a system line: two keys that differ only in case
// are refused (false).
func exactKeys(b []byte) (map[string]json.RawMessage, bool) {
	var m map[string]json.RawMessage
	if json.Unmarshal(b, &m) != nil || m == nil {
		return nil, false
	}
	seen := map[string]bool{}
	for k := range m {
		if seen[strings.ToLower(k)] {
			return nil, false
		}
		seen[strings.ToLower(k)] = true
	}
	// a duplicate key spelled the same is kept once by the map, the last one, as Claude Code's own reader (JSON.parse)
	// keeps it
	return m, true
}

// The user lines Claude Code writes for a command run in Claude Code itself (/exit, /clear) never reach the model: on
// /exit (2.1.329, 20 Nov) it writes them after the SessionEnd hook.

// reLocalCommand is a local command's text: one or more whole tag elements and white space, nothing else.
var reLocalCommand = regexp.MustCompile(`^(?:\s*<(local-command-caveat|command-name|command-message|command-args|local-command-stdout|local-command-stderr)>[^<]*</(?:local-command-caveat|command-name|command-message|command-args|local-command-stdout|local-command-stderr)>)+\s*$`)

// localCommandLine says whether a user line's message is one of those: its content a string made only of whole tag
// elements (a prompt before, between or after them, a tag never closed, or block content, is not). The text inside a
// tag (the command's own output) is not read.
func localCommandLine(raw json.RawMessage) bool {
	m, ok := exactKeys(raw)
	if !ok {
		return false
	}
	var s string
	if json.Unmarshal(m["content"], &s) != nil || !reLocalCommand.MatchString(s) {
		return false
	}
	// every element closes the tag it opened (RE2 has no back references)
	for _, e := range reTagPair.FindAllStringSubmatch(s, -1) {
		if e[1] != e[2] {
			return false
		}
	}
	return true
}

var reTagPair = regexp.MustCompile(`<([a-z-]+)>[^<]*</([a-z-]+)>`)

func scanManifests(path string, fn func(record.Manifest)) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 64<<10), 16<<20)
	for sc.Scan() {
		var m record.Manifest
		if json.Unmarshal(sc.Bytes(), &m) == nil {
			fn(m)
		}
	}
	return sc.Err()
}

// LostRecord is a session whose record holds fewer entries than were recorded for it (LostRecords). Lost is how many.
// Accepted: the owner has acknowledged exactly this loss (AcceptLoss); doctor then names it in a note, not a problem.
type LostRecord struct {
	Key, Text string
	Lost      int64
	Accepted  bool
}

// lossAcceptedPath holds the number of lost entries the owner accepted for a session (AcceptLoss).
func (s Store) lossAcceptedPath(key string) string {
	return filepath.Join(s.sessions(), key+".loss-accepted")
}

// AcceptLoss records that the owner knows of the lost entries of the one session matching session (an id or the
// start of one), so doctor stops counting it as a problem. It stores the number lost: entries recorded after the
// loss leave that number as it is, and a further loss changes it, so a new loss is a problem again. The record itself
// is not touched, and `onedroid sessions verify` still names the loss.
func AcceptLoss(s Store, session string) (LostRecord, error) {
	var hit []LostRecord
	for _, l := range LostRecords(s) {
		if l.Matches(session) {
			hit = append(hit, l)
		}
	}
	switch {
	case len(hit) == 0:
		return LostRecord{}, fmt.Errorf("no session starting with %s has lost entries", session)
	case len(hit) > 1:
		return LostRecord{}, fmt.Errorf("more than one session with lost entries starts with %s: give more of its id", session)
	}
	l := hit[0]
	if err := LogChange(s, l.Key, fmt.Sprintf("the loss of %d entries of session %s accepted", l.Lost, l.Key), true); err != nil {
		return LostRecord{}, err
	}
	if err := writeAtomic(s.lossAcceptedPath(l.Key), []byte(strconv.FormatInt(l.Lost, 10)+"\n")); err != nil {
		return LostRecord{}, err
	}
	l.Accepted = true
	return l, nil
}

// Matches: the session asked for by a prefix of its file key, or by its full id when that id is kept hashed (fileKey).
func (l LostRecord) Matches(session string) bool {
	return strings.HasPrefix(l.Key, session) || l.Key == fileKey(session)
}

// LostRecords: sessions whose .seq counter says more entries were numbered than their .jsonl holds. The recorder
// numbers an entry and appends it under one lock, so fewer lines than the counter means entries were lost after
// they were written: a machine that stopped before they reached the disk (an OpenShell gateway restart did this on
// 17 Nov, leaving a 0-byte record that `onedroid sessions` then left out, silently), or a file cut by hand. Such a
// session may not be listed at all, so this reads the counters, not the session list.
func LostRecords(s Store) []LostRecord {
	seqs, _ := filepath.Glob(filepath.Join(s.sessions(), "*.seq"))
	var out []LostRecord
	for _, p := range seqs {
		b, err := os.ReadFile(p)
		if err != nil {
			continue
		}
		n, err := strconv.ParseInt(strings.TrimSpace(string(b)), 10, 64)
		if err != nil || n <= 0 {
			continue
		}
		key := strings.TrimSuffix(filepath.Base(p), ".seq")
		rec, err := os.ReadFile(strings.TrimSuffix(p, ".seq") + ".jsonl")
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			continue
		}
		if have := int64(bytes.Count(rec, []byte("\n"))); have < n {
			l := LostRecord{Key: key, Lost: n - have, Text: fmt.Sprintf("the record of session %s holds %d of the %d entries recorded for it "+
				"(sessions/%s.jsonl is %d bytes): the rest were lost after they were written, for example when the machine "+
				"stopped before they reached the disk. Kits from this one on write every entry to disk before the hook returns.",
				key, have, n, key, len(rec))}
			if a, err := os.ReadFile(s.lossAcceptedPath(key)); err == nil {
				if v, err := strconv.ParseInt(strings.TrimSpace(string(a)), 10, 64); err == nil && v == l.Lost {
					l.Accepted = true
					l.Text += " The owner accepted this loss (`onedroid sessions accept-loss`)."
				}
			}
			if !l.Accepted {
				l.Text += fmt.Sprintf(" Once you know of it, `onedroid sessions accept-loss %s` stops doctor counting it as a problem.", key)
			}
			out = append(out, l)
		}
	}
	return out
}
