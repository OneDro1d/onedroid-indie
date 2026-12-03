// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"
	"strings"
)

// The second question (D104 A): after the witness, the toolkit's breaker (askback draw / accept, agents/breaker.md) asks
// another agent, on another model, of every yes of the witness's judge and every can't-tell: "list the facts in this
// claim and find one the evidence does not show". Its answers are RUN/askback/breaker.jsonl, one per witness record. The
// report shows them: a yes whose breaker names a fact the evidence does not show is red, and a can't-tell shows what is
// missing.

// breakerRow is one line of RUN/askback/breaker.jsonl.
type breakerRow struct {
	ID       string   `json:"id"`
	Question string   `json:"question"` // yes | missing
	RecordID string   `json:"record_id"`
	Facts    []string `json:"facts"`
	NotShown *string  `json:"not_shown"`
	Note     string   `json:"note"`
	At       string   `json:"at"`
	Model    string   `json:"model"` // the model that answered; "" in a row written before rows named it
}

// who is the second agent as the report names it: its model, when the row records one.
func (b breakerRow) who() string {
	if b.Model == "" {
		return "a second agent on another model"
	}
	return "a second agent on another model (" + b.Model + ")"
}

// loadBreaker reads RUN/askback/breaker.jsonl by claim, in file order; a run without one has none.
func loadBreaker(runDir string) (map[string][]breakerRow, error) {
	rows, err := readJSONL[breakerRow](filepath.Join(runDir, "askback", "breaker.jsonl"))
	if errors.Is(err, fs.ErrNotExist) {
		return map[string][]breakerRow{}, nil
	}
	if err != nil {
		return nil, err
	}
	out := map[string][]breakerRow{}
	for _, r := range rows {
		out[r.ID] = append(out[r.ID], r)
	}
	return out, nil
}

// currentJudge is the claim's judge.supports line that is not an earlier answer, if it has one; of two, the later in the
// file, the newest answer, as the register takes it (toolkit register.shown_ids, askback.questions).
func currentJudge(lines []witnessLine, id string) (witnessLine, bool) {
	var cur witnessLine
	found := false
	for _, l := range lines {
		if l.ClaimID == id && l.Method == "judge.supports" && l.Superseded == "" && l.answered() {
			cur, found = l, true
		}
	}
	return cur, found
}

// breakerNow is the breaker's answer to the claim's current witness record, if it has one; of two (askback accept appends),
// the later, as the register takes it.
func (d *reportData) breakerNow(id string) (breakerRow, bool) {
	l, ok := currentJudge(d.lines, id)
	if !ok {
		return breakerRow{}, false
	}
	var cur breakerRow
	found := false
	for _, r := range d.breaker[id] {
		if r.RecordID == l.RecordID {
			cur, found = r, true
		}
	}
	return cur, found
}

// red says whether the claim is red: the witness said yes and the breaker found a fact the evidence does not show.
func (b breakerRow) red() bool { return b.Question == "yes" && b.NotShown != nil }

// breakerLine is what the report says of one breaker answer.
func (b breakerRow) line() string {
	switch {
	case b.red():
		return fmt.Sprintf("RED: the witness said yes, and %s found a part the evidence does not show: %q. %s", b.who(), *b.NotShown, b.Note)
	case b.Question == "yes":
		return b.who() + " found every part of the claim shown by the evidence (" + strings.Join(b.Facts, "; ") + ")."
	case b.NotShown != nil:
		return fmt.Sprintf("the witness could not tell; what is missing, as %s names it: %q. %s", b.who(), *b.NotShown, b.Note)
	}
	return "the witness could not tell, and " + b.who() + " found every part shown: a person should look at it (" + strings.Join(b.Facts, "; ") + ")."
}

// breakerNodes is the second question's part of a claim: its answer to the current record first, then any to earlier ones.
func (d *reportData) breakerNodes(id string) []reportNode {
	rows := d.breaker[id]
	if len(rows) == 0 {
		return nil
	}
	now, ok := d.breakerNow(id)
	var items []string
	if ok {
		items = append(items, "second question: "+now.line())
	}
	for _, r := range rows {
		if !ok || r.RecordID != now.RecordID {
			items = append(items, "second question, to an earlier witness answer: "+r.line())
		}
	}
	return []reportNode{{kind: "ul", rows: cells(items)}}
}

// breakerTotals is the totals line of the second question, "" when it was never asked.
func (d *reportData) breakerTotals() string {
	yes, red, missing, named := 0, 0, 0, 0
	for _, c := range d.claims {
		b, ok := d.breakerNow(c.ID)
		if !ok {
			continue
		}
		if b.Question == "yes" {
			yes++
			if b.red() {
				red++
			}
		} else {
			missing++
			if b.NotShown != nil {
				named++
			}
		}
	}
	if yes+missing == 0 {
		return ""
	}
	return fmt.Sprintf("second question (another agent, another model): %d yes answer(s) asked, %d red (a part the evidence does not show); %d can't-tell answer(s) asked, %d with what is missing named", yes, red, missing, named)
}
