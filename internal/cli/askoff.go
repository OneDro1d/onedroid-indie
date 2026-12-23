// SPDX-License-Identifier: Apache-2.0

package cli

// askoff.go — the claims ask turned off by the person, and the one thing that still asks: their consent to have the
// claim witness check a turn (recorder/askneeded.go).

import (
	"encoding/json"
	"fmt"
	"io"
	"strings"

	"github.com/OneDro1d/onedroid-indie/internal/recorder"
)

// askOffLineStays is what `claims ask off` says of B12's line, so nobody reads that line as the ask coming back.
const askOffLineStays = "A turn that made a release, a pull request, a deploy or a document and has no claims can still end with `" +
	witnessNoClaims + "`: a line for you, not the ask coming back."

func init() { recorder.WitnessWillCheck = witnessWillCheck }

// witnessWillCheck is witnessActive's answer for a turn that is still ending, from the notes the Stop hook read: the
// session's own setting or the home's, the kinds it checks, a stored key and a recorded consent.
func witnessWillCheck(s recorder.Store, c recorder.Config, session string, notes []recorder.Note) bool {
	c, _ = effectiveRemote(s, c, session)
	if len(onlyNotes(c, notes)) == 0 {
		return false
	}
	_, ok := witnessKeyAndConsent(s, c)
	return ok
}

// askAtSessionStart says whether the session that starts is told to hand over its claims: the ask in force for it.
func askAtSessionStart(s recorder.Store, payload []byte) bool {
	var h struct {
		SessionID string `json:"session_id"`
	}
	json.Unmarshal(payload, &h) // no id: the home's setting
	on, _ := recorder.AskInForce(s, recorder.LoadConfig(s), h.SessionID)
	return on
}

// initAskOffLines is what `init --claude` says in a home whose ask is off.
func initAskOffLines(s recorder.Store, stdout io.Writer) {
	fmt.Fprintln(stdout, "Claims ask: off. A block the agent writes is still kept (onedroid claims); none is asked for. One session turns it on for itself with `onedroid claims ask on --session`; every session with `onedroid claims ask on`.")
	askOffWitnessLine(s, "", stdout)
}

// madeText is "a document", "a release or a document", "a release, a pull request, a deploy or a document".
func madeText(kinds []string) string {
	var out []string
	for _, k := range kinds {
		out = append(out, "a "+k)
	}
	if n := len(out); n > 1 {
		return strings.Join(out[:n-1], ", ") + " or " + out[n-1]
	}
	return strings.Join(out, "")
}

// askOffWitnessLine tells a person whose ask is off that the witness they agreed to still has its turns asked.
func askOffWitnessLine(s recorder.Store, session string, stdout io.Writer) {
	c, _ := effectiveRemote(s, recorder.LoadConfig(s), session)
	if _, ok := witnessKeyAndConsent(s, c); !ok {
		return
	}
	fmt.Fprintf(stdout, "Still asked: a turn that made %s, because the claim witness is on for it. Stop that: %s\n", madeText(onlyKinds(c)), recorder.WitnessOffCommand(s, session))
}
