// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/OneDro1d/onedroid-indie/internal/claimcheck"
	"github.com/OneDro1d/onedroid-indie/internal/recorder"
)

// The ranking and the selection of a run: the plugin's rank and select steps write RUN/ranking.json (every listed claim,
// most important first, with an importance and a reason) and RUN/selection.json, and keep the whole list in
// RUN/claims-all.jsonl. RUN/claims.jsonl then holds only the selected claims, so the witness step and the report read the
// selection by reading claims.jsonl as they always did.

const (
	auditDefaultMax        = 25
	auditDefaultImportance = "high"
)

var auditImportances = []string{"high", "medium", "low"}

func validImportance(s string) bool { return containsStr(auditImportances, s) }

type auditRankItem struct {
	ID         string `json:"id"`
	Importance string `json:"importance"`
	Why        string `json:"why"`
	// Answers is the numbers (1 is the first) of the asker's questions the claim answers, as the ranker judged it before
	// any check existed. Only a ranking made with questions has it; an older ranking.json has none, and reads as none.
	Answers []int `json:"answers,omitempty"`
	Rank    int   `json:"-"` // 1 is the most important of all the listed claims
}

type auditSelection struct {
	Max        int            `json:"max"`
	Importance string         `json:"importance"`
	Listed     int            `json:"listed"`
	Selected   []string       `json:"selected"`
	LeftOut    map[string]int `json:"left_out"`
}

// loadSelection reads RUN/selection.json and RUN/ranking.json. A run with no selection.json (an older run, or a hand-made
// folder) gives nil and no error: every claim in claims.jsonl counts as selected.
func loadSelection(runDir string) (*auditSelection, map[string]auditRankItem, error) {
	b, err := os.ReadFile(filepath.Join(runDir, "selection.json"))
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil, nil
	}
	if err != nil {
		return nil, nil, err
	}
	var sel auditSelection
	if err := json.Unmarshal(b, &sel); err != nil {
		return nil, nil, fmt.Errorf("selection.json is not JSON: %v", err)
	}
	rb, err := os.ReadFile(filepath.Join(runDir, "ranking.json"))
	if err != nil {
		return nil, nil, fmt.Errorf("selection.json without ranking.json: %v", err)
	}
	var rk struct {
		Ranking []auditRankItem `json:"ranking"`
	}
	if err := json.Unmarshal(rb, &rk); err != nil {
		return nil, nil, fmt.Errorf("ranking.json is not JSON: %v", err)
	}
	items := map[string]auditRankItem{}
	for i, it := range rk.Ranking {
		it.Rank = i + 1
		items[it.ID] = it
	}
	return &sel, items, nil
}

// sameClaims says whether claims.jsonl holds exactly the claims selection.json selected.
func (s *auditSelection) sameClaims(claims []auditClaim) bool {
	if s == nil {
		return true
	}
	claims = withoutFacts(claims) // a claim split into facts counts once: selection.json names the claims, not the facts
	if len(claims) != len(s.Selected) {
		return false
	}
	for _, c := range claims {
		if !containsStr(s.Selected, c.ID) {
			return false
		}
	}
	return true
}

// withoutFacts is the claims that are not a fact a claim was split into.
func withoutFacts(claims []auditClaim) []auditClaim {
	var out []auditClaim
	for _, c := range claims {
		if c.Parent == "" {
			out = append(out, c)
		}
	}
	return out
}

// withoutSplitParents is the claims that are graded: not a claim that was split into facts (its facts are graded).
func withoutSplitParents(claims []auditClaim) []auditClaim {
	var out []auditClaim
	for _, c := range claims {
		if len(c.Children) == 0 {
			out = append(out, c)
		}
	}
	return out
}

// totals is the report's totals line: how many claims were listed and how many selected, and how many were left out
// at each importance.
func (s *auditSelection) totals(selected int) string {
	if s == nil {
		return fmt.Sprintf("claims: %d (no ranking or selection was made: every listed claim is here)", selected)
	}
	return fmt.Sprintf("claims: %d listed, %d selected (importance %s or higher, at most %d); left out: high %d, medium %d, low %d",
		s.Listed, selected, s.Importance, s.Max, s.LeftOut["high"], s.LeftOut["medium"], s.LeftOut["low"])
}

// auditCost is the most a run can cost, as a number and as the text the person is shown before anything starts.
type auditCost struct {
	total int
	most  int
	text  string
}

// auditReadPrices reads the witness's price list for the estimate; a test replaces it.
var auditReadPrices = func(s recorder.Store, cfg recorder.Config) (claimcheck.Prices, bool) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	return claimcheck.ReadPrices(ctx, claimcheck.Options{URL: remoteURL(cfg), Home: s.Dir, Cmd: "audit", Version: kitVersion()})
}

// auditMaxCost is the least the claims of the run cost, before it starts: every one of the max claims checked (1 credit for
// the quote check, and the price list's least price for a judged claim: the per-claim minimum plus the run fee, more when
// the models' reported cost passes the minimum). total is that figure. One page observation for match.text (a page, not a
// file) is added to it in the text, as the figure when the witness observes the page fresh: every fresh observation is
// charged, with no free allowance (onedroid-witness #60), and only a reused observation costs 0. Evidence
// bytes are never kept (no keep_evidence_days is sent), so the list's kept-evidence charge does not apply.
func auditMaxCost(s recorder.Store, cfg recorder.Config, max, maxCredits int, kind string, questions bool) auditCost {
	return auditMaxCostOf(s, cfg, max, maxCredits, []string{kind}, questions, 0)
}

// auditMaxCostOf is auditMaxCost for a run of several sources: one page observation for each source that is a page.
// pins is the number of distinct pinned spans (auditPinnedSpans): every one is checked whatever --max says (the plugin's
// select), so the claims priced are the larger of max and pins, and the text says why.
func auditMaxCostOf(s recorder.Store, cfg recorder.Config, max, maxCredits int, kinds []string, questions bool, pins int) auditCost {
	asked := max
	if pins > max {
		max = pins
	}
	p := auditPrices{judge: auditJudgeDefaultPrice, observation: auditObservationDefault}.fromList(auditReadPrices(s, cfg))
	pages := 0
	for _, kind := range kinds {
		if kind == "url" {
			pages++
		}
	}
	perClaim := 1 + p.judge
	total := max * perClaim
	pageWord := "the page"
	if pages > 1 {
		pageWord = "the pages"
	}
	var b strings.Builder
	fmt.Fprintf(&b, "The least this check can cost, before it starts: %d claim(s) x (1 quote check + %d judged claim%s) = %d credits", max, p.judge, p.judgeNote, max*perClaim)
	if pages > 0 {
		fmt.Fprintf(&b, ", plus %d page observation x %d credits%s for match.text = %d credits when the witness observes %s fresh (a reused observation costs 0)", pages, p.observation, p.observationNote, pages*p.observation, pageWord)
	} else {
		b.WriteString(", and no page observation (a local file has no live page)")
	}
	fmt.Fprintf(&b, ". Total: at least %d credits", total)
	if pages > 0 {
		fmt.Fprintf(&b, ", %d if %s observed fresh", total+pages*p.observation, map[bool]string{true: "the page is", false: "the pages are"}[pages == 1])
	}
	b.WriteString("; a judged claim costs more when its models' reported cost passes the minimum. Evidence bytes kept: 0, no evidence bytes are kept. A keep or a share may cost more; the report adds up what each answer says. ")
	if pins > asked {
		fmt.Fprintf(&b, "Your %d pinned spans are always checked, whatever --max says (%d), so %d claims are checked; ", pins, asked, max)
	} else if pins > 0 {
		fmt.Fprintf(&b, "Only the %d claims are checked: your %d pinned spans first (always checked, whatever --max says), then the answers to your other questions, then by importance (the maximum and the importance are your --max and --importance); ", max, pins)
	} else if questions {
		fmt.Fprintf(&b, "Only the %d claims are checked, ranked with the answers to your questions first, one per question in turn, then by importance (the maximum and the importance are your --max and --importance); ", max)
	} else {
		fmt.Fprintf(&b, "Only the %d most important claims are checked (importance and the maximum are your --importance and --max); ", max)
	}
	fmt.Fprintf(&b, "the witness step stops when its exact estimate is over --max-credits (%d).\n", maxCredits)
	// most: what the ceiling is held against, the claims and the page observation, which is never free
	return auditCost{total: total, most: total + pages*p.observation, text: b.String()}
}

// rankingSentence is the report's one sentence on how the claims were ranked.
// rankingSawParent is said wherever claims were split into facts: the ranking and the selection were made on the claims.
const rankingSawParent = "Ranking saw the parent claim, not its children."

const rankingSentence = "The claims are ranked by how much each matters to a reader of the page, never by how easy it is to prove or disprove, and the ranking is made before any check, evidence or verdict exists, so it never sees one."

// rankingSentenceQuestions is the same sentence for a run that was given questions: a claim that answers one comes first.
const rankingSentenceQuestions = "The claims are ranked first by whether they answer your questions, then by how much each matters to a reader of the page, never by how easy it is to prove or disprove, and the ranking is made before any check, evidence or verdict exists, so it never sees one."

// rankingNoQuestions is what a report of a ranked run says when no questions were given.
const rankingNoQuestions = "no questions given: ranked by importance to a reader"
