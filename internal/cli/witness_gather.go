// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"fmt"
	"strings"

	"github.com/OneDro1d/onedroid-indie/record"
)

// gatherCommandEvidence matches a cited command to the session's tool calls. A call is read the way the verdict reads
// it: on Claude Code's transcript command, with its line breaks, when the transcript holds the call (by tool_use id) and
// its command, folded, is the one the signed record kept (the whole of it, or for a cut command its start). Else only
// the record's folded summary is left, which cannot show where a line ended: a heredoc in it is a caveat (shellcmd).
//
// A match whose part cited lies after the record's cut is in the transcript only: that is marked (transcriptCmd) and a
// decision that rests on it says so.
func gatherCommandEvidence(entries []recordEntry, command string, upTo int64) cmdEvidence {
	var ev cmdEvidence
	var full map[string]string
	loaded := false
	for _, en := range entries {
		if en.Kind != record.KindToolCall {
			continue
		}
		kept, wasCut, ok := commandText(en.Summary)
		if !ok {
			continue
		}
		// A call after the block's turn end is not evidence for it; a call the kit refused never ran. Each is kept apart,
		// to be shown with its label, and is never a hit.
		isRefused := strings.HasPrefix(en.Summary, "refused")
		if (upTo > 0 && en.Sequence > upTo) || isRefused {
			if matchCommandDetail(en.Summary, command, false).Found {
				if isRefused {
					ev.refused = append(ev.refused, en)
				} else {
					ev.later = append(ev.later, en)
				}
			}
			continue
		}
		if en.ToolName == "Bash" {
			ev.nbash++
		}
		if !loaded {
			loaded = true
			if len(entries) > 0 {
				full, ev.terr = transcriptCommands(entries[0].SessionID)
			}
		}
		succeeded := callSucceeded(entries, en)
		raw, haveRaw := "", false
		if f, ok := full[en.ToolUseID]; ok && en.ToolUseID != "" && len(shellTokens(foldCommand(command))) > 0 {
			folded := foldCommand(f)
			switch {
			case !wasCut && folded == kept, wasCut && strings.HasPrefix(folded, kept):
				raw, haveRaw = f, true
			case wasCut:
				ev.mismatched = append(ev.mismatched, en)
			}
		}
		if !haveRaw {
			m := matchCommandDetail(en.Summary, command, succeeded)
			if m.Skipped != "" {
				ev.skipped = append(ev.skipped, fmt.Sprintf("record #%d: %s", en.Sequence, m.Skipped))
			}
			switch {
			case m.Found:
				ev.hits = append(ev.hits, evHit{en: en, m: m})
			case m.AfterCut:
				ev.cutCalls = append(ev.cutCalls, en)
			}
			continue
		}
		m := matchLine(raw, command, succeeded)
		if !m.Found {
			if m.Skipped != "" {
				ev.skipped = append(ev.skipped, fmt.Sprintf("record #%d (in the transcript's whole command): %s", en.Sequence, m.Skipped))
			}
			continue
		}
		h := evHit{en: en, m: m}
		if wasCut {
			if rec := matchCommandDetail(en.Summary, command, succeeded); !rec.Found {
				h.transcriptCmd = raw // the part cited is after the record's cut
			}
		}
		ev.hits = append(ev.hits, h)
	}
	if len(ev.hits) > 0 {
		ev.mismatched = nil // only reported when nothing matched
	}
	return ev
}
