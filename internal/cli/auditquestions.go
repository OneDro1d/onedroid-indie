// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"unicode/utf8"
)

// The asker's questions: `onedroid audit <source> --questions FILE`.
//
// The file is one question to a line. The command saves the questions in the settings file beside the run folder
// (<run id>.onedroid.json, "questions"), where the plugin's rank step reads them; that step copies them into
// RUN/questions.json, which is what the ranker is told and what a report rebuilt from the run folder reads, with no flag.
// The ranker says, for each claim and before any check exists, which questions it answers (ranking.json, "answers").

const (
	auditMaxQuestions = 20
	auditMaxQFile     = 1 << 20 // bytes: 20 questions are far less

	reportQuestions       = "Your questions"
	reportQuestionNotSeen = "not shown on these pages"
	reportPublisherChoice = "the publisher's choice"
)

// auditPinRE is a question that ends with the exact words it asks about, in brackets and straight ("…") or typographic
// (“…”) double quotes, then optional spaces and a question mark. It is the plugin's pattern (plugins/argus-claims/toolkit/
// lister.py, _PIN): the plugin lists and always checks those words; this side only counts them, for the cost shown first.
var auditPinRE = regexp.MustCompile(`\((?:"([^"]+)"|\x{201c}([^\x{201d}]+)\x{201d})\)\s*\??\s*$`)

// auditPinnedSpans is the distinct pinned spans of the questions, in order: two that differ only in whitespace are one,
// as the plugin counts them (lister.pinned_questions).
func auditPinnedSpans(questions []string) []string {
	var out []string
	seen := map[string]bool{}
	for _, q := range questions {
		m := auditPinRE.FindStringSubmatch(q)
		if m == nil {
			continue
		}
		span := strings.TrimSpace(m[1] + m[2])
		key := strings.Join(strings.Fields(span), " ")
		if key == "" || seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, span)
	}
	return out
}

// readAuditQuestions is the questions in the file at path: one to a line, a blank line skipped, a line's padding and
// a leading byte order mark dropped. An unreadable file, a file that is not UTF-8, no question and more than
// auditMaxQuestions are errors, each said in one line that names the flag.
func readAuditQuestions(path string) ([]string, error) {
	if strings.TrimSpace(path) == "" {
		return nil, errors.New("--questions needs the name of a file with one question to a line")
	}
	fi, err := os.Stat(path)
	if err != nil {
		return nil, fmt.Errorf("--questions: cannot read %s: %v", path, err)
	}
	if !fi.Mode().IsRegular() {
		return nil, fmt.Errorf("--questions: %s is not a file", path)
	}
	if fi.Size() > auditMaxQFile {
		return nil, fmt.Errorf("--questions: %s is over %d bytes; at most %d questions, one to a line", path, auditMaxQFile, auditMaxQuestions)
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("--questions: cannot read %s: %v", path, err)
	}
	b = bytes.TrimPrefix(b, []byte("\xef\xbb\xbf"))
	if !utf8.Valid(b) {
		return nil, fmt.Errorf("--questions: %s is not UTF-8 text", path)
	}
	var qs []string
	for _, line := range strings.Split(string(b), "\n") {
		if q := strings.TrimSpace(line); q != "" {
			qs = append(qs, q)
		}
	}
	if len(qs) == 0 {
		return nil, fmt.Errorf("--questions: %s has no question; write one to a line", path)
	}
	if len(qs) > auditMaxQuestions {
		return nil, fmt.Errorf("--questions: %s has %d questions; at most %d", path, len(qs), auditMaxQuestions)
	}
	return qs, nil
}

// loadQuestions is the asker's questions of a run: RUN/questions.json when the rank step has written it, else the ones in
// the settings file (a run that stopped before its rank step), else none.
func loadQuestions(runDir string, set auditSettings) ([]string, error) {
	b, err := os.ReadFile(filepath.Join(runDir, "questions.json"))
	if errors.Is(err, fs.ErrNotExist) {
		return set.Questions, nil
	}
	if err != nil {
		return nil, fmt.Errorf("questions.json: %v", err)
	}
	var v struct {
		Questions []string `json:"questions"`
	}
	if err := json.Unmarshal(b, &v); err != nil {
		return nil, fmt.Errorf("questions.json is not JSON: %v", err)
	}
	if len(v.Questions) == 0 || len(v.Questions) > auditMaxQuestions {
		return nil, fmt.Errorf("questions.json holds %d questions; it must hold 1 to %d", len(v.Questions), auditMaxQuestions)
	}
	return v.Questions, nil
}

// checkAnswers refuses a ranking that says a claim answers a question that was not asked.
func (d *reportData) checkAnswers() error {
	for _, it := range d.rank {
		for _, a := range it.Answers {
			if a < 1 || a > len(d.questions) {
				return fmt.Errorf("ranking.json says %s answers question %d, and there are %d questions", it.ID, a, len(d.questions))
			}
		}
	}
	return nil
}

func (d *reportData) answers(id string, question int) bool {
	for _, a := range d.rank[id].Answers {
		if a == question {
			return true
		}
	}
	return false
}

// questionsNodes is the report's first section: each question in the asker's order, with the claims that answer it and
// their verdicts, or the line that says no claim does.
func (d *reportData) questionsNodes() []reportNode {
	n := []reportNode{{kind: "h2", text: reportQuestions}}
	for i, q := range d.questions {
		n = append(n, reportNode{kind: "h3", text: fmt.Sprintf("Question %d: %s", i+1, q)})
		rows := [][]string{{"claim", "words", "verdict"}}
		for _, c := range d.topClaims() {
			if d.answers(c.ID, i+1) {
				rows = append(rows, []string{c.ID, c.Claim, verdictOf(d, c.ID)})
			}
		}
		if len(rows) == 1 {
			if cut := d.cutAnswers(i + 1); len(cut) > 1 {
				n = append(n, reportNode{kind: "p", text: fmt.Sprintf("%d listed claim(s) answer it but were not checked (cut by --max %d)", len(cut)-1, d.sel.Max)},
					reportNode{kind: "table", rows: cut})
				continue
			}
			n = append(n, reportNode{kind: "p", text: reportQuestionNotSeen})
			continue
		}
		n = append(n, reportNode{kind: "table", rows: rows})
	}
	return n
}

// cutAnswers is the table (a header row, then one row a claim) of the listed claims that answer the question and that no
// selected claim stands for, best first, each marked "not checked". It is empty (nil) when the run has no selection.json
// or no claims-all.jsonl, or when no such claim exists: the caller then says what it always said.
func (d *reportData) cutAnswers(question int) [][]string {
	if d.sel == nil || d.listed == nil {
		return nil
	}
	var found []auditClaim
	for _, c := range d.listed {
		if c.Parent == "" && d.answers(c.ID, question) && !containsStr(d.sel.Selected, c.ID) {
			found = append(found, c)
		}
	}
	if len(found) == 0 {
		return nil
	}
	sort.SliceStable(found, func(i, j int) bool { return d.rank[found[i].ID].Rank < d.rank[found[j].ID].Rank })
	rows := [][]string{{"claim", "words", "verdict"}}
	for _, c := range found {
		rows = append(rows, []string{c.ID, c.Claim, "not checked"})
	}
	return rows
}

// questionLabel is the line of a claim's block that says which questions it answers, or that it answers none.
func (d *reportData) questionLabel(id string) string {
	var nums []string
	for i := range d.questions {
		if d.answers(id, i+1) {
			nums = append(nums, fmt.Sprint(i+1))
		}
	}
	if len(nums) == 0 {
		return reportPublisherChoice
	}
	if len(nums) == 1 {
		return "answers question " + nums[0]
	}
	return "answers questions " + strings.Join(nums, ", ")
}
