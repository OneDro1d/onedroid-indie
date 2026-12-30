// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"encoding/base64"
	"encoding/json"
	"os"
	"strings"
	"testing"
)

// Since 27 Nov 2026 judge.supports answers through a decision model: no quotes, and a run that is judged-silent says why
// in judgment.runs[].note (claim_witness/methods/judge_supports.py at witness 5634748): "reliance-only" when the only
// support was evidence that vouches for itself or asks to be relied on, "below-confidence" when the model's confidence
// was under 0.8. With the quotes gone, that note is the only thing that tells the agent what to change, so Indie shows it.
func rcSilent(statement string, notes ...string) rcReply {
	stmt := map[string]any{
		"_type":         "https://in-toto.io/Statement/v1",
		"subject":       []any{map[string]any{"name": "claim", "digest": map[string]any{"sha256": strings.Repeat("a", 64)}}},
		"predicateType": "https://onedroid.ai/witness/claim/v1",
		"predicate": map[string]any{"visibility": "private", "outcome": "CANNOT_WITNESS", "finding": "judged-silent",
			"reason": "judged-silent", "method": map[string]any{"id": "judge.supports", "version": "1.1.0"}},
	}
	payload, _ := json.Marshal(stmt)
	runs := []any{}
	for _, n := range notes {
		runs = append(runs, map[string]any{"model": "nace-ai/drex-max", "finding": "judged-silent", "quotes": []any{}, "note": n,
			"rejected": 0, "choice": "supports", "confidence_bp": 5000})
	}
	body := map[string]any{"statement": statement, "finding": "judged-silent", "reason": "judged-silent",
		"judgment": map[string]any{"runs": runs}}
	ans := map[string]any{
		"record_id": sha(statement),
		"envelope": map[string]any{"payloadType": "application/vnd.in-toto+json", "payload": base64.StdEncoding.EncodeToString(payload),
			"signatures": []any{map[string]any{"keyid": "k1", "sig": "c2ln"}}},
		"seal":       map[string]any{"state": "pending"},
		"price":      map[string]any{"credits": 11},
		"disclosure": map[string]any{"salt": "c2FsdA", "body": body},
	}
	text, _ := json.Marshal(ans)
	return rcReply{Result: map[string]any{"content": []any{map[string]any{"type": "text", "text": string(text)}}, "structuredContent": ans}}
}

const (
	whyRelianceRow = `{"id":"C-003","text":"it vouches for itself","kind":"rule","evidence":[{"file":"reverse.go","line":1}]}`
	whyLowConfRow  = `{"id":"C-004","text":"it is unsure","kind":"rule","evidence":[{"file":"reverse.go","line":1}]}`
	whyPlainRow    = `{"id":"C-005","text":"it is plain silent","kind":"rule","evidence":[{"file":"reverse.go","line":1}]}`
)

func whyFake() *rcFake {
	return &rcFake{reply: func(c rcCall) rcReply {
		switch c.Statement {
		case "it vouches for itself":
			return rcSilent(c.Statement, "reliance-only")
		case "it is unsure":
			return rcSilent(c.Statement, "below-confidence")
		case "it is plain silent":
			return rcSilent(c.Statement, "ok")
		}
		return rcSupported(c)
	}}
}

func whyLine(t *testing.T, text, id string) string {
	t.Helper()
	for _, l := range strings.Split(text, "\n") {
		if strings.Contains(l, " "+id+" ") {
			return l
		}
	}
	t.Fatalf("no line for %s in:\n%s", id, text)
	return ""
}

func TestRemoteShowSaysWhyTheWitnessWasSilent(t *testing.T) {
	f := whyFake()
	dir, tp, _ := rcStart(t, f, nil, "show")
	a := stopWith(t, dir, tp, block(whyRelianceRow, whyLowConfRow, whyPlainRow))
	m := a["systemMessage"]
	if m == "" {
		t.Fatalf("show: no message, got %v", a)
	}
	// the witness line follows the row line: look at the text after each row id
	after := func(id string) string {
		i := strings.Index(m, " "+id+" ")
		if i < 0 {
			t.Fatalf("no %s in:\n%s", id, m)
		}
		rest := m[i:]
		if j := strings.Index(rest[1:], " C-00"); j >= 0 {
			rest = rest[:j+1]
		}
		return rest
	}
	if s := after("C-003"); !strings.Contains(s, "witness: CANNOT WITNESS (judged-silent, the evidence vouches for itself)") {
		t.Errorf("reliance-only row:\n%s", s)
	}
	if s := after("C-004"); !strings.Contains(s, "witness: CANNOT WITNESS (judged-silent, the model was not sure enough)") {
		t.Errorf("below-confidence row:\n%s", s)
	}
	if s := after("C-005"); !strings.Contains(s, "witness: CANNOT WITNESS (judged-silent)") {
		t.Errorf("an ok note adds nothing:\n%s", s)
	}
	if au := rcAudits(t); !strings.Contains(au, `"why":"reliance-only"`) || !strings.Contains(au, `"why":"below-confidence"`) {
		t.Errorf("audits file does not keep why:\n%s", au)
	}
}

func TestRemoteFixSaysWhyTheWitnessWasSilent(t *testing.T) {
	f := whyFake()
	dir, tp, _ := rcStart(t, f, nil, "fix")
	a := stopWith(t, dir, tp, block(whyRelianceRow, whyLowConfRow, whyPlainRow))
	r := a["reason"]
	if a["decision"] != "block" {
		t.Fatalf("want a send-back, got %v", a)
	}
	rel, low, plain := whyLine(t, r, "C-003"), whyLine(t, r, "C-004"), whyLine(t, r, "C-005")
	for _, want := range []string{"CANNOT WITNESS (judged-silent).",
		"Why: the evidence vouches for itself or asks to be relied on, which the witness does not count as showing the fact; " +
			"cite the file line or the command output that shows it.",
		"do not withdraw it for this"} {
		if !strings.Contains(rel, want) {
			t.Errorf("reliance-only line lacks %q:\n%s", want, rel)
		}
	}
	for _, want := range []string{"Why: the witness's model was not sure enough to decide (confidence under 0.8); " +
		"evidence that shows the fact more directly may settle it.", "do not withdraw it for this"} {
		if !strings.Contains(low, want) {
			t.Errorf("below-confidence line lacks %q:\n%s", want, low)
		}
	}
	if strings.Contains(plain, "Why:") {
		t.Errorf("an ok note adds a why:\n%s", plain)
	}
}

// A note on a run that did not decide the row says nothing about it: only a judged-silent answer gets a why, and only
// from the notes Indie knows. An unknown note is not shown (it is the witness's word, not text for the agent).
// The signed detail's reliance_requests comes first: a decision model that is sure the evidence is silent notes "ok"
// (seen live 27 Nov, testdata/replies-1127.json), so the count is the only sign that the evidence vouched for itself.
func TestRemoteWhyOnlyForAJudgedSilentAnswerAndAKnownNote(t *testing.T) {
	cases := []struct {
		finding  string
		reliance int
		notes    []string
		want     string
	}{
		{"judged-silent", 0, []string{"reliance-only"}, "reliance-only"},
		{"judged-silent", 0, []string{"ok", "below-confidence"}, "below-confidence"},
		{"judged-silent", 0, []string{"reliance-only", "below-confidence"}, "reliance-only"},
		{"judged-silent", 0, []string{"something-new"}, ""},
		{"judged-silent", 0, []string{"ok"}, ""},
		{"judged-silent", 2, []string{"ok"}, "reliance-only"},
		{"judged-silent", 1, []string{"below-confidence"}, "reliance-only"},
		{"judged-silent", 3, nil, "reliance-only"},
		{"judged-supports", 2, []string{"below-confidence", "ok"}, ""},
		{"judged-contradicted", 2, []string{"ok"}, ""},
		{"", 0, nil, ""},
	}
	for _, c := range cases {
		runs := []any{}
		for _, n := range c.notes {
			runs = append(runs, map[string]any{"note": n})
		}
		j, _ := json.Marshal(map[string]any{"runs": runs})
		if got := remoteWhy(c.finding, c.reliance, j); got != c.want {
			t.Errorf("%s %d %v: why %q, want %q", c.finding, c.reliance, c.notes, got, c.want)
		}
	}
	if got := remoteWhy("judged-silent", 0, []byte("not json")); got != "" {
		t.Errorf("bad judgment: why %q", got)
	}
}

// The real self-vouching answer from the dev witness (27 Nov, decision model: run note "ok", reliance_requests 2), served by
// the fake witness: fix mode sends the claim back with the why, show mode prints it on the row.
func TestRemoteRealSelfVouchingAnswerSaysWhy(t *testing.T) {
	b, err := os.ReadFile("../claimcheck/testdata/replies-1127.json")
	if err != nil {
		t.Fatal(err)
	}
	var all map[string]json.RawMessage
	if err := json.Unmarshal(b, &all); err != nil {
		t.Fatal(err)
	}
	var entry struct {
		Result map[string]any `json:"result"`
	}
	if err := json.Unmarshal(all["judge_decision_self_vouching"], &entry); err != nil {
		t.Fatal(err)
	}
	real := entry.Result
	if real == nil {
		t.Fatal("no judge_decision_self_vouching in replies-1127.json")
	}
	for _, mode := range []string{"fix", "show"} {
		f := &rcFake{reply: func(c rcCall) rcReply {
			if c.Statement == "it vouches for itself" {
				return rcReply{Result: real}
			}
			return rcSupported(c)
		}}
		dir, tp, _ := rcStart(t, f, nil, mode)
		a := stopWith(t, dir, tp, block(whyRelianceRow))
		switch mode {
		case "fix":
			l := whyLine(t, a["reason"], "C-003")
			for _, want := range []string{"CANNOT WITNESS (judged-silent).", "Why: the evidence vouches for itself or asks to be relied on",
				"do not withdraw it for this"} {
				if !strings.Contains(l, want) {
					t.Errorf("fix: line lacks %q:\n%s", want, l)
				}
			}
		case "show":
			if m := a["systemMessage"]; !strings.Contains(m, "witness: CANNOT WITNESS (judged-silent, the evidence vouches for itself)") {
				t.Errorf("show: message lacks the why:\n%s", m)
			}
		}
	}
}
