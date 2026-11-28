package report

import (
	"encoding/csv"
	"fmt"
	"io"
	"strconv"
	"strings"
)

// Breakdown is one grouping of the cost: per commit, repo, day or session.
type Breakdown struct {
	By       string   `json:"by"`
	Groups   []Group  `json:"groups"`
	Total    Group    `json:"total"`
	PricesOf string   `json:"prices_of"`
	Basis    string   `json:"basis"` // where the numbers come from, in words
	Estimate bool     `json:"list_price_estimate"`
	Notes    []string `json:"notes,omitempty"` // what is missing: sessions with no transcript, models with no price
}

// Groupings: commit and repo come from the commits' 'Valor:' lines, day and session from the
// recorded sessions' transcripts.
const (
	basisValor      = "Token counts are read from the 'Valor:' lines in commit messages (what the agent used, as recorded at commit time); dollars are list price on each commit's date, computed here. Spend in no commit is not counted. Not a bill."
	basisTranscript = "ESTIMATE: token counts are read from the transcripts of the recorded sessions and every message is priced at the list price of its UTC day (prices.json), as if billed per token. Subscriptions, discounts and batch prices are not modelled. Not a bill."
)

// Breakdown groups the report's counted lines per "commit" or "repo".
func (r Report) Breakdown(by string) (Breakdown, error) {
	b := Breakdown{By: by, Total: r.Total, PricesOf: r.PricesOf, Basis: basisValor}
	switch by {
	case "commit":
		b.Groups = r.ByCommit()
	case "repo":
		b.Groups = r.ByRepo()
	default:
		return b, fmt.Errorf("a report from commits can be grouped by commit or repo, not %q", by)
	}
	if r.Backdated {
		b.Notes = append(b.Notes, "Some commits are older than their model's first price entry: priced at that first entry (backdated).")
	}
	if len(r.Unpriced) > 0 {
		b.Notes = append(b.Notes, "Not in the price list: "+strings.Join(r.Unpriced, ", ")+".")
	}
	return b, nil
}

// Breakdown groups the usage per "day" (UTC) or "session".
func (u Usage) Breakdown(by string) (Breakdown, error) {
	b := Breakdown{By: by, Total: u.Total, PricesOf: u.PricesOf, Basis: basisTranscript, Estimate: true}
	switch by {
	case "day":
		b.Groups = u.ByDay()
	case "session":
		b.Groups = u.BySession()
	default:
		return b, fmt.Errorf("a report from transcripts can be grouped by day or session, not %q", by)
	}
	if len(u.Missing) > 0 {
		b.Notes = append(b.Notes, fmt.Sprintf("%d recorded session(s) have no transcript on this machine and are not counted: %s.", len(u.Missing), strings.Join(u.Missing, ", ")))
	}
	if len(u.Unpriced) > 0 {
		b.Notes = append(b.Notes, "Not in the price list: "+strings.Join(u.Unpriced, ", ")+".")
	}
	return b, nil
}

// Text writes the table.
func (b Breakdown) Text(w io.Writer) {
	fmt.Fprintf(w, "%-30s %14s %12s %14s %14s %14s %12s\n", b.By, "in", "out", "cache read", "cache wr 5m", "cache wr 1h", "list price")
	for _, g := range b.Groups {
		name := g.Name
		if b.By == "commit" && len(name) > 12 {
			name = name[:12]
		}
		k := g.Tokens
		fmt.Fprintf(w, "%-30s %14s %12s %14s %14s %14s %12s", name, Tokens(k.Input), Tokens(k.Output), Tokens(k.CacheRead), Tokens(k.CacheWrite5m), Tokens(k.CacheWrite1h), usd(g))
		if g.Label != "" {
			fmt.Fprintf(w, "  %s", oneLine(g.Label, 60))
		}
		fmt.Fprintln(w)
	}
	est := ""
	if b.Estimate {
		est = " (ESTIMATE)"
	}
	fmt.Fprintf(w, "\nTotal: %s tokens, %s at list price%s (prices of %s; not a bill).\n", Tokens(b.Total.Tokens.Total()), usd(b.Total), est, b.PricesOf)
	if b.By == "day" {
		fmt.Fprintln(w, "Days are UTC.")
	}
	fmt.Fprintln(w, b.Basis)
	for _, n := range b.Notes {
		fmt.Fprintln(w, n)
	}
}

func oneLine(s string, max int) string {
	s = strings.Join(strings.Fields(s), " ")
	if r := []rune(s); len(r) > max {
		return string(r[:max]) + "…"
	}
	return s
}

// BreakdownCSVHeader is the first row of a grouped CSV.
var BreakdownCSVHeader = []string{"by", "name", "label", "in", "out", "cr", "cw5", "cw1h", "usd_list_price", "lines", "unpriced", "list_price_estimate"}

// CSV writes one row per group; text cells that could be read as a formula get the apostrophe.
func (b Breakdown) CSV(w io.Writer) error {
	cw := csv.NewWriter(w)
	if err := cw.Write(BreakdownCSVHeader); err != nil {
		return err
	}
	for _, g := range b.Groups {
		k := g.Tokens
		rec := []string{b.By, cell(g.Name), cell(g.Label), i64(k.Input), i64(k.Output), i64(k.CacheRead), i64(k.CacheWrite5m), i64(k.CacheWrite1h),
			strconv.FormatFloat(g.USD, 'f', 6, 64), strconv.Itoa(g.Lines), strconv.FormatBool(g.Unpriced), strconv.FormatBool(b.Estimate)}
		if err := cw.Write(rec); err != nil {
			return err
		}
	}
	cw.Flush()
	return cw.Error()
}
