// SPDX-License-Identifier: Apache-2.0

package cli

// remotesession.go — B14. The claim witness for one session (`onedroid claims remote … --session`), for some kinds of
// output only (`releases --only`), and the word at every turn end whose claims it did not check:
// `claims not checked by witness (<why>)`, in the turn-end line and in the saved turn audit.

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/OneDro1d/onedroid-indie/internal/recorder"
	"github.com/OneDro1d/onedroid-indie/internal/witnessline"
	"github.com/OneDro1d/onedroid-indie/internal/witnesson"
)

const notCheckedLead = "claims not checked by witness"

const (
	whyOff        = "witness off"
	whyOffSession = "witness off for this session"
	whyNoKey      = "no key or consent: onedroid claims remote key, then onedroid claims remote releases --yes"
)

// effectiveRemote is the remote settings in force for a session: its own setting (remotesession.go in recorder) when it
// has one, else the home's. own says the session's own setting decided.
func effectiveRemote(s recorder.Store, c recorder.Config, session string) (recorder.Config, bool) {
	r := recorder.SessionRemoteAtStop(s, session)
	if r == nil {
		return c, false
	}
	c.ClaimsRemote, c.ClaimsRemoteConsent, c.ClaimsRemoteOnly = r.Mode, r.Consent, r.Only
	return c, true
}

// onlyKindNames are the words `--only` takes, and the kind each names (witnesson's kinds, as the notes hold them).
var onlyKindNames = []struct{ word, kind string }{
	{"release", string(witnesson.KindRelease)},
	{"pull-request", string(witnesson.KindPR)},
	{"deploy", string(witnesson.KindDeploy)},
	{"document", string(witnesson.KindDoc)},
}

// parseOnly reads `--only release,pull-request,deploy,document` (any of them, comma-separated) into the kinds, in the
// table's order, each once.
func parseOnly(v string) ([]string, error) {
	want := map[string]bool{}
	for _, w := range strings.Split(v, ",") {
		w = strings.ToLower(strings.TrimSpace(w))
		ok := false
		for _, k := range onlyKindNames {
			if w == k.word {
				want[k.kind], ok = true, true
			}
		}
		if !ok {
			return nil, fmt.Errorf("--only takes release, pull-request, deploy and document, comma-separated (not %q)", w)
		}
	}
	var out []string
	for _, k := range onlyKindNames {
		if want[k.kind] {
			out = append(out, k.kind)
		}
	}
	return out, nil
}

// onlyKinds is the kinds checked in releases mode: the setting's list, or all four.
func onlyKinds(c recorder.Config) []string {
	if len(c.ClaimsRemoteOnly) > 0 {
		return c.ClaimsRemoteOnly
	}
	var all []string
	for _, k := range onlyKindNames {
		all = append(all, k.kind)
	}
	return all
}

// kindsText is "document", "release and document", "release, pull request, deploy and document".
func kindsText(kinds []string) string {
	switch len(kinds) {
	case 0:
		return ""
	case 1:
		return kinds[0]
	}
	return strings.Join(kinds[:len(kinds)-1], ", ") + " and " + kinds[len(kinds)-1]
}

// onlyNotes keeps the notes of the kinds the setting checks. Every kind counts unless the mode is releases with a list.
func onlyNotes(c recorder.Config, notes []recorder.Note) []recorder.Note {
	if remoteMode(c) != remoteModeReleases || len(c.ClaimsRemoteOnly) == 0 {
		return notes
	}
	keep := map[string]bool{}
	for _, k := range c.ClaimsRemoteOnly {
		keep[k] = true
	}
	var out []recorder.Note
	for _, n := range notes {
		if keep[n.Kind] {
			out = append(out, n)
		}
	}
	return out
}

// blockCounts are the block's rows (with an id), how many were sent to the witness, and how many it answered.
func blockCounts(a turnAudit) (rows, sent, answered int) {
	for _, l := range a.Lines {
		if l.Source != "block" || l.ID == "" {
			continue
		}
		rows++
		if l.Remote != nil {
			sent++
			if l.Remote.answered() {
				answered++
			}
		}
	}
	return rows, sent, answered
}

// witnessTurnLines is the witness's word at a turn end: the line under the claims ("" when B9's own lines say it) and
// the words the saved turn audit keeps ("" when the turn end has no claims to check).
//   - A turn end whose block has no rows: B12's `not witnessed: no claims` for a turn that made one of the kinds the
//     setting checks, else nothing; the audit keeps no word.
//   - The witness answered a row: B12's `witnessed (…)` line for such a turn, else none (B9's lines say it); the audit
//     gets the counts.
//   - Otherwise: `claims not checked by witness (<why>)`, the same in the audit.
func witnessTurnLines(s recorder.Store, c recorder.Config, own bool, session string, a turnAudit) (line, rec string) {
	notes := onlyNotes(c, recorder.WitnessTurnNotes(s, session, nil))
	rows, sent, answered := blockCounts(a)
	if rows == 0 {
		if len(notes) > 0 {
			return witnessNoClaims, ""
		}
		return "", ""
	}
	if answered > 0 {
		rec = checkedRecord(a)
		if len(notes) > 0 {
			return witnessedLine(notes[0].Kind, notes[0].Prefix, a), rec
		}
		return "", rec
	}
	l := notCheckedLead + " (" + notCheckedWhy(s, c, own, notes, sent, a) + ")"
	return l, l
}

// notCheckedWhy is why a turn end's claims were not checked, in the order a reader can act on it.
func notCheckedWhy(s recorder.Store, c recorder.Config, own bool, notes []recorder.Note, sent int, a turnAudit) string {
	if sent > 0 { // sent, and nothing answered: the witness's error, as B12 says it
		for _, l := range a.Lines {
			if l.Source == "block" && l.ID != "" && l.Remote != nil && l.Remote.Note != "" {
				return witnessWhy(l.Remote.Note)
			}
		}
		return witnessWhy("")
	}
	mode := remoteMode(c)
	switch {
	case mode == "" && own:
		return whyOffSession
	case mode == "":
		return whyOff
	}
	if _, ok := witnessKeyAndConsent(s, c); !ok {
		return whyNoKey
	}
	if mode == remoteModeReleases && len(notes) == 0 {
		return "only " + kindsText(onlyKinds(c)) + " turns are checked"
	}
	return "nothing was sent"
}

// checkedRecord is the audit's words when the witness answered: checked=<n> and the counts and credits.
func checkedRecord(a turnAudit) string {
	var counts witnessline.Counts
	credits := 0
	for _, l := range a.Lines {
		r := l.Remote
		if l.Source != "block" || l.ID == "" || r == nil {
			continue
		}
		credits += r.Credits
		if r.answered() {
			counts.Add(r.Method, r.Outcome)
		}
	}
	return counts.Word(credits)
}

// witnessWord is one turn end's word on the witness, from the saved turn audit, as witnessline.Saved says it.
type witnessWord struct {
	TS      time.Time `json:"ts"`
	Seq     int64     `json:"sequence"`
	Witness string    `json:"witness"`
}

// witnessWords are a session's words on the witness by the turn end's sequence number, oldest first, for `onedroid
// show`. They come from audits/<session>.jsonl: they are not entries of the session's record and have no number there.
func witnessWords(s recorder.Store, session string) map[int64][]witnessWord {
	f, err := os.Open(auditFile(s, session, ".jsonl"))
	if err != nil {
		return nil // no turn end with claims yet
	}
	defer f.Close()
	out := map[int64][]witnessWord{}
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 1<<20), 8<<20)
	for sc.Scan() {
		var w witnessWord
		var a struct {
			Claims []struct {
				Remote witnessline.Answer `json:"remote"`
			} `json:"claims"`
		}
		if json.Unmarshal(sc.Bytes(), &w) == nil && w.Witness != "" {
			var answers []witnessline.Answer
			if json.Unmarshal(sc.Bytes(), &a) == nil {
				for _, c := range a.Claims {
					answers = append(answers, c.Remote)
				}
			}
			w.Witness = witnessline.Saved(w.Witness, answers)
			out[w.Seq] = append(out[w.Seq], w)
		}
	}
	return out
}
