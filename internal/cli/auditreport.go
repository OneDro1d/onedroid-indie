// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"fmt"
	"html"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/OneDro1d/onedroid-indie/internal/safefile"
)

// `onedroid audit report RUN`: RUN/audit-report.md and RUN/audit-report.html (beside the argus merge report.md, which they never overwrite), from claims.jsonl, verdicts.jsonl and witness.jsonl.
// The HTML is one file with its own style and no script. Both hold the records' share links, which are secrets of
// whoever holds them; the report says so at the top.

const reportLinkWarning = "The links below are the witness's. A private record's share link is a secret: whoever has it reads the record " +
	"until it expires. Do not publish this report unless the records are public."

type reportData struct {
	id       string
	settings auditSettings
	claims   []auditClaim
	verdicts map[string]auditVerdictRow
	lines    []witnessLine
	sel      *auditSelection // nil: the run was never ranked or selected
	rank     map[string]auditRankItem
	breaker  map[string][]breakerRow // the second question's answers, by claim (auditbreaker.go)
	revised  map[string]revisedRow   // what a claim's author did when it came back (auditrevise.go)
	history  map[string][]historyRow // every step after the witness, by claim (a fact's under its claim)
}

func loadReport(runDir string) (*reportData, error) {
	set, err := loadAuditSettings(runDir)
	if err != nil {
		return nil, err
	}
	d := &reportData{id: filepath.Base(runDir), settings: set, verdicts: map[string]auditVerdictRow{}}
	if d.claims, err = readJSONL[auditClaim](filepath.Join(runDir, "claims.jsonl")); err != nil {
		return nil, err
	}
	if d.sel, d.rank, err = loadSelection(runDir); err != nil {
		return nil, err
	}
	if d.sel != nil {
		// most important first, as the ranker ordered them
		sort.SliceStable(d.claims, func(i, j int) bool { return d.rank[d.claims[i].ID].Rank < d.rank[d.claims[j].ID].Rank })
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
	d.lines = settleLines(d.claims, d.verdicts, d.lines, reportEvidence(runDir, set, d.lines))
	if d.breaker, err = loadBreaker(runDir); err != nil {
		return nil, fmt.Errorf("askback/breaker.jsonl: %v", err)
	}
	return d, nil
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

func (d *reportData) nodes() []reportNode {
	vis := "private (each record has a share link)"
	if d.settings.isPublic() {
		vis = "public"
	}
	n := []reportNode{
		{kind: "h1", text: "Claims audit " + d.id},
		{kind: "p", text: fmt.Sprintf("Source: %s. Records: %s. The verdicts are the argus-claims run's; the statements and outcomes are the OneDroid claim witness's. %s", map[string]string{"url": "a page", "file": "a local file"}[d.settings.Kind], vis, reportLinkWarning)},
	}
	if d.sel != nil {
		n = append(n, reportNode{kind: "p", text: rankingSentence})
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
	notSent, keeps, shares, superseded := 0, 0, 0, 0
	byMethod := map[string]int{}
	for _, l := range d.lines {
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
		d.sel.totals(len(d.claims)),
		"argus verdicts: " + strings.Join(vparts, ", "),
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
	totals = append(totals,
		fmt.Sprintf("calls not sent or not answered: %d (each says why in its claim below or in witness.jsonl)", notSent),
		fmt.Sprintf("credits spent: %d (quote checks %d, judged claims %d, page observations %d, keeps %d, shares %d)",
			byMethod["quote.in-source"]+byMethod["judge.supports"]+byMethod["match.text"]+byMethod["page.live"]+keeps+shares, byMethod["quote.in-source"],
			byMethod["judge.supports"], byMethod["match.text"]+byMethod["page.live"], keeps, shares),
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
		where := "no saved page named"
		if f := claimFile(c); f != "" {
			where = fmt.Sprintf("sources/%s, line %d", f, claimLine(c))
		}
		var facts []string
		if r, ok := d.rank[c.ID]; ok && d.sel != nil {
			facts = append(facts, fmt.Sprintf("rank: %d of %d listed", r.Rank, d.sel.Listed), "importance: "+r.Importance, "why: "+r.Why)
		}
		facts = append(facts, "where: "+where, "argus verdict: "+verdictOf(d, c.ID))
		if b, ok := d.breakerNow(c.ID); ok && b.red() {
			facts = append(facts, "result: RED (the witness and the second agent disagree)")
		}
		if line := d.splitResult(c.ID); line != "" {
			facts = append(facts, line)
		}
		n = append(n, reportNode{kind: "ul", rows: cells(facts)})
		var rows [][]string
		for _, l := range d.lines {
			if l.ClaimID != c.ID {
				continue
			}
			what := l.Method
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
	return n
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
	"split":    "UNPROVEN (a fact not shown)",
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
	fmt.Fprintf(&b, "<title>Claims audit %s</title>\n<style>%s</style>\n</head>\n<body>\n", e(d.id), reportCSS)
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
	if fi, err := os.Stat(runDir); err != nil || !fi.IsDir() {
		fmt.Fprintf(stderr, "onedroid audit report: %s is not a run folder\n", args[0])
		return 3
	}
	d, err := loadReport(runDir)
	if err != nil {
		fmt.Fprintln(stderr, "onedroid audit report:", err)
		return 3
	}
	for name, content := range map[string]string{"audit-report.md": d.markdown(), "audit-report.html": d.html()} {
		if err := safefile.WriteAtomic(filepath.Join(runDir, name), []byte(content), 0o600); err != nil {
			fmt.Fprintln(stderr, "onedroid audit report:", err)
			return 1
		}
	}
	fmt.Fprintf(stdout, "report: %s and %s\n", filepath.Join(runDir, "audit-report.md"), filepath.Join(runDir, "audit-report.html"))
	return 0
}
