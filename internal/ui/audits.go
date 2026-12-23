// SPDX-License-Identifier: Apache-2.0

package ui

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/OneDro1d/onedroid-indie/internal/recorder"
	"github.com/OneDro1d/onedroid-indie/internal/witnessline"
)

// The turn audits the Stop hook writes (cli/audit.go): one line per turn end in audits/<session>.jsonl, each claim
// with its mark (🟢 proven, 🔴 disproven, 🟠 unproven, ⚪ not checkable).

type auditClaim struct {
	Mark   string       `json:"mark"`
	ID     string       `json:"id"`
	Text   string       `json:"text"`
	Why    string       `json:"why"`
	Remote *auditRemote `json:"remote"`
	// Witness is the claim witness's answer as a line ("witness: SUPPORTED (judged-supports)"), "" when there is none.
	Witness    string `json:"-"`
	WitnessBad bool   `json:"-"` // the witness did not support the claim
}

// auditRemote is the OneDroid claim witness's answer for a claim (cli/remotecheck.go).
type auditRemote struct {
	Outcome string `json:"outcome"`
	Finding string `json:"finding"`
	Reason  string `json:"reason"`
	Cached  bool   `json:"cached"`
	Note    string `json:"note"`

	// a tests.pass answer (cli/remotecheck.go): its method and the first names of the failing tests
	Method      string   `json:"method"`
	Quote       string   `json:"quote"` // what a quote.in-source answer looked for
	Failing     []string `json:"failing"`
	FailingMore int      `json:"failing_more"`
}

// line is the same text `onedroid claims` shows at a turn end.
func (r auditRemote) line() string {
	if r.Outcome == "" {
		return "witness: " + r.Note
	}
	quote := r.Quote
	if quote != "" {
		quote = `"` + quote + `"`
	}
	var parts []string
	found := witnessline.Found(r.Method, r.Outcome, r.Finding, quote)
	if d := r.Finding; d != "" && found == "" {
		parts = append(parts, d)
	} else if r.Reason != "" && found == "" {
		parts = append(parts, r.Reason)
	}
	if r.Method != "" {
		parts = append(parts, r.Method)
	}
	if len(r.Failing) > 0 {
		names := make([]string, len(r.Failing))
		for i, f := range r.Failing {
			if rs := []rune(f); len(rs) > 40 {
				f = string(rs[:39]) + "…"
			}
			names[i] = f
		}
		s := "failing: " + strings.Join(names, ", ")
		if r.FailingMore > 0 {
			s += " and " + strconv.Itoa(r.FailingMore) + " more"
		}
		parts = append(parts, s)
	}
	if r.Cached {
		parts = append(parts, "cached")
	}
	if r.Note != "" {
		parts = append(parts, r.Note)
	}
	s := "witness: " + strings.ReplaceAll(r.Outcome, "_", " ")
	if found != "" {
		s = "witness: " + found
	}
	if len(parts) > 0 {
		s += " (" + strings.Join(parts, ", ") + ")"
	}
	return s
}

type auditTurn struct {
	Seq     int64        `json:"sequence"`
	TS      time.Time    `json:"ts"`
	Claims  []auditClaim `json:"claims"`
	Witness string       `json:"witness"` // B14: the turn end's word on the claim witness
}

// auditTurnView is one turn's audit as the session page shows it.
type auditTurnView struct {
	Seq   int64
	When  string
	Tally string
	Lines []auditClaim
	Bad   bool // a red or orange claim is left
	// Witness (B14): "claims not checked by witness (<why>)", or the witness's counts; NotChecked for the former.
	Witness    string
	NotChecked bool
}

// witnessView is the turn's witness word as the page says it (witnessline.Saved), and whether it is the not-checked line.
func witnessView(w string, claims []auditClaim) (string, bool) {
	if w == "" || strings.HasPrefix(w, "claims not checked by witness") {
		return w, w != ""
	}
	var answers []witnessline.Answer
	for _, c := range claims {
		if c.Remote != nil {
			answers = append(answers, witnessline.Answer{Method: c.Remote.Method, Outcome: c.Remote.Outcome})
		}
	}
	return witnessline.Saved(w, answers), false
}

// RefreshSeconds is how often a page reloads itself (0: never).
var RefreshSeconds = 15

func auditsPath(dir, session string) string { return recorder.AuditFile(dir, session, ".jsonl") }

// readAudits returns a session's turn audits, newest first (at most max).
func readAudits(dir, session string, max int, hide func(string) string) []auditTurnView {
	f, err := os.Open(auditsPath(dir, session))
	if err != nil {
		return nil
	}
	defer f.Close()
	var out []auditTurnView
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 1<<20), 8<<20)
	for sc.Scan() {
		var t auditTurn
		if json.Unmarshal(sc.Bytes(), &t) != nil {
			continue
		}
		v := auditTurnView{Seq: t.Seq, When: t.TS.Local().Format("2006-01-02 15:04:05")}
		for _, c := range t.Claims {
			c.Text, c.Why = hide(c.Text), hide(c.Why)
			if c.Mark == "🔴" || c.Mark == "🟠" {
				v.Bad = true
			}
			if c.Remote != nil {
				c.Witness = hide(c.Remote.line())
				if c.Remote.Outcome == "NOT_SUPPORTED" {
					c.WitnessBad, v.Bad = true, true
				}
			}
			v.Lines = append(v.Lines, c)
		}
		v.Tally = tally(t.Claims)
		v.Witness, v.NotChecked = witnessView(hide(t.Witness), t.Claims)
		out = append(out, v)
	}
	for i, j := 0, len(out)-1; i < j; i, j = i+1, j-1 {
		out[i], out[j] = out[j], out[i]
	}
	if len(out) > max {
		out = out[:max]
	}
	return out
}

// tally is "1 🔴 3 🟢", worst first.
func tally(cs []auditClaim) string {
	var parts []string
	for _, m := range []string{"🔴", "🟠", "🟢", "⚪"} {
		n := 0
		for _, c := range cs {
			if c.Mark == m {
				n++
			}
		}
		if n > 0 {
			parts = append(parts, fmt.Sprintf("%d %s", n, m))
		}
	}
	return strings.Join(parts, " ")
}
