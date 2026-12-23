// SPDX-License-Identifier: Apache-2.0

package recorder

// askneeded.go — whether the turn that is ending is asked for claims. A person's off is an off: at a turn that made a
// release, a pull request, a deploy or a document (B12) it gives way only to the same person's consent to have the claim
// witness check that turn, which needs claims to check.

import "time"

// WitnessWillCheck says whether the claim witness will check a turn with these notes: a key, a recorded consent, and a
// setting (the session's own, else the home's) that covers one of the notes' kinds. The cli package, which holds the
// witness's settings, sets it; nil (this package alone) means no witness.
var WitnessWillCheck func(s Store, c Config, session string, notes []Note) bool

// WitnessOffCommand is the command that turns the claim witness off where it was turned on: the session's own setting, or
// the home's.
func WitnessOffCommand(s Store, session string) string {
	if r, err := SessionRemoteState(s, session); r != nil && err == nil {
		return "onedroid claims remote off --session"
	}
	return "onedroid claims remote off"
}

// askOffNote is added to the ask of a turn that is asked although the person turned the ask off.
func askOffNote(s Store, session string) string {
	return " Asked although the claims ask is off, because the claim witness is on for such turns: `" + WitnessOffCommand(s, session) + "` stops that."
}

// AskInForce is the claims ask that holds for a session: its own choice (`claims ask on|off --session`), else the home's.
// chosen says a person set it; false is a home that never chose.
func AskInForce(s Store, c Config, session string) (on, chosen bool) {
	if own, set := sessionAsk(s, session); set {
		return own, true
	}
	return c.ClaimsAsk, c.ClaimsAsk || c.ClaimsAskSet
}

// askNeeded says whether the Stop hook asks this turn for claims:
//   - the ask is on and the turn changed something; or
//   - the turn made one of B12's kinds, and the ask is on, or was never chosen, or the witness will check the turn.
func askNeeded(s Store, g *guard, h payload, now time.Time) bool {
	c := LoadConfig(s)
	on, chosen := AskInForce(s, c, h.SessionID)
	if on && turnDidWork(s, c, h.SessionID) {
		return true
	}
	notes := notesAtStop(s, g, h, now)
	if len(notes) == 0 {
		return false
	}
	return on || !chosen || (WitnessWillCheck != nil && WitnessWillCheck(s, c, h.SessionID, notes))
}
