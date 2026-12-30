// SPDX-License-Identifier: Apache-2.0

package recorder

// Refusals read from the transcript (Michal's d67 A, 14 Dec). Claude Code tells no hook about a call it refused before
// it ran because of a deny rule, a "No" in the permission dialog or another hook's block. Only auto mode's denials
// reach one (PermissionDenied), so the record shows a call that started and never ended. The transcript has the refusal.
// At the turn's end (Stop) and at SessionEnd the kit reads it there. For each refused call of the main thread whose
// answer the record does not have yet, it writes a permission_denied entry marked as read from the transcript after the
// fact. The entry holds the tool, the call's id, the refusal's kind, its reason (within the summary's length) and the
// transcript's time for it. The kinds are Claude Code's toolDenialKind, or hook-block and dialog-no for the older shapes
// (verdict.Refusal decides, for the turn-end check too). Not refusals: an interrupted or cancelled call (it may have
// taken effect), and Claude Code's own validation refusal (a <tool_use_error>: no hook fired, and doctor notes it).

import (
	"bufio"
	"encoding/json"
	"io"
	"os"
	"strings"
	"time"

	"github.com/OneDro1d/onedroid-indie/internal/verdict"
	"github.com/OneDro1d/onedroid-indie/record"
)

// transcriptRefusals: the permission_denied entries for event (Stop or SessionEnd; none for another event). The record
// is read first, so a call it already answers (a PostToolUse, a failure, a PermissionDenied, an earlier entry of this
// kind) or one the kit refused itself is not written again.
func transcriptRefusals(s Store, g *guard, event string, h payload, now time.Time) []record.Entry {
	if (event != "Stop" && event != "SessionEnd") || h.TranscriptPath == "" {
		return nil
	}
	fi, err := os.Stat(h.TranscriptPath)
	if err != nil || !fi.Mode().IsRegular() {
		return nil
	}
	prior, err := sessionEntries(s, h.SessionID)
	if err != nil {
		return nil
	}
	answered := map[string]bool{}
	for _, e := range prior {
		switch {
		case e.ToolUseID == "":
		case e.Kind == record.KindToolResult, e.Kind == record.KindToolFailure, e.Kind == record.KindPermissionDenied:
			answered[e.ToolUseID] = true
		case e.Kind == record.KindToolCall && strings.HasPrefix(e.Summary, "refused"):
			answered[e.ToolUseID] = true // the kit's own refusal is in the record already
		}
	}
	f, err := os.Open(h.TranscriptPath)
	if err != nil {
		return nil
	}
	defer f.Close()
	names, before := map[string]string{}, newEarlier(s, h.SessionID)
	var out []record.Entry
	sc := bufio.NewScanner(io.LimitReader(f, maxVerdictTranscript))
	sc.Buffer(make([]byte, 1<<20), 64<<20)
	for sc.Scan() {
		var l tLine
		if json.Unmarshal(sc.Bytes(), &l) != nil || l.Message == nil || l.Side || (l.Type != "assistant" && l.Type != "user") {
			continue // a sub-agent's calls are not the main thread's; api-request-blob lines repeat the conversation
		}
		var bs []tBlock
		if json.Unmarshal(l.Message.Content, &bs) != nil {
			continue
		}
		for _, b := range bs {
			switch {
			case l.Type == "assistant" && b.Type == "tool_use" && b.ID != "":
				names[b.ID] = b.Name
				if _, ok := before.holding(l.ForkedFrom, b.ID); ok {
					answered[b.ID] = true // copied from an earlier session, whose record it is for
				}
			case l.Type == "user" && b.Type == "tool_result" && names[b.ToolUseID] != "" && !answered[b.ToolUseID]:
				kind, never, reason := verdict.Refusal(l.ToolDenialKind, b.IsError, b.Content, l.ToolUseResult)
				if !never {
					continue
				}
				answered[b.ToolUseID] = true
				at := now.UTC()
				if t, err := time.Parse(time.RFC3339Nano, l.Timestamp); err == nil {
					at = t.UTC()
				}
				e := record.Entry{Agent: Agent, SessionID: h.SessionID, Kind: record.KindPermissionDenied, ToolName: names[b.ToolUseID],
					ToolUseID: b.ToolUseID, TSAgent: at,
					Summary: names[b.ToolUseID] + afterTheFact + " kind=" + kind + g.kvText("reason", reason)}
				e.Summary = summaryMax(e.Summary, g.summaryRunes())
				out = append(out, e)
			}
		}
	}
	return out
}
