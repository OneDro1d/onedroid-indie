// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"bytes"
	"encoding/json"
)

// Which claims go to the witness's judge. The toolkit decides (verdict.py's to_judge) and the kit only ever narrows it: the
// verdict word is the outer guard (auditWitness sends EVIDENCED and CONTRADICTED only), so a wrong true in the file cannot
// send a claim with no published evidence. The claim's words are still looked for (quote.in-source) whatever it says.

// auditVerdictRow is one row of RUN/verdicts.jsonl.
type auditVerdictRow struct {
	ID            string          `json:"id"`
	Verdict       string          `json:"verdict"`
	Withdrawn     bool            `json:"withdrawn"`
	Ruled         bool            `json:"ruled"`
	LowConfidence bool            `json:"low_confidence"`
	Partial       bool            `json:"partial"`
	ToJudge       json.RawMessage `json:"to_judge"` // absent: a run made before the toolkit wrote it
}

// toJudge: a row without to_judge is sent as it always was. Anything written there but true (null, a string, a number) is
// not a yes, so it is not sent.
func (v auditVerdictRow) toJudge() bool {
	return v.ToJudge == nil || string(bytes.TrimSpace(v.ToJudge)) == "true"
}

func (v auditVerdictRow) lowContradiction() bool {
	return v.Verdict == "CONTRADICTED" && v.LowConfidence && !v.Ruled
}

func (v auditVerdictRow) partlyProven() bool {
	return v.Verdict == "EVIDENCED" && v.Partial && !v.Ruled
}

// whyNotJudged is the reason on the line of a claim whose to_judge is not true.
func (v auditVerdictRow) whyNotJudged() string {
	switch {
	case v.lowContradiction():
		return "a low-confidence contradiction that no person has ruled on is not for the witness's judge"
	case v.partlyProven():
		return "a partly proven claim that no person has ruled on is not for the witness's judge"
	}
	return "verdicts.jsonl does not say it is for the witness's judge"
}

// label is the verdict as the report prints it: a verdict nobody stands behind in full never reads as a plain one.
func (v auditVerdictRow) label() string {
	switch {
	case v.Withdrawn:
		return v.Verdict + " (withdrawn)"
	case v.lowContradiction():
		return v.Verdict + " (low confidence)"
	case v.partlyProven():
		return v.Verdict + " (partly proven)"
	}
	return v.Verdict
}

// notJudged plans the judge.supports line of a claim that is not sent. An answer from an earlier run of the witness step
// stays as it is, whether or not its record was kept or copied here: the record exists, and nothing is sent to make it again.
func (a *witnessSession) notJudged(id, why string, earlier map[string]witnessLine) {
	l := witnessLine{ClaimID: id, Method: "judge.supports", Note: "not sent: " + why}
	if old, ok := earlier[l.key()]; ok && old.answered() {
		l = old
	}
	a.lines = append(a.lines, &l)
	a.byKey[l.key()] = &l
}

// carryLive keeps the answered page.live lines of an earlier run whose only claim is not judged any more: they are records
// the person paid for.
func (a *witnessSession) carryLive(earlier map[string]witnessLine, order []witnessLine) {
	for _, o := range order {
		old := earlier[o.key()]
		if old.Method != "page.live" || !old.answered() || a.byKey[old.key()] != nil {
			continue
		}
		a.lines = append(a.lines, &old)
		a.byKey[old.key()] = &old
	}
}
