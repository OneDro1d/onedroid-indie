// SPDX-License-Identifier: Apache-2.0

package recorder

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/OneDro1d/onedroid-indie/internal/checkpoint"
	"github.com/OneDro1d/onedroid-indie/record"
	"github.com/OneDro1d/onedroid-indie/redact"
)

// Agent is the agent name on every entry this package writes.
const Agent = "claude-code"

// Unattributed is the session an entry is filed under when its hook payload names none.
const Unattributed = record.SessionUnattributed

// ClaudeEvents are the Claude Code hooks the kit registers: the list the earlier
// PWW session recorder used in production.
var ClaudeEvents = []string{"SessionStart", "UserPromptSubmit", "PreToolUse", "PostToolUse",
	"PostToolUseFailure", "PermissionDenied", "Stop", "SubagentStart", "SubagentStop", "ConfigChange", "SessionEnd"}

var eventKind = map[string]record.Kind{
	"SessionStart": record.KindSessionStart, "UserPromptSubmit": record.KindPrompt,
	"PreToolUse": record.KindToolCall, "PostToolUse": record.KindToolResult,
	"PostToolUseFailure": record.KindToolFailure, "PermissionDenied": record.KindPermissionDenied,
	"Stop": record.KindAssistantMessage, "SubagentStart": record.KindSubagentStart,
	"SubagentStop": record.KindSubagentStop, "ConfigChange": record.KindConfigChange,
	"SessionEnd": record.KindSessionEnd,
}

// payload is the part of Claude Code's hook input the kit reads; the rest is ignored.
type payload struct {
	SessionID      string          `json:"session_id"`
	TranscriptPath string          `json:"transcript_path"`
	Cwd            string          `json:"cwd"`
	Source         string          `json:"source"`
	Reason         string          `json:"reason"`
	Prompt         *string         `json:"prompt"`
	PromptID       string          `json:"prompt_id"` // one for a whole turn (turn.go)
	ToolName       string          `json:"tool_name"`
	ToolUseID      string          `json:"tool_use_id"`
	ToolInput      json.RawMessage `json:"tool_input"`
	ToolResponse   json.RawMessage `json:"tool_response"`
	Error          string          `json:"error"`
	AgentID        string          `json:"agent_id"`
	AgentType      string          `json:"agent_type"`
	FilePath       string          `json:"file_path"`
	LastMessage    string          `json:"last_assistant_message"`
	StopHookActive bool            `json:"stop_hook_active"` // Stop: this turn end follows a Stop answer that kept the turn going
}

const (
	maxPayload    = 64 << 20  // a hook payload larger than this is hashed no further
	maxTranscript = 256 << 20 // record.MaxEvidenceBytes
	summaryText   = 200       // runes of redacted content in a summary
)

// Hook records one Claude Code hook event read from in and returns what the hook prints: nothing,
// or Claude Code's documented refusal when the prompt or tool call is blocked (a registered own
// key, every credential with `onedroid block --all on`, or a session a person paused). It never
// fails the agent: every error is recorded as a collection_gap where possible, else logged to
// errors.log.
func Hook(s Store, event string, in io.Reader, now time.Time) []byte {
	answer, _ := HookChecked(s, event, in, now)
	return answer
}

// HookChecked is Hook, also returning the error when the event could not be recorded (not even as a
// collection_gap). It was logged to errors.log as well, but errors.log can itself be unwritable, so the
// caller (the hook command) says it on stderr: a loss is never silent. The answer is the same.
func HookChecked(s Store, event string, in io.Reader, now time.Time) ([]byte, error) {
	answer, notice, err := HookNoticed(s, event, in, now)
	return WithNotice(answer, notice), err
}

// HookNoticed is HookChecked with the notice kept apart from the answer: what the user is to be told that the answer
// does not say (OlderKeysNotice), empty when there is none. The hook command uses it so the Stop audit, which
// reads the answer, sees only the recorder's own; it then puts the notice on what it prints (WithNotice).
func HookNoticed(s Store, event string, in io.Reader, now time.Time) (answer []byte, notice string, err error) {
	defer func() {
		if r := recover(); r != nil {
			answer, notice, err = CannotCheck(event, whyCrashed), "", crashed(r)
			s.logError(event, err)
		}
	}()
	answer, err = handle(s, event, in, now, &notice)
	if err != nil {
		s.logError(event, err)
	}
	return answer, notice, err
}

// WithNotice adds notice to a hook's answer as Claude Code's documented "systemMessage": shown to the user, not put
// in the agent's context. An empty answer becomes {"systemMessage": notice}; a JSON object keeps its fields. A
// systemMessage already there (the Stop audit's report) is kept, and the notice follows it on a line of its own: it
// never replaces what the person was to be shown (#31's round-3 check, F2).
func WithNotice(answer []byte, notice string) []byte {
	if notice == "" {
		return answer
	}
	obj := map[string]any{}
	if len(bytes.TrimSpace(answer)) > 0 {
		if json.Unmarshal(answer, &obj) != nil {
			return answer
		}
	}
	msg := "onedroid: " + notice
	if prev, ok := obj["systemMessage"].(string); ok && prev != "" {
		msg = prev + "\n" + msg
	}
	obj["systemMessage"] = msg
	b, _ := json.Marshal(obj)
	return append(b, '\n')
}

// checked: the events whose content is checked for credentials, and where that content comes from.
var checked = map[string]string{"UserPromptSubmit": "prompt", "PreToolUse": "tool_input", "PostToolUse": "tool_result"}

func handle(s Store, event string, in io.Reader, now time.Time, notice *string) ([]byte, error) {
	kind, known := eventKind[event]
	if !known {
		return nil, nil
	}
	raw, err := io.ReadAll(io.LimitReader(in, maxPayload+1))
	if err != nil {
		return CannotCheck(event, whyInput), gap(s, Unattributed, now, event+" hook payload could not be read")
	}
	if len(raw) > maxPayload {
		return CannotCheck(event, whyLarge), gap(s, Unattributed, now, fmt.Sprintf("%s hook payload larger than %d bytes not recorded", event, maxPayload))
	}
	var h payload
	if err := json.Unmarshal(raw, &h); err != nil || h.SessionID == "" {
		return CannotCheck(event, whyInput), gap(s, Unattributed, now, "unparseable "+event+" hook payload")
	}
	// Every event's summary hides the developer's own keys: the agent can quote one in its last
	// message, an error or a denial reason, not only in a prompt or a tool call (10 Nov).
	g := loadGuard(s)

	e := record.Entry{Agent: Agent, SessionID: h.SessionID, Kind: kind, ToolName: h.ToolName,
		ToolUseID: h.ToolUseID, TSAgent: now.UTC()}
	switch event {
	case "SubagentStart", "SubagentStop", "PreToolUse", "PostToolUse", "PostToolUseFailure":
		e.AgentInstanceID = h.AgentID // set on a tool call a sub-agent made: it is not in the main transcript
	}
	// What is hashed, never kept: the content an entry is about.
	var evKind record.EvidenceKind
	var ev []byte
	var claimsLine ClaimsLine // Stop: the turn end's claims line (claims.go)
	var stopAnswer []byte     // Stop: the ask for a claims block, when one is due
	switch event {
	case "SessionStart":
		e.Summary = "session started" + g.kv("source", h.Source) + g.hide(takeCheckpoint(s, h, now)) + projectTook.note()
	case "SubagentStart":
		e.Summary = "sub-agent started" + g.kv("type", h.AgentType)
	case "SubagentStop":
		e.Summary = "sub-agent ended" + g.kv("type", h.AgentType)
		evKind, ev = record.EvidenceHookPayload, raw
	case "UserPromptSubmit":
		prompt := ""
		if h.Prompt != nil {
			prompt = *h.Prompt
		}
		e.Summary = "prompt: " + g.text(prompt)
		e.PromptID = plainPromptID(h.PromptID)
		evKind, ev = record.EvidencePrompt, []byte(prompt)
	case "PreToolUse":
		e.Summary = toolSummary(h.ToolName, h.ToolInput, g.text)
		e.Hosts = hostsIn(h.ToolName, h.ToolInput)
		evKind, ev = record.EvidenceToolInput, h.ToolInput
		if h.ToolName == "Bash" {
			// judged on the whole command, before any cut or hashing: the claims ask counts only a Bash call
			// that can change something (worktools.go)
			noteBash(s, h.SessionID, h.ToolUseID, h.ToolInput)
		}
	case "PostToolUse":
		e.Summary = fmt.Sprintf("%s result (%d bytes)", h.ToolName, len(h.ToolResponse))
		evKind, ev = record.EvidenceToolOutput, h.ToolResponse
		if h.ToolName == "Bash" {
			forgetBash(s, h.SessionID, h.ToolUseID, h.ToolInput) // the command that ran, judged again
		}
	case "PostToolUseFailure":
		e.Summary = h.ToolName + " failed: " + g.text(h.Error)
		evKind, ev = record.EvidenceToolOutput, []byte(h.Error) // the text the transcript shows as the call's result
		if h.ToolName == "Bash" {
			forgetBash(s, h.SessionID, h.ToolUseID, h.ToolInput)
		}
	case "PermissionDenied":
		e.Summary = h.ToolName + " permission denied" + g.kvText("reason", h.Reason)
		evKind, ev = record.EvidenceHookPayload, raw
	case "Stop":
		e.Summary = "turn ended"
		var ctally string
		claimsLine, ctally, stopAnswer = claimsAtStop(s, g, h, now)
		tally := verdictAtStop(s, g, h.SessionID, h.TranscriptPath, h.LastMessage) + ctally
		if h.LastMessage != "" {
			// The tally goes first: a long message is cut at the summary's length, the tally is not.
			e.Summary += tally + ": " + g.text(h.LastMessage)
			evKind, ev = record.EvidenceHookPayload, raw
		} else {
			e.Summary += tally
		}
	case "ConfigChange":
		e.Summary = "settings changed" + g.kv("source", h.Source) + g.kv("file", h.FilePath) + projectTook.note()
		evKind, ev = record.EvidenceHookPayload, raw
	case "SessionEnd":
		e.Summary = "session ended" + g.kv("reason", h.Reason)
		dropBashNotes(s, h.SessionID)
		dropWitnessNotes(s, h.SessionID)
	}
	// The credential check (step 3): what the content carries, and whether it is refused.
	var (
		text     string
		ms       []redact.Match
		cut      bool
		winShort bool // text is the scan window, shorter than the event: its last word may be part of a longer one
		answer   []byte
		own      []string
		rules    []string
		blocking = event == "UserPromptSubmit" || event == "PreToolUse"
	)
	if src := checked[event]; src != "" {
		text = string(ev)
		ms, cut = g.findings(text)
		if cut {
			// the alert excerpts come from what was checked, never from text past it
			w := scanWindow(text)
			winShort = len(w) < len(text)
			text = w
		}
		for _, m := range ms {
			if label, ok := isOwn(m); ok {
				own = append(own, label)
			} else {
				rules = append(rules, m.RuleID)
			}
		}
		if blocking && (len(own) > 0 || (g.cfg.BlockAll && len(rules) > 0)) {
			answer = refusal(event, refuseReason(event, h.ToolName, own, rules))
		}
	}
	cfgErr := error(nil)
	if blocking {
		if err := s.closed(configPath(s)); err != nil && answer == nil {
			answer = CannotCheck(event, whyFolder(err))
		}
		if cfgErr = brokenConfig(s); cfgErr != nil && answer == nil {
			answer = CannotCheck(event, whyFile(s, "config.json"))
		}
		if g.keysErr != nil && answer == nil {
			answer = CannotCheck(event, whyKeys(s, g.keysErr))
		}
	}
	// A person's pause refuses every tool call of the session until they resume it.
	if event == "PreToolUse" {
		switch p, err := pauseInForce(s, h.SessionID); {
		case err != nil && answer == nil:
			answer = CannotCheck(event, whyNoPause(err))
		case p != nil:
			answer = refusal(event, pauseReason(g, h.SessionID, p))
			e.Summary = "refused, session paused: " + e.Summary
		case answer == nil:
			if what := onlyAPerson(s, h.ToolName, h.Cwd, h.ToolInput); what != "" {
				why := "onedroid: this call was refused: it " + what + ", and only a person may do that, in a terminal of their own."
				if strings.HasPrefix(what, "could ") { // the guard reads a name that is written out as it is, and need not guess
					why += " OneDroid tells that from the names that the line hands to its commands. If it only reads there, or changes something else, write the file and the folder out in the command itself."
				}
				answer = refusal(event, why)
			}
		}
	}
	if answer != nil && !strings.HasPrefix(e.Summary, "refused") {
		e.Summary = "refused: " + e.Summary
	}
	if event == "Stop" {
		answer = stopAnswer
	}
	// The claims a turn submits with `onedroid claims submit` (claimsubmit.go): a submit call is kept at its PreToolUse,
	// unless refused, and counts for the Stop only once the command received the rows.
	switch {
	case event == "SessionStart":
		sweepClaimsCalls(s, now, h.SessionID) // what a killed session left (the second check of #25, N6; #28, F1)
	case event == "UserPromptSubmit":
		if !inTurn(s, h.SessionID, e.PromptID) { // a message in the middle of a turn ends nothing
			forgetSubmitted(s, h.SessionID)
		}
	case event == "PreToolUse" && answer == nil:
		keepClaimsCall(s, h)
		noteWitnessOn(s, h, now) // a release, pull request, deploy or document: witnessnote.go (B12)
	case event == "PermissionDenied", event == "PostToolUseFailure":
		if event == "PermissionDenied" {
			dropWitnessNote(s, h.SessionID, h.ToolUseID) // a denied call did not happen
		}
		dropPendingCall(s, h.SessionID, h.ToolUseID) // a refused or failed submit hands over nothing (N1)
	case event == "PostToolUse":
		afterCall(s, h) // a claims file counts only once its Write ran, and a push once git said what it pushed: notespush.go
	case event == "Stop" && !claimsLine.Asked:
		// the turn has ended (a Stop that asks for claims does not end it): nothing of its claims calls is kept
		forgetClaimsCalls(s, h.SessionID)
	case event == "SessionEnd":
		// the session ended, with no Stop when the person quit or cleared mid-turn: no Stop will use the received rows
		// either (the third check of #28, N2)
		forgetSubmitted(s, h.SessionID)
	}

	e.Summary = summaryMax(e.Summary, g.summaryRunes())
	entries := append([]record.Entry{e}, transcriptRefusals(s, g, event, h, now)...) // refusals.go
	var manifests []record.Manifest
	if evKind != "" {
		m := hashOnly(evKind, ev, "")
		entries[0].EvidenceRef = m.EvidenceRef
		manifests = append(manifests, m)
	}
	if cut {
		entries = append(entries, record.Entry{Agent: Agent, SessionID: h.SessionID, Kind: record.KindCollectionGap,
			TSAgent: now.UTC(), Summary: fmt.Sprintf("%s: only the first %d bytes were checked for credential patterns; your registered keys were looked for in all of it", checked[event], maxScan)})
	}
	if n := g.olderKeysFell(); n > 0 { // some of what this hook read was checked the bounded way for these keys
		*notice = OlderKeysNotice(n)
		entries = append(entries, record.Entry{Agent: Agent, SessionID: h.SessionID, Kind: record.KindCollectionGap,
			TSAgent: now.UTC(), Summary: summary(*notice)})
	}
	if n := g.taggedKeysFell(); n > 0 { // the same for the keys with a current tag, past ownFastBudget
		msg := LargeTextNotice(n)
		andNotice(notice, msg)
		entries = append(entries, record.Entry{Agent: Agent, SessionID: h.SessionID, Kind: record.KindCollectionGap,
			TSAgent: now.UTC(), Summary: summary(msg)})
	}
	if checked[event] != "" && g.keysErr != nil { // said once per checked event, not on every hook
		entries = append(entries, record.Entry{Agent: Agent, SessionID: h.SessionID, Kind: record.KindCollectionGap,
			TSAgent: now.UTC(), Summary: summary("own keys not checked: " + oneLine(g.keysErr.Error()))})
	}
	if cfgErr != nil {
		entries = append(entries, record.Entry{Agent: Agent, SessionID: h.SessionID, Kind: record.KindCollectionGap,
			TSAgent: now.UTC(), Summary: summary("config.json could not be used, so the call was refused: " + errClass(cfgErr))})
	}
	noTranscript := event == "SessionEnd" && h.TranscriptPath != "" && wroteNoTranscript(s, h.SessionID, h.TranscriptPath)
	if noTranscript {
		entries[0].Summary = summaryMax(entries[0].Summary+noTranscriptMarker, g.summaryRunes())
	} else if event == "SessionEnd" && h.TranscriptPath != "" {
		te, tm := transcript(h.SessionID, h.TranscriptPath, now)
		entries = append(entries, te)
		if tm != nil {
			manifests = append(manifests, *tm)
			// The heartbeat: what the transcript holds that no hook recorded.
			if prior, err := sessionEntries(s, h.SessionID); err == nil {
				entries = append(entries, heartbeatGaps(s, prior, h.SessionID, h.TranscriptPath, now)...)
			}
		}
	}
	for _, x := range entries {
		if err := record.ValidateEntryMax(x, g.summaryRunes()); err != nil {
			return answer, gap(s, h.SessionID, now, event+" entry not valid: "+err.Error())
		}
	}
	seq, err := s.appendSeq(h.SessionID, entries, manifests)
	if err != nil {
		if gerr := gap(s, h.SessionID, now, event+" could not be recorded: "+errClass(err)); gerr != nil {
			return answer, err
		}
		return answer, nil
	}
	if (event == "Stop" || event == "SessionEnd") && h.TranscriptPath != "" && !noTranscript {
		// Tokens and cost per message, spooled for the plane. Best effort: a failure is a gap, never a blocked turn.
		_, uerr := spoolUsage(s, h.SessionID, h.TranscriptPath, event == "SessionEnd", now)
		switch {
		case uerr == nil && event == "SessionEnd":
			resolveUsage(s, h.SessionID, h.TranscriptPath, now) // counted in full: an earlier Stop deferral no longer stands
		case uerr != nil && event == "Stop" && errors.Is(uerr, errUsageCut):
			deferUsage(s, h.SessionID, h.TranscriptPath, now) // the read resumes at the next hook: said once, not on every Stop
		case uerr != nil:
			gap(s, h.SessionID, now, "usage not counted at "+event+": "+errClass(uerr))
		}
	}
	if len(ms) > 0 {
		// the excerpts are cut from text (the window when cut): the matches they redact are those inside it, an own key
		// that crosses its end clipped there (so its first part reads as redacted beside a neighbour), one past it left out
		inText := make([]redact.Match, 0, len(ms))
		for _, m := range ms {
			if m.Start < len(text) {
				m.End = min(m.End, len(text))
				inText = append(inText, m)
			}
		}
		alerts := make([]Alert, 0, len(ms))
		for _, m := range ms {
			ex := ""
			// an own key found past the window the generic rules read has no excerpt: the text around it was not
			// checked for other credentials, and a cut there could leave part of one in the clear
			if g.cfg.TextMode() != ModeHash && m.End <= len(text) { // in hash mode the alert names the rule and where, never the text around it
				x := excerpt(text, inText, m)
				if winShort && m.End+excerptContext >= len(text) {
					// the excerpt reaches the end of what was read: its last word may be the first part of a key or a
					// credential that crosses that end and was not recognised, so it is left out
					x = dropLastWord(x)
				}
				ex = g.line(x)
			}
			a := Alert{AlertID: newUUID(), SessionID: h.SessionID, Sequence: seq, Source: checked[event],
				ToolName: h.ToolName, RuleID: m.RuleID, RuleVersion: m.RuleVersion, Severity: m.Severity,
				ExcerptRedacted: ex, Status: "open", OpenedAt: now.UTC(), Blocked: answer != nil}
			if label, ok := isOwn(m); ok {
				a.RuleID, a.FingerprintName = OwnKeyRule, label
			}
			alerts = append(alerts, a)
		}
		andNotice(notice, seenNotice(s, h.SessionID, alerts))
		if err := raiseAlerts(s, alerts); err != nil {
			gap(s, h.SessionID, now, "credential alerts could not be written: "+errClass(err))
		}
	}
	if event == "SessionStart" {
		FlagOpen(s, now, h.SessionID)
	}
	if event == "SessionStart" || event == "ConfigChange" {
		andNotice(notice, hooksNotice(s))
	}
	if event == "Stop" {
		claimsLine.Sequence = seq
		if err := appendClaims(s, claimsLine); err != nil {
			gap(s, h.SessionID, now, "the claims line could not be written: "+errClass(err))
		}
	}
	return answer, nil
}

// takeCheckpoint snapshots the session's worktree and says how it went, for the
// session_start summary. It never fails the hook: a checkpoint that could not be taken is named
// in the summary, and the session goes on. VALOR_CHECKPOINT=off turns it off.
func takeCheckpoint(s Store, h payload, now time.Time) string {
	switch {
	case strings.EqualFold(os.Getenv("VALOR_CHECKPOINT"), "off"):
		return " checkpoint=off"
	case h.Cwd == "":
		return " checkpoint=none (no folder in the hook payload)"
	}
	lim := checkpoint.Default
	lim.Own = ownKeyIn(s)
	cp, err := checkpoint.Take(s.Dir, h.Cwd, h.SessionID, now, lim)
	switch {
	case errors.Is(err, checkpoint.ErrNotRepo):
		return " checkpoint=none (not a git worktree)"
	case err != nil:
		return " checkpoint failed: " + oneLine(errClass(err))
	}
	if err := checkpoint.Append(s.Dir, cp); err != nil {
		return " checkpoint " + cp.Commit[:12] + " taken but not listed: " + oneLine(errClass(err))
	}
	out := fmt.Sprintf(" checkpoint=%s files=%d new=%s", cp.Commit[:12], cp.Files, strings.ReplaceAll(checkpoint.Human(cp.NewBytes), " ", ""))
	if len(cp.Skipped) > 0 {
		out += fmt.Sprintf(" skipped=%d", len(cp.Skipped))
	}
	return out
}

// ownKeyIn says whether a text holds one of the developer's own keys, for a checkpoint. Where the search gave up on its
// budget, or the keys cannot be read, that is not known, and the answer is yes. nil when no key is registered.
func ownKeyIn(s Store) func(string) bool {
	g := loadGuard(s) // its own: what the search costs here is not the hook's
	if g.keysErr == nil && len(g.keys) == 0 {
		return nil
	}
	return func(text string) bool {
		return g.keysErr != nil || len(g.own(text)) > 0 || g.olderKeysFell() > 0 || g.taggedKeysFell() > 0
	}
}

// gap records that something could not be recorded; the error is returned only when not even
// the gap could be written.
func gap(s Store, session string, now time.Time, reason string) error {
	e := record.Entry{Agent: Agent, SessionID: session, Kind: record.KindCollectionGap,
		Summary: summary(oneLine(reason)), TSAgent: now.UTC()}
	return s.Append(session, []record.Entry{e}, nil)
}

func hashOnly(kind record.EvidenceKind, data []byte, diskSHA string) record.Manifest {
	sum := sha256.Sum256(data)
	f := false
	return record.Manifest{EvidenceRef: newUUID(), Kind: kind, TotalSize: int64(len(data)),
		SHA256Whole: hex.EncodeToString(sum[:]), SHA256Disk: diskSHA, Chunks: []string{}, Stored: &f}
}

// noTranscriptMarker ends the session_end summary of a session Claude Code wrote no transcript for (wroteNoTranscript);
// doctor reads it to say why there is no transcript to check against.
const noTranscriptMarker = "; no transcript: Claude Code writes none for a session without a prompt"

// wroteNoTranscript: at SessionEnd, the transcript file does not exist and the session's record
// holds no conversation (no prompt, model call, tool call or message). Claude Code writes no
// transcript for such a session (a shell that only ran /login, seen 16 Nov 2026 in OpenShell),
// so its absence is not a gap. A missing transcript after any conversation still is one.
func wroteNoTranscript(s Store, session, path string) bool {
	if _, err := os.Lstat(path); !errors.Is(err, os.ErrNotExist) {
		return false
	}
	prior, err := sessionEntries(s, session)
	if err != nil {
		return false
	}
	return noConversation(prior)
}

// noConversation reports whether a record holds only a session's lifecycle: no prompt, model call, tool call or message.
func noConversation(es []record.Entry) bool {
	for _, e := range es {
		switch e.Kind {
		case record.KindSessionStart, record.KindSessionEnd, record.KindConfigChange, record.KindCollectionGap,
			record.KindPause, record.KindResume:
		default:
			return false
		}
	}
	return true
}

// transcript is the SessionEnd follow-up: the transcript's hash, as an entry with a hash-only
// manifest, or a collection_gap entry saying why there is none.
func transcript(session, path string, now time.Time) (record.Entry, *record.Manifest) {
	e := record.Entry{Agent: Agent, SessionID: session, TSAgent: now.UTC()}
	fail := func(why string) (record.Entry, *record.Manifest) {
		e.Kind, e.Summary = record.KindCollectionGap, "transcript "+why
		return e, nil
	}
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || filepath.Ext(path) != ".jsonl" {
		return fail("not readable as a .jsonl file")
	}
	if info.Size() > maxTranscript {
		return fail(fmt.Sprintf("larger than %d bytes not hashed", maxTranscript))
	}
	f, err := os.Open(path)
	if err != nil {
		return fail("could not be opened")
	}
	defer f.Close()
	h := sha256.New()
	n, err := io.Copy(h, io.LimitReader(f, maxTranscript+1))
	if err != nil {
		return fail("could not be read")
	}
	sum := hex.EncodeToString(h.Sum(nil))
	fl := false
	m := record.Manifest{EvidenceRef: newUUID(), Kind: record.EvidenceTranscript, TotalSize: n,
		SHA256Whole: sum, SHA256Disk: sum, Chunks: []string{}, Stored: &fl}
	e.Kind, e.EvidenceRef = record.KindTranscript, m.EvidenceRef
	e.Summary = fmt.Sprintf("transcript (%d bytes)", n)
	return e, &m
}

func kv(k, v string) string {
	if v == "" {
		return ""
	}
	return " " + k + "=" + oneLine(v)
}

// oneLine: redacted, single-line, at most summaryText runes.
func oneLine(s string) string { return oneLineMax(s, summaryText) }

// oneLineMax is oneLine with another bound. The text is redacted whole before it is cut, so a secret is never
// kept for sitting at a position the cut would have reached.
func oneLineMax(s string, max int) string { return cutLine(redact.Redact(s), max) }

// cutLine is an already redacted text on one line, its whitespace runs made single spaces, cut to max runes.
func cutLine(s string, max int) string {
	s = strings.Join(strings.Fields(s), " ")
	if c, cut := redact.Cut(s, max); cut { // a marker the cut would split is dropped whole, as the verdict's cut does
		s = c + "…"
	}
	return s
}

// maxSummary is record.ValidateEntry's bound on a summary, which a plane takes. Full text mode keeps longer
// ones in the local record (guard.summaryRunes).
const maxSummary = 512

// summary is the last guard before a summary is written: redacted again, control characters
// replaced, at most 512 characters (record.ValidateEntry's bound).
func summary(s string) string { return summaryMax(s, maxSummary) }

// summaryMax is summary with another bound (full text mode).
func summaryMax(s string, max int) string {
	s = redact.Redact(s)
	s = strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f {
			return ' '
		}
		return r
	}, s)
	if utf8.RuneCountInString(s) > max {
		c, _ := redact.Cut(s, max-1) // a marker the cut would split is dropped whole
		s = c + "…"
	}
	return s
}

func toolSummary(tool string, input json.RawMessage, line func(string) string) string {
	var in map[string]any
	_ = json.Unmarshal(input, &in)
	for _, k := range []string{"command", "cmd", "file_path", "path", "url", "pattern", "query", "description"} {
		if v, ok := in[k].(string); ok && v != "" {
			return tool + ": " + line(v)
		}
	}
	keys := make([]string, 0, len(in))
	for k := range in {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	// The key names are text from the agent too: an own key or a credential can be a key name. Each is redacted on
	// its own, then joined: redacted as one string, a credential's value ran on over the ", " after it and the
	// next name read as part of it.
	for i, k := range keys {
		keys[i] = line(k)
	}
	return tool + " (" + strings.Join(keys, ", ") + ")"
}

// errClass names an error without the machine's paths in it.
func errClass(err error) string {
	if pe, ok := err.(*os.PathError); ok {
		return pe.Op + ": " + pe.Err.Error()
	}
	return err.Error()
}
