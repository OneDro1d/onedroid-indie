// SPDX-License-Identifier: Apache-2.0

package recorder

// turn.go — where a turn starts. A message that arrives while the agent works (a background command that ended, a
// message the person or another program sent meanwhile) fires UserPromptSubmit too, in the middle of the turn. Claude Code
// gives such a message the prompt_id of the turn it arrives in, and each new turn a new one, also after a turn the person
// stopped, which has no Stop (measured with 2.1.285 and 2.1.358). Taken for a new turn, the message made the turn lose
// the claims it had handed over, the work it is asked about and the count of its send-backs.

import (
	"regexp"

	"github.com/OneDro1d/onedroid-indie/record"
)

var rePromptID = regexp.MustCompile(`^[0-9A-Za-z-]{1,64}$`)

// plainPromptID is the hook's prompt_id, or "" when it is not a plain id: the record takes no other text in its place.
func plainPromptID(id string) string {
	if !rePromptID.MatchString(id) {
		return ""
	}
	return id
}

// TurnPrompt is the prompt that started the session's last turn: the last one whose id is not the one before it. Without
// ids (an older Claude Code) each prompt starts a turn. false: the entries hold no prompt.
func TurnPrompt(es []record.Entry) (record.Entry, bool) {
	var start record.Entry
	found := false
	for _, e := range es {
		if e.Kind == record.KindPrompt && !(found && sameTurn(start, e.PromptID)) {
			start, found = e, true
		}
	}
	return start, found
}

// sameTurn says whether a prompt with this id belongs to the turn that start began.
func sameTurn(start record.Entry, id string) bool {
	return id != "" && id == start.PromptID
}

// inTurn says whether the prompt a hook was called for arrived in the middle of the session's turn. A record that cannot
// be read is no reason to keep what an earlier turn handed over.
func inTurn(s Store, session, id string) bool {
	if id == "" {
		return false
	}
	es, err := sessionEntries(s, session)
	if err != nil {
		return false
	}
	start, found := TurnPrompt(es)
	return found && sameTurn(start, id)
}
