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

// whyNotSent is why the claim is not judged, "" when it is. The verdict word is the outer guard: a claim with any verdict but
// EVIDENCED and CONTRADICTED has a reason whatever to_judge says.
func (v auditVerdictRow) whyNotSent() string {
	switch {
	case v.Withdrawn:
		return "the claim is withdrawn"
	case v.Verdict == "EVIDENCED" || v.Verdict == "CONTRADICTED":
		if v.toJudge() {
			return ""
		}
		return v.whyNotJudged()
	case v.Verdict == "":
		return "the claim has no verdict"
	case v.Verdict == "NO EVIDENCE PUBLISHED":
		return "no evidence published, so there is nothing to judge (its only evidence would be its own sentence)"
	}
	return "its verdict is " + v.Verdict + ", so there is nothing to judge"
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
