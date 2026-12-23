// SPDX-License-Identifier: Apache-2.0

package recorder

// witnessturn.go — B12, the turn that made a release, a pull request, a deploy or a document. The PreToolUse hook noted
// each such call (witnessnote.go). At the turn's end the Stop hook counts the notes of THIS turn (since the last prompt),
// leaving out any call that was refused before it ran, and a turn with one is asked for claims (askneeded.go says when).

import (
	"time"

	"github.com/OneDro1d/onedroid-indie/internal/claims"
	"github.com/OneDro1d/onedroid-indie/record"
)

// WitnessAskText is the ask for a turn that made one of the kinds: the usual ask, and, once, where to put the result.
const WitnessAskText = claims.AskText + ". This turn made a release, a pull request, a deploy or a document: " +
	"put its claims and the witness record into what you made (the pull request's body or a comment, the release notes, " +
	"the document's footer); `onedroid claims footer` prints them as Markdown."

// turnStart is the time of the session's last prompt: the start of this turn. Zero when the record holds none.
func turnStart(es []record.Entry) time.Time {
	var at time.Time
	for _, e := range es {
		if e.Kind == record.KindPrompt {
			at = e.TSAgent
		}
	}
	return at
}

// WitnessTurnNotes are this turn's notes of a release, a pull request, a deploy or a document, oldest first, without a
// call the record shows was refused before it ran (a permission_denied entry for its tool_use_id, whether the hook or
// Claude Code's transcript told of it). refused is more ids to leave out (refusals not yet written to the record).
func WitnessTurnNotes(s Store, session string, refused map[string]bool) []Note {
	es, _ := sessionEntries(s, session)
	return witnessTurnNotes(s, session, es, refused)
}

func witnessTurnNotes(s Store, session string, es []record.Entry, refused map[string]bool) []Note {
	notes := TurnKinds(s, session, turnStart(es))
	if len(notes) == 0 {
		return nil
	}
	denied := map[string]bool{}
	for _, e := range es {
		if e.Kind == record.KindPermissionDenied && e.ToolUseID != "" {
			denied[e.ToolUseID] = true
		}
	}
	var out []Note
	for _, n := range notes {
		if !denied[n.ToolUseID] && !refused[n.ToolUseID] {
			out = append(out, n)
		}
	}
	return out
}

// witnessedTurnAtStop says whether the turn that is ending made one of the kinds with a call that was not refused. The
// transcript's refusals are read as the Stop entry will record them (they are not in the record yet).
func witnessedTurnAtStop(s Store, g *guard, h payload, now time.Time) bool {
	return len(notesAtStop(s, g, h, now)) > 0
}

// notesAtStop are the notes witnessedTurnAtStop counts.
func notesAtStop(s Store, g *guard, h payload, now time.Time) []Note {
	es, _ := sessionEntries(s, h.SessionID)
	refused := map[string]bool{}
	if len(TurnKinds(s, h.SessionID, turnStart(es))) == 0 {
		return nil
	}
	for _, e := range transcriptRefusals(s, g, "Stop", h, now) {
		refused[e.ToolUseID] = true
	}
	return witnessTurnNotes(s, h.SessionID, es, refused)
}

// askReason is the Stop answer's reason for the ask: the usual text, with where to put the witness record when the turn
// is one that made a release, a pull request, a deploy or a document, and why it is asked when the ask is off.
func askReason(s Store, g *guard, h payload, now time.Time) string {
	if witnessedTurnAtStop(s, g, h, now) {
		if on, chosen := AskInForce(s, LoadConfig(s), h.SessionID); chosen && !on {
			return WitnessAskText + askOffNote(s, h.SessionID)
		}
		return WitnessAskText
	}
	return claims.AskText
}
