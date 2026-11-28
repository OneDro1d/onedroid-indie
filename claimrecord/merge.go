// SPDX-License-Identifier: Apache-2.0

package claimrecord

import (
	"bytes"
	"encoding/json"
	"errors"
	"math"
	"sort"
	"strings"
)

// The merge and the score are claims-standard check.py's merge_rows and evidence_score, line for line,
// so that check.py's K8 and K12 recompute what the bundle wrote. Rows are kept as raw JSON values: the
// auditor's row is the agent's block line as written, and the witness's values are copied as they are.

// mergeOrder is check.py MERGE_ORDER: the order of keys in a merged claims.jsonl row.
var mergeOrder = []string{"id", "text", "location", "kind", "checkable", "verdict", "confidence", "proofs", "counter", "located",
	"consulted", "searched", "note", "history", "graded_by", "graded_at", "witness", "evidence_missing", "carried_from", "on_request",
	"other_pass_note", "lister", "audited_by", "audited_at"}

// row is one JSON object with its values raw.
type row map[string]json.RawMessage

var null = json.RawMessage("null")

func (r row) str(k string) string {
	var s string
	if v, ok := r[k]; ok {
		json.Unmarshal(v, &s)
	}
	return s
}

// parseRows reads JSON lines into rows (check.py load_jsonl: blank lines skipped).
func parseRows(raw []byte) ([]row, error) {
	var out []row
	for _, l := range strings.Split(string(raw), "\n") {
		l = strings.TrimRight(l, "\r")
		if strings.TrimSpace(l) == "" {
			continue
		}
		var r row
		d := json.NewDecoder(strings.NewReader(l))
		d.UseNumber()
		if err := d.Decode(&r); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, nil
}

// witnessRows is a witness file without its header (check.py load_witness).
func witnessRows(raw []byte) ([]row, error) {
	rows, err := parseRows(raw)
	if err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return nil, errors.New("empty witness file")
	}
	if _, ok := rows[0]["witness"]; !ok {
		return nil, errors.New("the first line is not a witness header")
	}
	return rows[1:], nil
}

func get(r row, k string) json.RawMessage {
	if v, ok := r[k]; ok {
		return v
	}
	return null
}

// truthy is Python's truth value of a JSON value.
func truthy(v json.RawMessage) bool {
	switch strings.TrimSpace(string(v)) {
	case "", "null", "false", "0", `""`, "[]", "{}":
		return false
	}
	return true
}

// merge is check.py merge_rows: the auditor's rows with one witness's decisions.
func merge(audit, wrows []row, name string) []row {
	byID := map[string]row{}
	for _, w := range wrows {
		if w.str("verdict") != "MISSING CLAIM" {
			byID[w.str("id")] = w
		}
	}
	nameJSON, _ := json.Marshal(name)
	var out []row
	for _, a := range audit {
		r := row{}
		for k, v := range a {
			r[k] = v
		}
		w, ok := byID[a.str("id")]
		if !ok {
			for _, k := range []string{"verdict", "confidence", "graded_by", "graded_at"} {
				r[k] = null
			}
		} else {
			r["verdict"], r["confidence"], r["note"], r["history"] = get(w, "verdict"), get(w, "confidence"), get(w, "note"), get(w, "history")
			r["graded_by"] = json.RawMessage(`"grader"`)
			if v, ok := w["graded_by"]; ok {
				r["graded_by"] = v
			}
			r["graded_at"] = get(w, "graded_at")
			if truthy(w["evidence_missing"]) {
				r["evidence_missing"] = w["evidence_missing"]
			}
		}
		r["witness"] = nameJSON
		out = append(out, r)
	}
	return out
}

// marshalRow writes a row with its keys in mergeOrder, then the rest sorted.
func marshalRow(r row) []byte {
	var b bytes.Buffer
	b.WriteByte('{')
	first := true
	put := func(k string) {
		if !first {
			b.WriteString(", ")
		}
		first = false
		kj, _ := json.Marshal(k)
		b.Write(kj)
		b.WriteString(": ")
		var c bytes.Buffer
		if json.Compact(&c, r[k]) == nil {
			b.Write(c.Bytes())
		} else {
			b.Write(r[k])
		}
	}
	done := map[string]bool{}
	for _, k := range mergeOrder {
		if _, ok := r[k]; ok {
			put(k)
			done[k] = true
		}
	}
	var rest []string
	for k := range r {
		if !done[k] {
			rest = append(rest, k)
		}
	}
	sort.Strings(rest)
	for _, k := range rest {
		put(k)
	}
	b.WriteByte('}')
	return b.Bytes()
}

func dumpRows(rows []row) []byte {
	var b bytes.Buffer
	for _, r := range rows {
		b.Write(marshalRow(r))
		b.WriteByte('\n')
	}
	return b.Bytes()
}

// Score is evidence-score/1 as check.py evidence_score returns it.
type Score struct {
	Claims           int     `json:"claims"`
	Checkable        int     `json:"checkable"`
	Evidenced        int     `json:"evidenced"`
	OnRequest        int     `json:"on_request"`
	NoEvidence       int     `json:"no_evidence"`
	Contradicted     int     `json:"contradicted"`
	ContradictedHigh int     `json:"contradicted_high"`
	Withdrawn        int     `json:"withdrawn"`
	AuthorRead       int     `json:"author_read"`
	CoveragePct      *int    `json:"coverage_pct"`
	ContradictionPct *int    `json:"contradiction_pct"`
	Band             *string `json:"band"`
}

// score is check.py evidence_score: over the checkable, non-withdrawn, non-promise rows, coverage =
// evidenced + on request, contradiction = contradicted, both rounded half to even; band by thresholds,
// capped at C by a high-confidence contradiction and at D by contradiction above 5%.
func score(rows []row) Score {
	var s Score
	s.Claims = len(rows)
	for _, r := range rows {
		v := r.str("verdict")
		if v == "WITHDRAWN" {
			s.Withdrawn++
		}
		if r.str("graded_by") == "author" {
			s.AuthorRead++
		}
		checkable := true
		if c, ok := r["checkable"]; ok {
			json.Unmarshal(c, &checkable)
		}
		if v == "WITHDRAWN" || !checkable || r.str("kind") == "promise" {
			continue
		}
		s.Checkable++
		switch v {
		case "EVIDENCED":
			s.Evidenced++
		case "EVIDENCE AVAILABLE ON REQUEST":
			s.OnRequest++
		case "NO EVIDENCE PUBLISHED":
			s.NoEvidence++
		case "CONTRADICTED":
			s.Contradicted++
			if r.str("confidence") == "high" {
				s.ContradictedHigh++
			}
		}
	}
	if s.Checkable == 0 {
		return s
	}
	cov := int(math.RoundToEven(100 * float64(s.Evidenced+s.OnRequest) / float64(s.Checkable)))
	con := int(math.RoundToEven(100 * float64(s.Contradicted) / float64(s.Checkable)))
	band := "E"
	for _, t := range []struct {
		lo int
		b  string
	}{{90, "A"}, {75, "B"}, {50, "C"}, {25, "D"}} {
		if cov >= t.lo {
			band = t.b
			break
		}
	}
	if s.ContradictedHigh > 0 && (band == "A" || band == "B") {
		band = "C"
	}
	if con > 5 && (band == "A" || band == "B" || band == "C") {
		band = "D"
	}
	s.CoveragePct, s.ContradictionPct, s.Band = &cov, &con, &band
	return s
}
