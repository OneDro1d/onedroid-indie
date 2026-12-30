// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/OneDro1d/onedroid-indie/internal/recorder"
	"github.com/OneDro1d/onedroid-indie/internal/safefile"
)

// `onedroid audit report RUN`: RUN/audit-report.md and RUN/audit-report.html (beside the argus merge report.md, which they never overwrite), from claims.jsonl, verdicts.jsonl and witness.jsonl.
// The HTML is one file with its own style and no script. Both hold the records' share links, which are secrets of
// whoever holds them; the report says so at the top.

const reportLinkWarning = "The links below are the witness's. A private record's share link is a secret: whoever has it reads the record " +
	"until it expires. Do not publish this report unless the records are public."

const (
	reportNotAFact    = "Not a fact (opinion, goal, forecast)"
	reportNotFor      = "Who this is not for"
	reportLimits      = "Limits"
	reportNotStated   = "not stated by the publisher"
	reportDefaultOwn  = "the publisher" // who could publish the evidence of a not-shown claim, unless the prover names a third party
	reportNoEvidence  = "NO EVIDENCE PUBLISHED"
	reportNotCheckd   = "not checked"
	reportOneRoundMsg = "A claim the witness could not tell goes back to its author once (one round), with the part that is missing; there is no second round, so a claim still unclear after it stays unclear."
	// The argus-claims prove and disprove passes' model when run.json pins none: the plugin's own (toolkit/grade_request.py
	// MODEL and EFFORT; a test keeps them equal).
	reportGradersModel  = "claude-opus-5-5"
	reportGradersEffort = "high"
)

// reportRequiredHeadings is the gate: every report, in Markdown and in HTML, has each of these as a heading. Checked on the
// rendered text before anything is written (missingHeading); one missing and the command exits 3 naming it.
var reportRequiredHeadings = []string{"Pages", "Totals", "Claims", reportNotAFact, reportNotFor, reportLimits}

// reportNodesHook is a test seam: a function of the report's blocks, applied before rendering. Nil in use.
var reportNodesHook func([]reportNode) []reportNode

// missingHeading is the first required heading the Markdown or the HTML lacks, or "".
// extra names the headings a report needs only sometimes (reportQuestions, when questions were given).
func missingHeading(md, htmlText string, extra ...string) string {
	lines := strings.Split(md, "\n")
	for _, h := range append(append([]string{}, extra...), reportRequiredHeadings...) {
		if !containsStr(lines, "## "+h) || !strings.Contains(htmlText, "<h2>"+html.EscapeString(h)+"</h2>") {
			return h
		}
	}
	return ""
}

type reportData struct {
	id        string
	settings  auditSettings
	sources   []string // the run's sources as listed in the report (an address, or a file's name), in order; none when the sources file is gone
	claims    []auditClaim
	verdicts  map[string]auditVerdictRow
	lines     []witnessLine
	sel       *auditSelection // nil: the run was never ranked or selected
	rank      map[string]auditRankItem
	listed    []auditClaim            // every claim the lister made (claims-all.jsonl); none when the run has no such file
	questions []string                // the asker's questions, in the asker's order; none when none were given
	breaker   map[string][]breakerRow // the second question's answers, by claim (auditbreaker.go)
	revised   map[string]revisedRow   // what a claim's author did when it came back (auditrevise.go)
	history   map[string][]historyRow // every step after the witness, by claim (a fact's under its claim)
	notFact   []auditClaim            // opinions, goals and forecasts (checkability N): listed, never graded or witnessed
	notFor    []auditClaim            // the publisher's statements of who the product is not for (kind not-for)
	owner     map[string]string       // a not-shown claim's owner, as the prover named it (prove.jsonl)
	graders   string                  // the passes' models, as run.json pins them, else the plugin's
}

func loadReport(runDir string) (*reportData, error) {
	set, err := loadAuditSettings(runDir)
	if err != nil {
		return nil, err
	}
	d := &reportData{id: filepath.Base(runDir), settings: set, verdicts: map[string]auditVerdictRow{}}
	d.sources = loadReportSources(runDir)
	if d.claims, err = readJSONL[auditClaim](filepath.Join(runDir, "claims.jsonl")); err != nil {
		return nil, err
	}
	if err = d.splitNotAFact(runDir); err != nil {
		return nil, err
	}
	if d.owner, err = loadOwners(runDir); err != nil {
		return nil, err
	}
	d.graders = loadGraders(runDir)
	if d.sel, d.rank, err = loadSelection(runDir); err != nil {
		return nil, err
	}
	if d.questions, err = loadQuestions(runDir, set); err != nil {
		return nil, err
	}
	if err = d.checkAnswers(); err != nil {
		return nil, err
	}
	if d.sel != nil {
		// most important first, as the ranker ordered them (a claim that answers a question first of all)
		rankOf := func(c auditClaim) int { // a fact is ranked as its claim is
			if c.Parent != "" {
				return d.rank[c.Parent].Rank
			}
			return d.rank[c.ID].Rank
		}
		sort.SliceStable(d.claims, func(i, j int) bool { return rankOf(d.claims[i]) < rankOf(d.claims[j]) })
	}
	vs, err := readJSONL[auditVerdictRow](filepath.Join(runDir, "verdicts.jsonl"))
	if err != nil {
		return nil, err
	}
	for _, v := range vs {
		d.verdicts[v.ID] = v
	}
	if d.revised, err = loadRevisions(runDir); err != nil {
		return nil, fmt.Errorf("askback/revised.jsonl: %v", err)
	}
	if d.history, err = loadHistory(runDir); err != nil {
		return nil, fmt.Errorf("askback/history.jsonl: %v", err)
	}
	d.addFacts()
	if d.lines, err = readJSONL[witnessLine](filepath.Join(runDir, "witness.jsonl")); err != nil {
		return nil, fmt.Errorf("no witness.jsonl (run onedroid audit witness first): %v", err)
	}
	evidence := reportEvidence(runDir, set, d.lines) // from the file as it is: a judgement stands also when a page's own record is gone
	d.lines = signedLines(runDir, d.lines, knownWitnesses(recorder.Store{Dir: recorder.Home()}))
	d.lines = settleLines(d.claims, d.verdicts, d.lines, evidence)
	if d.breaker, err = loadBreaker(runDir); err != nil {
		return nil, fmt.Errorf("askback/breaker.jsonl: %v", err)
	}
	return d, nil
}

// splitNotAFact takes the not-a-fact rows (checkability N) out of d.claims, whatever file holds them, and fills d.notFact
// and d.notFor from the whole list the lister made (claims-all.jsonl once the run is selected, else claims.jsonl).
func (d *reportData) splitNotAFact(runDir string) error {
	all := d.claims
	if rows, err := readJSONL[auditClaim](filepath.Join(runDir, "claims-all.jsonl")); err == nil {
		all = rows
		d.listed = rows
	} else if !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("claims-all.jsonl: %v", err)
	}
	for _, c := range all {
		switch {
		case c.Checkability == "N":
			d.notFact = append(d.notFact, c)
		case c.Kind == "not-for" && c.Parent == "":
			d.notFor = append(d.notFor, c)
		}
	}
	kept := d.claims[:0:0]
	for _, c := range d.claims {
		if c.Checkability != "N" {
			kept = append(kept, c)
		}
	}
	d.claims = kept
	return nil
}

// loadOwners reads each prove row's optional owner: who could publish the evidence (a third party the claim cites). A run
// with no prove.jsonl has none.
func loadOwners(runDir string) (map[string]string, error) {
	rows, err := readJSONL[struct {
		ID    string `json:"id"`
		Owner string `json:"owner"`
	}](filepath.Join(runDir, "prove.jsonl"))
	if errors.Is(err, fs.ErrNotExist) {
		return map[string]string{}, nil
	}
	if err != nil {
		return nil, fmt.Errorf("prove.jsonl: %v", err)
	}
	out := map[string]string{}
	for _, r := range rows {
		if strings.TrimSpace(r.Owner) != "" {
			out[r.ID] = strings.TrimSpace(r.Owner)
		}
	}
	return out, nil
}

// loadGraders names the argus-claims passes' models: run.json's "models" when it pins them, else the plugin's own.
func loadGraders(runDir string) string {
	type pin struct{ Model, Effort string }
	var meta struct {
		Models map[string]pin `json:"models"`
	}
	if b, err := os.ReadFile(filepath.Join(runDir, "run.json")); err == nil {
		_ = json.Unmarshal(b, &meta)
	}
	var parts []string
	for _, kind := range []string{"prove", "disprove"} {
		m, ok := meta.Models[kind]
		if !ok || m.Model == "" {
			m = pin{reportGradersModel, reportGradersEffort}
		} else if m.Effort == "" {
			m.Effort = reportGradersEffort
		}
		parts = append(parts, fmt.Sprintf("%s %s (effort %s)", kind, m.Model, m.Effort))
	}
	return strings.Join(parts, ", ")
}

// secondAgents is the distinct models that answered the second question, in order of first appearance.
func (d *reportData) secondAgents() []string {
	var out []string
	var ids []string
	for id := range d.breaker {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	for _, id := range ids {
		for _, b := range d.breaker[id] {
			if b.Model != "" && !containsStr(out, b.Model) {
				out = append(out, b.Model)
			}
		}
	}
	return out
}

// reportEvidence is what each judgement would be sent with now, from the run folder and the observations witness.jsonl
// holds. Of a run whose saved pages cannot be read it says so, and an answer that names its evidence is then not matched.
func reportEvidence(runDir string, set auditSettings, lines []witnessLine) evidenceNow {
	run, err := loadAuditRun(runDir, set)
	if err != nil {
		return func(auditClaim, bool) (string, bool) { return "", false }
	}
	return linesEvidence(run, lines)
}

// linesEvidence is the evidenceNow of a run and the page observations in lines: the same for the witness step and the report.
func linesEvidence(run *auditRunData, lines []witnessLine) evidenceNow {
	a := &witnessSession{r: run, byKey: map[string]*witnessLine{}}
	for i := range lines {
		if l := &lines[i]; l.ClaimID == "" && l.Superseded == "" {
			a.byKey[l.key()] = l
		}
	}
	return func(c auditClaim, assertion bool) (string, bool) {
		_, asked, _ := run.judgeClaim(a, c, assertion, run.judgeRefs(c.ID, assertion))
		return evidencePrint(asked), true
	}
}

// reportNode is the report as a list of blocks, written as Markdown and as HTML.
type reportNode struct {
	kind string // h1, h2, h3, p, ul, table
	text string
	rows [][]string // ul: one cell per item; table: the first row is the header
}

// loadReportSources reads RUN/../<id>.sources.json: a page is listed by its address, a local file by its name alone (not the
// folder it is in).
func loadReportSources(runDir string) []string {
	b, err := os.ReadFile(filepath.Join(filepath.Dir(runDir), filepath.Base(runDir)+".sources.json"))
	if err != nil {
		return nil
	}
	var entries []map[string]string
	if json.Unmarshal(b, &entries) != nil {
		return nil
	}
	var out []string
	seen := map[string]int{} // a file is named by its base name only; a repeat is numbered, never shown its folder
	for _, e := range entries {
		switch {
		case e["url"] != "":
			out = append(out, e["url"])
		case e["file"] != "":
			base := filepath.Base(e["file"])
			seen[base]++
			if seen[base] > 1 {
				base = fmt.Sprintf("%s #%d", base, seen[base])
			}
			out = append(out, base)
		}
	}
	return out
}

// sourceLine is the report's "Source: ..." words: what the run read. One source is "a page" or "a local file"; several are
// each named, with its kind.
func (d *reportData) sourceLine() string {
	what := map[string]string{"url": "a page", "file": "a local file"}
	kinds := d.settings.sourceKinds()
	if len(kinds) == 1 {
		return "Source: " + what[kinds[0]]
	}
	var parts []string
	for i, k := range kinds {
		if len(d.sources) == len(kinds) {
			parts = append(parts, d.sources[i]+" ("+what[k]+")")
		} else {
			parts = append(parts, what[k])
		}
	}
	return "Sources: " + strings.Join(parts, ", ")
}

func (d *reportData) nodes() []reportNode {
	vis := "private (each record has a share link)"
	if d.settings.isPublic() {
		vis = "public"
	}
	n := []reportNode{
		{kind: "h1", text: "Claims check " + d.id},
		{kind: "p", text: fmt.Sprintf("%s. Records: %s. The verdicts are the argus-claims run's; the statements and outcomes are the OneDroid claim witness's. %s", d.sourceLine(), vis, reportLinkWarning)},
	}
	switch {
	case d.sel != nil && len(d.questions) > 0:
		n = append(n, reportNode{kind: "p", text: rankingSentenceQuestions})
	case d.sel != nil:
		n = append(n, reportNode{kind: "p", text: rankingSentence}, reportNode{kind: "p", text: rankingNoQuestions})
	}
	if d.hasSplit() {
		n = append(n, reportNode{kind: "p", text: rankingSawParent})
	}
	if len(d.questions) > 0 {
		n = append(n, d.questionsNodes()...)
	}

	// pages
	var pages [][]string
	for _, l := range d.lines {
		if l.Method == "match.text" {
			pages = append(pages, []string{l.Page, outcomeCell(l), pageStatement(l, l.Statement), linkCell(l)})
		}
	}
	n = append(n, reportNode{kind: "h2", text: "Pages"})
	if len(pages) == 0 {
		n = append(n, reportNode{kind: "p", text: "No page was compared with its live copy (match.text is for a page at an address; a local file has none)."})
	} else {
		n = append(n, reportNode{kind: "table", rows: append([][]string{{"page", "match.text", "statement", "link"}}, pages...)})
	}
	// the web pages the graders cited that the run did not save: the witness observed each (page.live), and a judgement
	// cites that observation
	var cited [][]string
	for _, l := range d.lines {
		if l.Method == "page.live" {
			st := l.Statement
			if !l.answered() {
				st = l.Note
			}
			cited = append(cited, []string{l.Page, outcomeCell(l), pageStatement(l, st), linkCell(l)})
		}
	}
	if len(cited) > 0 {
		n = append(n, reportNode{kind: "h2", text: "Cited pages"},
			reportNode{kind: "p", text: "Web pages the graders cited that the run did not save. The witness fetched each itself; a judgement that relies on one cites the observation it made."},
			reportNode{kind: "table", rows: append([][]string{{"page", "page.live", "statement", "link"}}, cited...)})
	}

	// totals
	verdicts := map[string]int{}
	for _, c := range d.claims {
		if c.Parent == "" {
			verdicts[verdictOf(d, c.ID)]++
		}
	}
	var vnames []string
	for k := range verdicts {
		vnames = append(vnames, k)
	}
	sort.Strings(vnames)
	var vparts []string
	for _, k := range vnames {
		vparts = append(vparts, fmt.Sprintf("%s %d", k, verdicts[k]))
	}
	perMethod := map[string]map[string]int{}
	notSent, keeps, shares, superseded, lost := 0, 0, 0, 0, 0
	byMethod := map[string]int{}
	for _, l := range d.lines {
		lost += l.Lost
		if !l.answered() {
			notSent++
			continue
		}
		if l.Superseded != "" {
			superseded++ // an answer to another question than the report's verdict asks is never counted as one to it
		} else {
			if perMethod[l.Method] == nil {
				perMethod[l.Method] = map[string]int{}
			}
			perMethod[l.Method][l.Outcome]++
		}
		byMethod[l.Method] += l.Credits
		keeps += l.KeepCredits
		shares += l.ShareCredits
	}
	var methods []string
	for m := range perMethod {
		methods = append(methods, m)
	}
	sort.Strings(methods)
	totals := []string{
		d.sel.totals(len(d.topClaims())),
		"argus verdicts: " + strings.Join(vparts, ", "),
	}
	if d.hasSplit() {
		totals = append(totals, fmt.Sprintf("%d claims checked (%d parts and claims checked: a split claim counts as its parts, which are listed under it)", len(d.topClaims()), d.factsChecked()))
	}
	for _, m := range methods {
		var outs []string
		for o := range perMethod[m] {
			outs = append(outs, o)
		}
		sort.Strings(outs)
		var parts []string
		for _, o := range outs {
			parts = append(parts, fmt.Sprintf("%s %d", o, perMethod[m][o]))
		}
		totals = append(totals, "witness, "+m+": "+strings.Join(parts, ", "))
	}
	if line := d.breakerTotals(); line != "" {
		totals = append(totals, line)
	}
	if superseded > 0 {
		totals = append(totals, fmt.Sprintf("earlier answers: %d (asked before a verdict, a claim's words, its evidence or the selection changed; not counted above, their credits are counted below)", superseded))
	}
	lostText := ""
	if lost > 0 {
		lostText = fmt.Sprintf(", answers that did not count %d", lost)
	}
	totals = append(totals,
		fmt.Sprintf("calls not sent or not answered: %d (each says why in its claim below or in witness.jsonl)", notSent),
		fmt.Sprintf("credits spent: %d (quote checks %d, judged claims %d, page observations %d, keeps %d, shares %d%s)",
			byMethod["quote.in-source"]+byMethod["judge.supports"]+byMethod["match.text"]+byMethod["page.live"]+keeps+shares+lost, byMethod["quote.in-source"],
			byMethod["judge.supports"], byMethod["match.text"]+byMethod["page.live"], keeps, shares, lostText),
		"evidence bytes kept: 0 credits, no evidence bytes are kept")
	n = append(n, reportNode{kind: "h2", text: "Totals"}, reportNode{kind: "ul", rows: cells(totals)})

	// claims
	n = append(n, reportNode{kind: "h2", text: "Claims"})
	for _, c := range d.claims {
		if c.Parent != "" {
			continue // a fact is shown under its claim
		}
		n = append(n, reportNode{kind: "h3", text: c.ID})
		n = append(n, reportNode{kind: "p", text: "Claim: " + c.Claim})
		where := claimWhere(c)
		var facts []string
		if len(d.questions) > 0 {
			facts = append(facts, d.questionLabel(c.ID))
		}
		if r, ok := d.rank[c.ID]; ok && d.sel != nil {
			facts = append(facts, fmt.Sprintf("rank: %d of %d listed", r.Rank, d.sel.Listed), "importance: "+r.Importance, "why: "+r.Why)
		}
		facts = append(facts, "where: "+where, "argus verdict: "+verdictOf(d, c.ID))
		if c.Split != "" {
			facts = append(facts, "split: "+c.Split)
		}
		if v, ok := d.verdicts[c.ID]; ok && v.Verdict == reportNoEvidence {
			owner := d.owner[c.ID]
			if owner == "" {
				owner = reportDefaultOwn
			}
			facts = append(facts, "owner: "+owner+" (who could publish the evidence)")
		}
		if b, ok := d.breakerNow(c.ID); ok && b.red() {
			facts = append(facts, "result: RED (the witness and the second agent disagree)")
		}
		if line := d.splitResult(c.ID); line != "" {
			facts = append(facts, line)
		}
		n = append(n, reportNode{kind: "ul", rows: cells(facts)})
		kids := d.factsOf(c)
		if len(kids) > 0 {
			frows := [][]string{{"part", "words", "argus verdict"}}
			for _, k := range kids {
				frows = append(frows, []string{k.ID, k.Claim, verdictOf(d, k.ID)})
			}
			n = append(n, reportNode{kind: "p", text: "The claim was split into parts, one checkable statement each, before it was checked; each part was graded and sent to the witness, the claim itself was not judged (its words were looked for on the page). Its verdict is computed: EVIDENCED only when every part is, CONTRADICTED when any is, else NO EVIDENCE PUBLISHED."},
				reportNode{kind: "table", rows: frows})
		}
		var rows [][]string
		for _, l := range d.lines {
			if l.ClaimID != c.ID && !containsFact(kids, l.ClaimID) {
				continue
			}
			what := l.Method
			if l.ClaimID != c.ID {
				what = l.ClaimID + " " + what
			}
			if l.Fragment > 0 && l.Text != "" {
				what += fmt.Sprintf(" (%q)", cutRunes(l.Text, 80))
			}
			if !l.answered() {
				state := "not answered"
				if strings.HasPrefix(l.Note, "not sent") {
					state = "not sent"
				}
				rows = append(rows, []string{what, state, l.Note, ""})
				continue
			}
			stmt := l.Statement
			if l.Finding != "" {
				stmt = strings.TrimSpace(l.Finding + ": " + stmt)
			}
			if l.Note != "" {
				stmt += " [" + l.Note + "]"
			}
			if l.Superseded != "" {
				rows = append(rows, []string{what, "earlier answer", l.Superseded + ": " + outcomeName(l.Outcome) + ", " + stmt, linkCell(l)})
				continue
			}
			rows = append(rows, []string{what, outcomeName(l.Outcome), stmt, linkCell(l)})
		}
		if len(rows) == 0 {
			n = append(n, reportNode{kind: "p", text: "No witness call for this claim."})
			continue
		}
		n = append(n, reportNode{kind: "table", rows: append([][]string{{"call", "outcome", "statement", "link"}}, rows...)})
		n = append(n, d.breakerNodes(c.ID)...)
		n = append(n, d.revisionNodes(c.ID)...)
	}
	n = append(n, d.notAFactNodes()...)
	n = append(n, d.notForNodes()...)
	n = append(n, d.limitsNodes()...)
	if reportNodesHook != nil {
		n = reportNodesHook(n)
	}
	return n
}

// topClaims is the claims the report counts: not a fact a claim was split into.
func (d *reportData) topClaims() []auditClaim {
	var out []auditClaim
	for _, c := range d.claims {
		if c.Parent == "" {
			out = append(out, c)
		}
	}
	return out
}

// hasSplit says whether any claim was split into facts (one fact per claim).
func (d *reportData) hasSplit() bool {
	for _, c := range d.claims {
		if len(c.Children) > 0 {
			return true
		}
	}
	return false
}

// factsOf is the facts a claim was split into, in the file's order.
func (d *reportData) factsOf(c auditClaim) []auditClaim {
	var out []auditClaim
	if len(c.Children) == 0 {
		return out
	}
	for _, f := range d.claims {
		if f.Parent == c.ID {
			out = append(out, f)
		}
	}
	return out
}

func containsFact(facts []auditClaim, id string) bool {
	for _, f := range facts {
		if f.ID == id {
			return true
		}
	}
	return false
}

// factsChecked is how many claims were graded: a split claim counts as its facts, any other claim as itself.
func (d *reportData) factsChecked() int {
	split := map[string]bool{}
	for _, c := range d.claims {
		if len(c.Children) > 0 {
			split[c.ID] = true
		}
	}
	n := 0
	for _, c := range d.claims {
		if len(c.Children) == 0 && (c.Parent == "" || split[c.Parent]) {
			n++
		}
	}
	return n
}

// claimWhere is every saved page the claim was found in, with its line, in the order of the claim's sources.
func claimWhere(c auditClaim) string {
	var parts []string
	for _, p := range claimPlaces(c) {
		parts = append(parts, fmt.Sprintf("sources/%s, line %d", p.file, p.line))
	}
	if len(parts) == 0 {
		return "no saved page named"
	}
	return strings.Join(parts, "; ")
}

// notAFactNodes: the opinions, goals and forecasts the lister kept. They are never ranked, graded or sent to the witness.
func (d *reportData) notAFactNodes() []reportNode {
	n := []reportNode{{kind: "h2", text: reportNotAFact},
		{kind: "p", text: "Listed, never ranked, graded or sent to the witness: an opinion, a goal or a forecast says nothing these pages can show or contradict. " +
			`A commitment of conduct ("we never sell your data") is not here: it is a claim above and can be contradicted.`}}
	if len(d.notFact) == 0 {
		return append(n, reportNode{kind: "p", text: "none: the lister found no opinion, goal or forecast on these pages."})
	}
	rows := [][]string{{"id", "claim", "reason", "where"}}
	for _, c := range d.notFact {
		rows = append(rows, []string{c.ID, c.Claim, c.Kind, claimWhere(c)})
	}
	return append(n, reportNode{kind: "table", rows: rows})
}

// notForNodes: who the product is not for, as the publisher states it; none stated is itself a not-shown line.
func (d *reportData) notForNodes() []reportNode {
	n := []reportNode{{kind: "h2", text: reportNotFor}}
	if len(d.notFor) == 0 {
		return append(n, reportNode{kind: "ul", rows: cells([]string{reportNotStated + " (not shown: no statement of who this is not for was found on these pages)"})})
	}
	n = append(n, reportNode{kind: "p", text: "The publisher states who the product is not for (each is also a claim, with its verdict where it was checked):"})
	rows := [][]string{{"id", "statement", "verdict", "where"}}
	for _, c := range d.notFor {
		v := reportNotCheckd
		if r, ok := d.verdicts[c.ID]; ok && r.Verdict != "" {
			v = r.label()
		}
		rows = append(rows, []string{c.ID, c.Claim, v, claimWhere(c)})
	}
	return append(n, reportNode{kind: "table", rows: rows})
}

// limitsNodes ends every report: what was read and what was not, what a witness yes means, who graded and judged.
func (d *reportData) limitsNodes() []reportNode {
	models := "the argus-claims passes ran on " + d.graders + "; the witness's judge models are chosen by the witness service and are not recorded in this run"
	if second := d.secondAgents(); len(second) > 0 {
		models += "; the second agent answered on " + strings.Join(second, ", ")
	} else {
		models += "; no second agent answered in this run"
	}
	return []reportNode{{kind: "h2", text: reportLimits}, {kind: "ul", rows: cells([]string{
		"Read: the pages the run saved (sources/ in the run folder), as the run fetched them, and the public repo when there is one. " +
			"Not read: pages behind a sign-in, pages in other languages than the ones fetched, and pages outside the source list. " +
			"A claim made only there is not in this report, and its absence is not a finding.",
		"A witness yes (SUPPORTED) from judge.supports means the evidence shows the claim, not that the evidence is true. A yes from any other check (such as quote.in-source or match.text) is about the page it names; that check does not judge the claim. No verdict or outcome here says a claim is true or false.",
		"Models: " + models + ".",
		reportOneRoundMsg,
	})}}
}

func cells(items []string) [][]string {
	out := make([][]string, len(items))
	for i, s := range items {
		out[i] = []string{s}
	}
	return out
}

// unprovenLabel is the verdict of an evidenced claim the witness could not tell whose author, asked, marked it unproven
// (D104 A): its state after the ask-back, which the totals count, as the register's verdict "unproven" does.
const unprovenLabel = "UNPROVEN (its author's answer)"

// The other ways the round ends with an evidenced claim not shown (#40), each named for its reason, as the register's `why`.
var unprovenWhy = map[string]string{
	"evidence": "UNPROVEN (the added evidence did not show it)",
	"split":    "UNPROVEN (a part not shown)",
	"propose":  "UNPROVEN (only other words proposed)",
}

// verdictOf is the claim's verdict as the report states and counts it. A claim graded EVIDENCED that went back to its
// author is unproven when its author said so, and for any other answer unless its current judgement is SUPPORTED (a split:
// every fact's) and the second question broke none: the same rule as the register's (toolkit register.py apply_revisions).
func verdictOf(d *reportData, id string) string {
	if v, ok := d.verdicts[id]; ok && v.Verdict != "" {
		if rev, sent := d.revised[id]; sent && v.Verdict == "EVIDENCED" {
			if rev.Action == "unproven" {
				return unprovenLabel
			}
			if label, known := unprovenWhy[rev.Action]; known && !d.shownAfterRound(id, rev) {
				return label
			}
		}
		return v.label()
	}
	return "none"
}

// shownAfterRound says whether a claim that went back for evidence, a split or a proposal is shown: its current judgement
// is SUPPORTED and the second question answered that record and did not break it; a split: every fact is, and there are facts.
func (d *reportData) shownAfterRound(id string, rev revisedRow) bool {
	if rev.Action == "split" {
		return len(rev.Facts) > 0 && len(d.factsOpen(id, rev)) == 0
	}
	l, ok := currentJudge(d.lines, id)
	if !ok || l.Outcome != "SUPPORTED" {
		return false
	}
	b, asked := d.breakerNow(id)
	return asked && !b.red()
}

func outcomeCell(l witnessLine) string {
	if !l.answered() {
		return "not answered: " + l.Note
	}
	if l.Superseded != "" {
		return "earlier answer"
	}
	return outcomeName(l.Outcome)
}

// pageStatement is st, and for an earlier answer why it is one and what it was.
func pageStatement(l witnessLine, st string) string {
	if l.Superseded == "" {
		return st
	}
	return l.Superseded + ": " + outcomeName(l.Outcome) + ", " + st
}

func linkCell(l witnessLine) string {
	if !l.answered() {
		return ""
	}
	return l.Link
}

func (d *reportData) markdown() string {
	var b strings.Builder
	esc := func(s string) string {
		s = strings.ReplaceAll(strings.ReplaceAll(s, "|", `\|`), "\n", " ")
		return s
	}
	for _, n := range d.nodes() {
		switch n.kind {
		case "h1":
			fmt.Fprintf(&b, "# %s\n\n", n.text)
		case "h2":
			fmt.Fprintf(&b, "## %s\n\n", n.text)
		case "h3":
			fmt.Fprintf(&b, "### %s\n\n", n.text)
		case "p":
			fmt.Fprintf(&b, "%s\n\n", n.text)
		case "ul":
			for _, r := range n.rows {
				fmt.Fprintf(&b, "- %s\n", r[0])
			}
			b.WriteString("\n")
		case "table":
			for i, r := range n.rows {
				cs := make([]string, len(r))
				for j, c := range r {
					cs[j] = esc(c)
				}
				fmt.Fprintf(&b, "| %s |\n", strings.Join(cs, " | "))
				if i == 0 {
					fmt.Fprintf(&b, "|%s\n", strings.Repeat("---|", len(r)))
				}
			}
			b.WriteString("\n")
		}
	}
	return b.String()
}

const reportCSS = `body{font:15px/1.5 system-ui,sans-serif;max-width:60rem;margin:2rem auto;padding:0 1rem;color:#1b1b1b;background:#fff}
table{border-collapse:collapse;width:100%;margin:.5rem 0 1.5rem}th,td{border:1px solid #ccc;padding:.35rem .5rem;text-align:left;vertical-align:top;overflow-wrap:anywhere}
th{background:#f3f3f3}h3{margin-top:1.5rem}code{background:#f3f3f3;padding:0 .2rem}
@media (prefers-color-scheme:dark){body{color:#e8e8e8;background:#161616}th{background:#262626}th,td{border-color:#444}code{background:#262626}a{color:#8ab4ff}}`

func (d *reportData) html() string {
	var b strings.Builder
	e := html.EscapeString
	b.WriteString("<!doctype html>\n<html lang=\"en\">\n<head>\n<meta charset=\"utf-8\">\n<meta name=\"viewport\" content=\"width=device-width,initial-scale=1\">\n")
	fmt.Fprintf(&b, "<title>Claims check %s</title>\n<style>%s</style>\n</head>\n<body>\n", e(d.id), reportCSS)
	cell := func(s string) string {
		if strings.HasPrefix(s, "https://") && !strings.ContainsAny(s, " \t\n") {
			return fmt.Sprintf(`<a href="%s" rel="noopener noreferrer">%s</a>`, e(s), e(s))
		}
		return e(s)
	}
	for _, n := range d.nodes() {
		switch n.kind {
		case "h1", "h2", "h3":
			fmt.Fprintf(&b, "<%s>%s</%s>\n", n.kind, e(n.text), n.kind)
		case "p":
			fmt.Fprintf(&b, "<p>%s</p>\n", e(n.text))
		case "ul":
			b.WriteString("<ul>\n")
			for _, r := range n.rows {
				fmt.Fprintf(&b, "<li>%s</li>\n", e(r[0]))
			}
			b.WriteString("</ul>\n")
		case "table":
			b.WriteString("<table>\n")
			for i, r := range n.rows {
				tag := "td"
				if i == 0 {
					tag = "th"
				}
				b.WriteString("<tr>")
				for _, c := range r {
					if i == 0 {
						fmt.Fprintf(&b, "<th>%s</th>", e(c))
					} else {
						fmt.Fprintf(&b, "<%s>%s</%s>", tag, cell(c), tag)
					}
				}
				b.WriteString("</tr>\n")
			}
			b.WriteString("</table>\n")
		}
	}
	b.WriteString("</body>\n</html>\n")
	return b.String()
}

// auditReport is `onedroid audit report RUN`.
func auditReport(args []string, stdout, stderr io.Writer) int {
	if len(args) != 1 {
		fmt.Fprintln(stderr, "usage: onedroid audit report RUN")
		return 2
	}
	runDir, err := filepath.Abs(args[0])
	if err != nil {
		fmt.Fprintln(stderr, "onedroid audit report:", err)
		return 3
	}
	if why := linkedRunFolder(runDir); why != "" {
		fmt.Fprintln(stderr, "onedroid audit report:", why)
		return 3
	}
	if fi, err := os.Stat(runDir); err != nil || !fi.IsDir() {
		fmt.Fprintf(stderr, "onedroid audit report: %s is not a run folder\n", args[0])
		return 3
	}
	d, err := loadReport(runDir)
	if err != nil {
		fmt.Fprintln(stderr, "onedroid audit report:", err)
		return 3
	}
	md, htmlText := d.markdown(), d.html()
	var extra []string
	if len(d.questions) > 0 {
		extra = append(extra, reportQuestions)
	}
	if h := missingHeading(md, htmlText, extra...); h != "" {
		fmt.Fprintf(stderr, "onedroid audit report: the report lacks the required heading %q; nothing was written\n", h)
		return 3
	}
	for name, content := range map[string]string{"audit-report.md": md, "audit-report.html": htmlText} {
		if err := safefile.WriteAtomic(filepath.Join(runDir, name), []byte(content), 0o600); err != nil {
			fmt.Fprintln(stderr, "onedroid audit report:", err)
			return 1
		}
	}
	fmt.Fprintf(stdout, "report: %s and %s\n", filepath.Join(runDir, "audit-report.md"), filepath.Join(runDir, "audit-report.html"))
	return 0
}
