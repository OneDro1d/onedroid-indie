// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/OneDro1d/onedroid-indie/internal/recorder"
	"github.com/OneDro1d/onedroid-indie/record"
)

// stopAudit runs the turn audit after the recorder wrote the turn end, and returns Claude Code's answer to the Stop
// hook: the recorder's own answer when it has one (the ask for a claims block comes first), else a send-back with
// the claims to fix (decision block), else the audit for the human (systemMessage), else nothing. Any error answers
// nothing: a Stop answer must never trap the agent.
// since is when the hook started, before the recorder built this Stop's verdict.
func stopAudit(s recorder.Store, payload []byte, recorderAnswer []byte, since, now time.Time) (answer []byte) {
	defer func() {
		if recover() != nil {
			answer = recorderAnswer
		}
	}()
	if len(recorderAnswer) > 0 {
		countAsk(s, payload, recorderAnswer)
		return recorderAnswer
	}
	var h struct {
		SessionID   string `json:"session_id"`
		Cwd         string `json:"cwd"`
		LastMessage string `json:"last_assistant_message"`
	}
	if json.Unmarshal(payload, &h) != nil || h.SessionID == "" {
		return nil
	}
	entries, err := recorder.SessionEntries(s, h.SessionID)
	if err != nil {
		return nil
	}
	stopSeq, promptSeq := int64(-1), turnPromptSeq(entries)
	for _, e := range entries {
		if e.Kind == record.KindAssistantMessage {
			stopSeq = e.Sequence
		}
	}
	if stopSeq < 0 {
		return nil
	}
	dir := h.Cwd
	if dir == "" {
		dir, _ = os.Getwd()
	}
	st := loadRounds(s, h.SessionID)
	if st.PromptSeq != promptSeq {
		st = fixRounds{PromptSeq: promptSeq}
	}
	v := recorder.VerdictAtThisStop(s, h.SessionID, since, h.LastMessage)
	cfg := recorder.LoadConfig(s)
	rcfg, own := effectiveRemote(s, cfg, h.SessionID) // B14: the session's own witness setting wins over the home's
	// the claim witness (remotecheck.go, block rows) and GitHub (ghcheck.go, reply push lines): each only when turned on
	a := carryOpen(remoteAudit(s, rcfg, h.SessionID, stopSeq, dir, githubAudit(s, cfg, dir, v, auditTurn(s, h.SessionID, stopSeq, dir, v))), st.Open)
	// B12 and B14: what became of the witness check, as a line under the claims and in the saved audit. Never an entry of
	// the session's record: a plane that does not know its kind would report the missing sequence number as lost data.
	wline, wrec := witnessTurnLines(s, rcfg, own, h.SessionID, a)
	if len(a.Lines) == 0 && wline == "" {
		return nil
	}
	a = scrubAudit(s, a)
	wline = scrubber(s)(wline)
	if wrec != "" {
		a.Witness = scrubber(s)(wrec)
	}
	if len(a.Lines) > 0 {
		saveAudit(s, a, now)
	}
	link := sessionLink(s, h.SessionID)

	var unsaved error
	if a.toFix() > 0 && !cfg.ClaimsFixOff && st.Rounds < a.cap() {
		st.Rounds++
		st.Open = a.fixableLines()
		// The count must persist, or the cap never holds and the agent is trapped: unsaved, report instead.
		if unsaved = saveRounds(s, h.SessionID, st); unsaved == nil {
			out, _ := json.Marshal(map[string]string{"decision": "block", "reason": a.fixReason(st.Rounds)})
			return out
		}
		st.Rounds--
	}
	msg := withWitnessLine(a.render(link), wline)
	switch {
	case unsaved != nil:
		msg += fmt.Sprintf("\n(not sent back to fix these: could not save the send-back count: %v)", unsaved)
	case a.toFix() > 0 && st.Rounds >= a.cap():
		msg += fmt.Sprintf("\n(sent back %d times to fix these; left as they are)", st.Rounds)
	}
	out, _ := json.Marshal(map[string]string{"systemMessage": msg})
	return out
}

// countAsk counts the recorder's ask for a claims block as one of the prompt's send-backs: "at most twice per prompt"
// counts every time the turn is kept from ending.
func countAsk(s recorder.Store, payload, recorderAnswer []byte) {
	var ans struct {
		Decision string `json:"decision"`
	}
	var h struct {
		SessionID string `json:"session_id"`
	}
	if json.Unmarshal(recorderAnswer, &ans) != nil || ans.Decision != "block" || json.Unmarshal(payload, &h) != nil || h.SessionID == "" {
		return
	}
	entries, err := recorder.SessionEntries(s, h.SessionID)
	if err != nil {
		return
	}
	promptSeq := turnPromptSeq(entries)
	st := loadRounds(s, h.SessionID)
	if st.PromptSeq != promptSeq {
		st = fixRounds{PromptSeq: promptSeq}
	}
	st.Rounds++
	_ = saveRounds(s, h.SessionID, st) // unsaved: the recorder asks only once per turn end anyway (stop_hook_active)
}

// turnPromptSeq is the record number of the prompt that started the turn, -1 when there is none.
func turnPromptSeq(entries []record.Entry) int64 {
	if p, ok := recorder.TurnPrompt(entries); ok {
		return p.Sequence
	}
	return -1
}

// fixRounds counts the send-backs of one prompt's turn.
type fixRounds struct {
	PromptSeq int64       `json:"prompt_seq"`
	Rounds    int         `json:"rounds"`
	Open      []auditLine `json:"open,omitempty"` // the block's red and orange rows at the last send-back
}

// fixableLines are the red and orange claims: the block's rows and the reply's sentences.
func (a turnAudit) fixableLines() []auditLine {
	var open []auditLine
	for _, l := range a.Lines {
		if (l.wrong() && ((l.Source == "block" && l.ID != "") || l.Source == "reply")) || a.witnessFix(l) {
			open = append(open, l)
		}
	}
	return open
}

// scrubber takes every secret out of a text: the developer's own registered keys and every credential, in one pass
// (recorder.Redactor), so a credential around an own key goes whole and a marker keeps its rule's name. Without the
// list of own keys, nothing is shown at all.
func scrubber(s recorder.Store) func(string) string {
	red, err := recorder.Redactor(s)
	return func(t string) string {
		if t == "" {
			return ""
		}
		if err != nil {
			return "(hidden: the kit could not read its list of your keys)"
		}
		return red(t)
	}
}

// memo keeps what f gave for a text: one audit scrubs the same commands for every claim row that comes to them
// (folderHidden), and a long session has thousands.
func memo(f func(string) string) func(string) string {
	seen := map[string]string{}
	return func(t string) string {
		if r, ok := seen[t]; ok {
			return r
		}
		r := f(t)
		seen[t] = r
		return r
	}
}

// scrubAudit takes every secret out of the audit before anyone sees or stores it: a cited file line is shown, and the
// line may hold a credential or the developer's own registered key (the message goes to the terminal, the send-back
// to the agent, the audit to audits/<session>.jsonl). What the audit cut short was scrubbed before the cut.
func scrubAudit(s recorder.Store, a turnAudit) turnAudit {
	clean := scrubber(s)
	lines := make([]auditLine, len(a.Lines))
	for i, l := range a.Lines {
		l.Text, l.Why, l.Prove = clean(l.Text), clean(l.Why), clean(l.Prove)
		if l.Remote != nil {
			r := *l.Remote
			r.Finding, r.Reason, r.Note, r.Quote = clean(r.Finding), clean(r.Reason), clean(r.Note), clean(r.Quote)
			r.Quotes = nil
			for _, q := range l.Remote.Quotes {
				r.Quotes = append(r.Quotes, clean(q))
			}
			r.Failing = nil
			for _, f := range l.Remote.Failing {
				r.Failing = append(r.Failing, clean(f))
			}
			l.Remote = &r
		}
		lines[i] = l
	}
	a.Lines = lines
	return a
}

const notAnswered = "not answered after the send-back (no claims at this turn end): "

// carryOpen keeps the claims sent back last time in view. A block row: with no block at this turn end it is still
// open (not answered); a new block that leaves it out withdraws it. A reply sentence the new reply does not say again
// is left out. Either way the audit says so instead of dropping it silently.
func carryOpen(a turnAudit, open []auditLine) turnAudit {
	if len(open) == 0 {
		return a
	}
	ids, said, hasBlock := map[string]bool{}, map[string]bool{}, false
	for _, l := range a.Lines {
		switch l.Source {
		case "block":
			hasBlock = true
			ids[l.ID] = true
		case "reply":
			said[l.Text] = true
		}
	}
	for _, o := range open {
		switch {
		case o.Source == "reply":
			if !said[o.Text] {
				a.Lines = append(a.Lines, auditLine{Mark: markGrey, Text: o.Text, Source: "reply",
					Why: "sent back as " + o.Mark + " (" + o.Why + "), then left out of the new reply"})
			}
		case !hasBlock:
			if !strings.HasPrefix(o.Why, notAnswered) {
				o.Why = notAnswered + o.Why
			}
			a.Lines = append(a.Lines, o)
		case !ids[o.ID]:
			a.Lines = append(a.Lines, auditLine{Mark: markGrey, ID: o.ID, Text: o.Text,
				Why: "withdrawn after the send-back: left out of the new claims", Source: "block"})
		}
	}
	return a
}

func auditFile(s recorder.Store, session, ext string) string {
	return recorder.AuditFile(s.Dir, session, ext)
}

func loadRounds(s recorder.Store, session string) fixRounds {
	var st fixRounds
	st.PromptSeq = -2
	if b, err := os.ReadFile(auditFile(s, session, ".rounds.json")); err == nil {
		_ = json.Unmarshal(b, &st)
	}
	return st
}

func saveRounds(s recorder.Store, session string, st fixRounds) error {
	b, err := json.Marshal(st)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Join(s.Dir, "audits"), 0o700); err != nil {
		return err
	}
	return os.WriteFile(auditFile(s, session, ".rounds.json"), b, 0o600)
}

// saveAudit appends the turn's audit to audits/<session>.jsonl: the dashboard shows each turn's marks from it.
func saveAudit(s recorder.Store, a turnAudit, now time.Time) {
	b, err := json.Marshal(struct {
		turnAudit
		TS time.Time `json:"ts"`
	}{a, now.UTC()})
	if err != nil {
		return
	}
	if os.MkdirAll(filepath.Join(s.Dir, "audits"), 0o700) != nil {
		return
	}
	f, err := os.OpenFile(auditFile(s, a.Session, ".jsonl"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return
	}
	defer f.Close()
	f.Write(append(b, '\n'))
}

// sessionLink is the dashboard's page for the session, when `onedroid ui` is running for this home (P3); else "". It is
// without the key: the line it stands in is kept in the transcript. A browser that opened the dashboard's link opens it.
func sessionLink(s recorder.Store, session string) string {
	u := runningUI(s)
	if u == "" {
		return ""
	}
	return u + "session?id=" + session
}
