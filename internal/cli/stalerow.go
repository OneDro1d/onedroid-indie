// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"encoding/json"
	"strings"

	"github.com/OneDro1d/onedroid-indie/internal/claims"
	"github.com/OneDro1d/onedroid-indie/internal/verdict"
)

// staleRow holds back a proven row that says the tests pass when the code changed after every test run it cites, or the
// transcript hides a later call that the signed record holds, or the run ran no test or only some
// (internal/verdict/stalepass.go). One cited run with nothing of this is enough to keep the row, and so is one after the
// change that the row itself names ("the tests passed after the repair of X"): then the reason tells of the later change.
func staleRow(l auditLine, row claims.Checked, v *verdict.Verdict, entries []recordEntry, upTo int64, dir string, outs map[string]verdict.CallOutput) auditLine {
	if l.Mark != markGreen || v == nil {
		return l
	}
	why, prove := "", ""
	for _, raw := range row.Evidence {
		var p pointer
		if json.Unmarshal(raw, &p) != nil || p.Command == "" {
			continue
		}
		id := citedRun(p, entries, upTo, dir, outs)
		if !verdictRan(v, id) {
			continue
		}
		pass := row.ExpectValue() == "pass"
		if why = v.NoFullRun(id, row.Text, pass); why != "" {
			prove = "run the tests the claim is about, all of them, then " + citeAgain
			continue
		}
		stale := v.StaleRun(id, row.Text, pass)
		if stale == "" {
			return l
		}
		if v.PassedAfterNamedChange(id, row.Text) {
			l.Why += "; later " + stale
			return l
		}
		why = "the tests passed (" + id + "), but " + stale
		prove = "run `" + p.Command + "` again, then " + citeAgain + "; or say in the claim that the tests passed before that change"
	}
	if why != "" {
		l.Mark, l.Why, l.Prove = markOrange, why, prove
		l.onlyShown = verdict.Claim{Text: row.Text}.SaysChangedAfter()
	}
	return l
}

// citedRun is the id of the call a command pointer cites: the newest that ran the command and printed what the hash is of.
func citedRun(p pointer, entries []recordEntry, upTo int64, dir string, outs map[string]verdict.CallOutput) string {
	rs := matchRuns(entries, outs, p.Command, dir, upTo)
	for i := len(rs.runs) - 1; i >= 0; i-- {
		if r := rs.runs[i]; !r.refused && r.unbacked == "" && r.haveOut && hashIn(strings.ToLower(p.Hash), r.out) {
			return r.en.ToolUseID
		}
	}
	return ""
}

// verdictRan says whether the verdict lists the call as a test run.
func verdictRan(v *verdict.Verdict, id string) bool {
	for _, t := range v.Tests {
		if id != "" && t.ToolUseID == id {
			return true
		}
	}
	return false
}
