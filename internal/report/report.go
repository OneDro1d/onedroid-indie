// Package report turns commits' Valor lines into a table: per ticket and per model, with
// list-price cost at each commit's own date, as text, CSV or JSON, and as the PR comment
// `onedroid post` writes. Tokens are the fact; dollars are derived here.
package report

import (
	"encoding/csv"
	"fmt"
	"io"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/OneDro1d/onedroid-indie/internal/gitx"
	"github.com/OneDro1d/onedroid-indie/internal/prices"
	"github.com/OneDro1d/onedroid-indie/internal/transcript"
	"github.com/OneDro1d/onedroid-indie/internal/valorline"
)

// Commit is a commit with its message.
type Commit struct {
	SHA     string    `json:"sha"`
	Date    time.Time `json:"date"` // committer date: the line is priced at it
	Author  string    `json:"author"`
	Message string    `json:"-"`
	Repo    string    `json:"-"` // the repository it was read from; empty in the default report
}

// Row is one counted Valor line: (id, model) once across all commits.
type Row struct {
	Commit     string            `json:"commit"`
	Date       time.Time         `json:"date"`
	Author     string            `json:"author"`
	ID         string            `json:"id"`
	Ticket     string            `json:"ticket"`
	TicketFrom string            `json:"ticket_from,omitempty"` // "PR title" when the line had none
	Model      string            `json:"model"`
	Tokens     transcript.Tokens `json:"tokens"`
	USD        *float64          `json:"usd_list_price"` // nil: the model is not in the price list
	PriceFrom  string            `json:"price_effective_from,omitempty"`
	Backdated  bool              `json:"price_backdated,omitempty"` // older than the model's first entry
	FastAsStd  bool              `json:"fast_priced_as_standard,omitempty"`
	Estimate   bool              `json:"estimate,omitempty"` // a backfill row: local only, not in any commit
	Repo       string            `json:"repo,omitempty"`     // set only when the report is per repository
	Subject    string            `json:"-"`                  // the commit's first line, for the per-commit table
}

// Group is a total over rows.
type Group struct {
	Name     string            `json:"name"`
	Label    string            `json:"label,omitempty"` // a commit's subject line
	Tokens   transcript.Tokens `json:"tokens"`
	USD      float64           `json:"usd_list_price"`
	Unpriced bool              `json:"unpriced,omitempty"`
	Lines    int               `json:"lines"`
}

// Report is the whole thing.
type Report struct {
	Rows        []Row    `json:"rows"`
	ByTicket    []Group  `json:"by_ticket"`
	ByModel     []Group  `json:"by_model"`
	Total       Group    `json:"total"`
	Commits     int      `json:"commits"`
	WithLines   int      `json:"commits_with_lines"`
	Duplicates  int      `json:"duplicate_lines_dropped"`
	PricesOf    string   `json:"prices_of"`
	Backdated   bool     `json:"some_prices_backdated"`
	Unpriced    []string `json:"unpriced_models,omitempty"`
	Estimates   []Row    `json:"estimates,omitempty"` // backfill: local-only, labelled
	EstimateSum Group    `json:"estimate_total"`
}

// Build counts the lines of commits (oldest first decides which commit a copied line is shown
// on); prTitleKey fills the ticket of lines that have none (onedroid post only).
func Build(commits []Commit, pl *prices.List, prTitleKey string) Report {
	sort.SliceStable(commits, func(i, j int) bool { return commits[i].Date.Before(commits[j].Date) })
	r := Report{Commits: len(commits), PricesOf: pl.Latest()}
	at := map[string]int{}
	for _, c := range commits {
		ls := valorline.Parse(c.Message)
		if len(ls) > 0 {
			r.WithLines++
		}
		for _, l := range ls {
			row := Row{Commit: c.SHA, Date: c.Date, Author: c.Author, Repo: c.Repo, Subject: subject(c.Message), ID: l.ID, Ticket: l.Ticket, Model: l.Model, Tokens: l.Tokens}
			if !l.HasTicket() && prTitleKey != "" {
				row.Ticket, row.TicketFrom = prTitleKey, "PR title"
			}
			if i, ok := at[l.Key()]; ok {
				r.Duplicates++
				if l.Tokens.Total() > r.Rows[i].Tokens.Total() { // an amended copy: the larger
					row.Commit, row.Date, row.Author, row.Repo, row.Subject = r.Rows[i].Commit, r.Rows[i].Date, r.Rows[i].Author, r.Rows[i].Repo, r.Rows[i].Subject
					r.Rows[i] = row
				}
				continue
			}
			at[l.Key()] = len(r.Rows)
			r.Rows = append(r.Rows, row)
		}
	}
	for i := range r.Rows {
		price(&r.Rows[i], pl)
	}
	r.summarise()
	return r
}

func subject(msg string) string {
	s, _, _ := strings.Cut(strings.TrimSpace(msg), "\n")
	return strings.TrimSpace(s)
}

func price(row *Row, pl *prices.List) {
	p, ok := pl.At(row.Model, row.Date)
	if !ok {
		return
	}
	k := row.Tokens
	usd := p.Entry.Cost(prices.Tokens{Input: k.Input, Output: k.Output, CacheRead: k.CacheRead, CacheWrite5m: k.CacheWrite5m, CacheWrite1h: k.CacheWrite1h})
	row.USD, row.PriceFrom, row.Backdated, row.FastAsStd = &usd, p.Entry.EffectiveFrom, p.Backdated, p.FastAsStandard
}

// AddEstimates adds backfill rows (per day and model), priced the same way, kept apart.
func (r *Report) AddEstimates(byDay map[string]map[string]transcript.Tokens, pl *prices.List) {
	var days []string
	for d := range byDay {
		days = append(days, d)
	}
	sort.Strings(days)
	r.EstimateSum = Group{Name: "estimates"}
	for _, d := range days {
		at, err := time.Parse("2006-01-02", d)
		if err != nil {
			at = time.Now()
		}
		var models []string
		for m := range byDay[d] {
			models = append(models, m)
		}
		sort.Strings(models)
		for _, m := range models {
			row := Row{Date: at, Model: m, Ticket: valorline.NoTicket, Tokens: byDay[d][m], Estimate: true}
			price(&row, pl)
			r.Estimates = append(r.Estimates, row)
			r.EstimateSum.Tokens.Add(row.Tokens)
			r.EstimateSum.Lines++
			if row.USD != nil {
				r.EstimateSum.USD += *row.USD
			} else {
				r.EstimateSum.Unpriced = true
			}
		}
	}
}

func (r *Report) summarise() {
	tickets := map[string]*Group{}
	models := map[string]*Group{}
	unpriced := map[string]bool{}
	r.Total = Group{Name: "total"}
	for _, row := range r.Rows {
		t := row.Ticket
		if t == "" || t == valorline.NoTicket {
			t = "no ticket"
		}
		for _, g := range []*Group{get(tickets, t), get(models, row.Model), &r.Total} {
			g.Tokens.Add(row.Tokens)
			g.Lines++
			if row.USD != nil {
				g.USD += *row.USD
			} else {
				g.Unpriced = true
			}
		}
		if row.USD == nil {
			unpriced[row.Model] = true
		}
		if row.Backdated {
			r.Backdated = true
		}
	}
	r.ByTicket = sorted(tickets)
	r.ByModel = sorted(models)
	for m := range unpriced {
		r.Unpriced = append(r.Unpriced, m)
	}
	sort.Strings(r.Unpriced)
}

func get(m map[string]*Group, k string) *Group {
	if m[k] == nil {
		m[k] = &Group{Name: k}
	}
	return m[k]
}

func sorted(m map[string]*Group) []Group {
	var out []Group
	for _, g := range m {
		out = append(out, *g)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].USD != out[j].USD {
			return out[i].USD > out[j].USD
		}
		return out[i].Name < out[j].Name
	})
	return out
}

// ---------- reading commits ----------

// FromGit reads the commits of a revision range (git log arguments, HEAD by default).
func FromGit(dir string, args ...string) ([]Commit, error) {
	if len(args) == 0 {
		args = []string{"HEAD"}
	}
	out, err := gitx.RunTimeout(2*time.Minute, dir, append([]string{"log", "--format=%H%x1f%cI%x1f%an%x1f%B%x1e"}, args...)...)
	if err != nil {
		return nil, err
	}
	return parseLog(out), nil
}

func parseLog(out string) []Commit {
	var cs []Commit
	for _, rec := range strings.Split(out, "\x1e") {
		rec = strings.TrimLeft(rec, "\r\n")
		f := strings.SplitN(rec, "\x1f", 4)
		if len(f) < 4 || f[0] == "" {
			continue
		}
		d, _ := time.Parse(time.RFC3339, f[1])
		cs = append(cs, Commit{SHA: f[0], Date: d, Author: f[2], Message: f[3]})
	}
	return cs
}

// ---------- output ----------

// Tokens prints a count with thousands separators.
func Tokens(v int64) string {
	s := strconv.FormatInt(v, 10)
	neg := strings.HasPrefix(s, "-")
	s = strings.TrimPrefix(s, "-")
	var b strings.Builder
	for i, c := range s {
		if i > 0 && (len(s)-i)%3 == 0 {
			b.WriteByte(',')
		}
		b.WriteRune(c)
	}
	if neg {
		return "-" + b.String()
	}
	return b.String()
}

// Short prints a count like 1.2M or 830k.
func Short(v int64) string {
	switch {
	case v >= 1e9:
		return fmt.Sprintf("%.1fB", float64(v)/1e9)
	case v >= 1e6:
		return fmt.Sprintf("%.1fM", float64(v)/1e6)
	case v >= 1e3:
		return fmt.Sprintf("%.0fk", float64(v)/1e3)
	}
	return strconv.FormatInt(v, 10)
}

// usd is a group's list price to the cent. A cost that is not zero but rounds to $0.00 is shown as
// "<$0.01", so a small session never reads as unpriced or free (stranger run, 10 Nov: a haiku
// session of 18k tokens cost $0.0015 and printed $0.00).
func usd(g Group) string {
	s := fmt.Sprintf("$%.2f", g.USD)
	if g.USD > 0 && g.USD < 0.005 {
		s = "<$0.01"
	}
	if g.Unpriced {
		s += " +unpriced"
	}
	return s
}

// Text writes the local report.
func (r Report) Text(w io.Writer) {
	fmt.Fprintf(w, "%d commit(s), %d with 'Valor:' lines; %d line(s) counted", r.Commits, r.WithLines, len(r.Rows))
	if r.Duplicates > 0 {
		fmt.Fprintf(w, " (%d copied line(s) counted once)", r.Duplicates)
	}
	fmt.Fprintln(w, ".")
	table := func(title string, gs []Group) {
		fmt.Fprintf(w, "\n%-28s %14s %12s %14s %14s %14s %12s\n", title, "in", "out", "cache read", "cache wr 5m", "cache wr 1h", "list price")
		for _, g := range gs {
			k := g.Tokens
			fmt.Fprintf(w, "%-28s %14s %12s %14s %14s %14s %12s\n", g.Name, Tokens(k.Input), Tokens(k.Output), Tokens(k.CacheRead), Tokens(k.CacheWrite5m), Tokens(k.CacheWrite1h), usd(g))
		}
	}
	table("ticket", r.ByTicket)
	table("model", r.ByModel)
	fmt.Fprintf(w, "\nTotal: %s tokens, %s at list price (prices of %s; not a bill).\n", Tokens(r.Total.Tokens.Total()), usd(r.Total), r.PricesOf)
	if r.Backdated {
		fmt.Fprintln(w, "Some commits are older than their model's first price entry: priced at that first entry (backdated).")
	}
	if len(r.Unpriced) > 0 {
		fmt.Fprintf(w, "Not in the price list: %s.\n", strings.Join(r.Unpriced, ", "))
	}
	if len(r.Estimates) > 0 {
		fmt.Fprintf(w, "\nEstimates (onedroid init --backfill, before onedroid was set up here; local only, in no commit): %s tokens, %s at list price.\n",
			Tokens(r.EstimateSum.Tokens.Total()), usd(r.EstimateSum))
	}
}

// CSVHeader is the CSV's first row.
var CSVHeader = []string{"commit", "date", "author", "id", "ticket", "ticket_from", "model", "in", "out", "cr", "cw5", "cw1h", "usd_list_price", "price_effective_from", "price_backdated", "estimate"}

// CSV writes one row per counted line (and backfill estimates, marked).
func (r Report) CSV(w io.Writer) error {
	cw := csv.NewWriter(w)
	if err := cw.Write(CSVHeader); err != nil {
		return err
	}
	for _, rows := range [][]Row{r.Rows, r.Estimates} {
		for _, row := range rows {
			u := ""
			if row.USD != nil {
				u = strconv.FormatFloat(*row.USD, 'f', 6, 64)
			}
			k := row.Tokens
			c := cell
			rec := []string{c(row.Commit), row.Date.UTC().Format(time.RFC3339), c(row.Author), c(row.ID), c(row.Ticket), c(row.TicketFrom), c(row.Model),
				i64(k.Input), i64(k.Output), i64(k.CacheRead), i64(k.CacheWrite5m), i64(k.CacheWrite1h), u, c(row.PriceFrom), strconv.FormatBool(row.Backdated), strconv.FormatBool(row.Estimate)}
			if err := cw.Write(rec); err != nil {
				return err
			}
		}
	}
	cw.Flush()
	return cw.Error()
}

func i64(v int64) string { return strconv.FormatInt(v, 10) }

// cell keeps a text cell from being read as a formula by a spreadsheet: one that starts with
// = + - @, a tab or a carriage return gets a leading apostrophe (OWASP's CSV injection rule).
// A commit's author is whatever its committer typed. The no-ticket bucket "-" alone is no
// formula and stays as it is.
func cell(s string) string {
	if s == "" || s == valorline.NoTicket {
		return s
	}
	switch s[0] {
	case '=', '+', '-', '@', '\t', '\r':
		return "'" + s
	}
	return s
}

// md writes text into the PR comment as text only: every character outside letters, digits,
// space and ._:#-()/ becomes an HTML entity, so a name can't break a table (|), mention a
// person or team (@), or make a link or an image ([, ] and ! are always escaped). The comment
// is posted under the developer's own GitHub identity. (#12 stays: it links the PR's own
// issue, as a ticket key should. The scenario-test check's name comes from the repository's workflows,
// hence the parentheses and slash in "failure (Argus / dev)".)
func md(s string) string {
	var b strings.Builder
	for _, r := range s {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == ' ', strings.ContainsRune("._:#-()/", r):
			b.WriteRune(r)
		default:
			fmt.Fprintf(&b, "&#%d;", r)
		}
	}
	return b.String()
}

// Marker identifies Valor's PR comment, so `onedroid post` updates it instead of adding one.
const Marker = "<!-- onedroid-valor -->"

// Comment is the PR comment: "this PR: 1.2M tokens, ≈ $4.10 at list price, ABC-123,
// scenario tests: passed", then the tables. scenario is the outcome of the repository's
// scenario-test check on the PR's head commit ("passed (name)", "failure (name)" ...). With none
// ("" or "not run") the field is left out, so a repository without such a check sees no mention.
func (r Report) Comment(scenario string) string {
	var b strings.Builder
	b.WriteString(Marker + "\n")
	var tickets []string
	noTicket := false
	for _, g := range r.ByTicket {
		if g.Name == "no ticket" {
			noTicket = true
			continue
		}
		tickets = append(tickets, md(g.Name))
	}
	sort.Strings(tickets)
	tk := strings.Join(tickets, ", ")
	if tk == "" {
		tk = "no ticket"
	} else if noTicket {
		tk += " (and spend with no ticket)"
	}
	fmt.Fprintf(&b, "**OneDroid Indie** · this PR: **%s tokens**, ≈ **%s** at list price · %s",
		Short(r.Total.Tokens.Total()), usd(r.Total), tk)
	if scenario != "" && scenario != "not run" {
		fmt.Fprintf(&b, " · scenario tests: %s", md(scenario))
	}
	b.WriteString("\n\n")
	if len(r.Rows) == 0 {
		b.WriteString("No 'Valor:' lines in this PR's commits.\n")
	} else {
		b.WriteString("| model | in | out | cache read | cache write 5m | cache write 1h | list price |\n|---|---:|---:|---:|---:|---:|---:|\n")
		for _, g := range r.ByModel {
			k := g.Tokens
			fmt.Fprintf(&b, "| %s | %s | %s | %s | %s | %s | %s |\n", md(g.Name), Tokens(k.Input), Tokens(k.Output), Tokens(k.CacheRead), Tokens(k.CacheWrite5m), Tokens(k.CacheWrite1h), usd(g))
		}
		if len(r.ByTicket) > 1 {
			b.WriteString("\n| ticket | tokens | list price |\n|---|---:|---:|\n")
			for _, g := range r.ByTicket {
				fmt.Fprintf(&b, "| %s | %s | %s |\n", md(g.Name), Tokens(g.Tokens.Total()), usd(g))
			}
		}
	}
	fmt.Fprintf(&b, "\n<sub>%d commit(s), %d with 'Valor:' lines", r.Commits, r.WithLines)
	if r.Duplicates > 0 {
		fmt.Fprintf(&b, "; %d copied line(s) counted once", r.Duplicates)
	}
	fmt.Fprintf(&b, ". List prices of %s (prices.json), not a bill.", r.PricesOf)
	if r.Backdated {
		b.WriteString(" Some prices backdated.")
	}
	if noTicket {
		b.WriteString(" \"no ticket\": lines with no ticket key in the branch, message, first prompt or PR title.")
	}
	b.WriteString(" Built from this PR's own commits before merge, so it stands whatever the merge style.</sub>\n")
	return b.String()
}
