// SPDX-License-Identifier: Apache-2.0

package recorder

// continued.go: a session that Claude Code continued under a new id. Its transcript begins with a copy of the earlier
// session's lines (seen with 2.1.335 to 2.1.358): they carry the new id, and name the session they were copied from beside it
// (tx.Copied). The hooks of those tool calls ran in the earlier session, so its record holds them. That name is only text in a
// file: a copied call counts as recorded when the record of that session holds it, and not because the line says so.

import (
	"bufio"
	"encoding/json"
	"os"
	"strings"

	tx "github.com/OneDro1d/onedroid-indie/internal/transcript"
	"github.com/OneDro1d/onedroid-indie/record"
)

// recorded is what a record holds of tool calls, by their id.
type recorded struct{ called, resulted, refused map[string]bool }

func recordedIn(es []record.Entry) recorded {
	r := recorded{map[string]bool{}, map[string]bool{}, map[string]bool{}}
	for _, e := range es {
		if e.ToolUseID == "" {
			continue
		}
		switch e.Kind {
		case record.KindToolCall:
			r.called[e.ToolUseID] = true
			if strings.HasPrefix(e.Summary, "refused") {
				r.refused[e.ToolUseID] = true
			}
		case record.KindToolResult, record.KindToolFailure, record.KindPermissionDenied:
			r.resulted[e.ToolUseID] = true
		}
	}
	return r
}

// earlier finds the records of the sessions that session continues.
type earlier struct {
	s       Store
	session string
	chains  map[string][]recorded
}

func newEarlier(s Store, session string) *earlier {
	return &earlier{s, session, map[string][]recorded{}}
}

// holding is the record that holds the tool call id of a copied line.
func (k *earlier) holding(line tx.Copied, id string) (recorded, bool) {
	for _, from := range line.From(k.session) {
		for _, r := range k.chain(from) {
			if r.called[id] {
				return r, true
			}
		}
	}
	return recorded{}, false
}

// take adds what an earlier session's record holds of a copied call to have, and says whether one held it.
func (k *earlier) take(have recorded, line tx.Copied, id string) bool {
	if have.called[id] {
		return false
	}
	r, ok := k.holding(line, id)
	if ok {
		have.called[id] = true
		have.resulted[id] = have.resulted[id] || r.resulted[id]
		have.refused[id] = r.refused[id]
	}
	return ok
}

// maxEarlier bounds how many sessions back are read.
const maxEarlier = 50

// chain is the record of the session from, and of each session that one was continued from in its turn: the copied lines
// may name only the last.
func (k *earlier) chain(from string) []recorded {
	if c, ok := k.chains[from]; ok {
		return c
	}
	var c []recorded
	been := map[string]bool{k.session: true}
	for s := from; s != "" && !been[s] && len(been) <= maxEarlier; s = continuedFrom(s) {
		been[s] = true
		if es, err := sessionEntries(k.s, s); err == nil {
			c = append(c, recordedIn(es))
		}
	}
	k.chains[from] = c
	return c
}

// continuedFrom is the session whose lines a session's transcript begins with, "" when it is not known.
func continuedFrom(session string) string {
	p := transcriptFor(session)
	if fi, err := os.Stat(p); p == "" || err != nil || !fi.Mode().IsRegular() {
		return ""
	}
	f, err := os.Open(p)
	if err != nil {
		return ""
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 64<<10), 64<<20)
	for n := 0; n < 100 && sc.Scan(); n++ { // a few lines of Claude Code's own come first
		var l tx.Copied
		if json.Unmarshal(sc.Bytes(), &l) != nil {
			continue
		}
		if from := l.From(session); len(from) > 0 {
			return from[0]
		}
	}
	return ""
}

// afterTheFact marks a permission_denied entry that transcriptRefusals wrote: its time is the transcript's, so it does not
// show that the hooks ran then. The same words in another entry are that call's own text.
const afterTheFact = " refused before it ran (read from the transcript after the fact):"

func hookWasThere(e record.Entry) bool {
	readLater := e.Kind == record.KindPermissionDenied && strings.Contains(e.Summary, afterTheFact)
	return e.Kind != record.KindCollectionGap && !e.TSAgent.IsZero() && !readLater
}
