// SPDX-License-Identifier: Apache-2.0

package claimcheck

import (
	"encoding/json"
	"os"
	"testing"
)

// testdata/replies-1127.json holds two real claim_check answers from the dev witness after judge.supports moved to a decision
// model (nace-ai/drex-max, method 1.1.0, 10:50Z 27 Nov 2026): no quotes, a top-level "anchoring" key, and the signed
// detail's reliance_requests. In the self-vouching answer the run's note is "ok": a decision model that is sure the
// evidence is silent says nothing more, and only reliance_requests tells why.
func replies1127(t *testing.T) map[string]json.RawMessage {
	t.Helper()
	b, err := os.ReadFile("testdata/replies-1127.json")
	if err != nil {
		t.Fatal(err)
	}
	var all map[string]json.RawMessage
	if err := json.Unmarshal(b, &all); err != nil {
		t.Fatal(err)
	}
	out := map[string]json.RawMessage{}
	for k, v := range all {
		if k == "source" {
			continue
		}
		var it struct {
			Result json.RawMessage `json:"result"`
		}
		if err := json.Unmarshal(v, &it); err != nil {
			t.Fatal(err)
		}
		out[k] = it.Result
	}
	return out
}

func TestReplayedDecisionModelAnswers(t *testing.T) {
	r := replies1127(t)
	cases := []struct {
		name, outcome, finding string
		reliance               int
	}{
		{"judge_decision_not_supported", NotSupported, "judged-contradicted", 0},
		{"judge_decision_self_vouching", CannotWitness, "judged-silent", 2},
	}
	for _, c := range cases {
		res, err := readResult(r[c.name])
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		if res.Outcome != c.outcome || res.Finding != c.finding || res.Reason != c.finding || res.RecordID == "" || res.Credits != 11 {
			t.Errorf("%s: outcome %q finding %q reason %q record %q credits %d", c.name, res.Outcome, res.Finding, res.Reason,
				res.RecordID, res.Credits)
		}
		if res.RelianceRequests != c.reliance {
			t.Errorf("%s: reliance requests %d, want %d", c.name, res.RelianceRequests, c.reliance)
		}
		var j struct {
			Runs []struct {
				Note   string `json:"note"`
				Quotes []any  `json:"quotes"`
			} `json:"runs"`
		}
		if err := json.Unmarshal(res.Judgment, &j); err != nil || len(j.Runs) != 1 || j.Runs[0].Note != "ok" || len(j.Runs[0].Quotes) != 0 {
			t.Errorf("%s: judgment runs %+v (%v), want one run, note ok, no quotes", c.name, j.Runs, err)
		}
	}
}
