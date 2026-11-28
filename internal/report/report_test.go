package report

import (
	"bytes"
	"strings"
	"testing"
	"time"

	"github.com/OneDro1d/onedroid-indie/internal/prices"
	"github.com/OneDro1d/onedroid-indie/internal/transcript"
	"github.com/OneDro1d/onedroid-indie/internal/valorline"
)

func line(id, ticket, model string, in, out int64) string {
	return valorline.Line{ID: id, Ticket: ticket, Model: model, Tokens: transcript.Tokens{Input: in, Output: out}}.String()
}

func TestBuildCountsOnceAndPrices(t *testing.T) {
	d := time.Date(2026, 10, 22, 12, 0, 0, 0, time.UTC)
	commits := []Commit{
		{SHA: "c2", Date: d.Add(time.Hour), Author: "B", Message: "squash\n\n" + line("A", "CAT-1", "claude-opus-5-5", 1e6, 0) + "\n" + line("B", "-", "claude-opus-5-5:fast", 0, 1e6)},
		{SHA: "c1", Date: d, Author: "A", Message: "first\n\n" + line("A", "CAT-1", "claude-opus-5-5", 1e6, 0)},
		{SHA: "c0", Date: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC), Author: "A", Message: "old\n\n" + line("C", "CAT-2", "mystery", 5, 0) + "\n" + line("D", "CAT-2", "claude-haiku-5-5", 1e6, 0)},
		{SHA: "c3", Date: d, Message: "no lines"},
	}
	r := Build(commits, prices.Default(), "PR-9")
	if len(r.Rows) != 4 || r.Duplicates != 1 || r.Commits != 4 || r.WithLines != 3 {
		t.Fatalf("rows %d dup %d commits %d with %d", len(r.Rows), r.Duplicates, r.Commits, r.WithLines)
	}
	byID := map[string]Row{}
	for _, row := range r.Rows {
		byID[row.ID] = row
	}
	if byID["A"].Commit != "c1" {
		t.Errorf("a copied line is shown on the oldest commit: %s", byID["A"].Commit)
	}
	if byID["B"].Ticket != "PR-9" || byID["B"].TicketFrom != "PR title" {
		t.Errorf("PR title fallback: %+v", byID["B"])
	}
	if u := byID["B"].USD; u == nil || *u != 40 { // fast row: $40 per million output
		t.Errorf("fast price: %v", u)
	}
	if byID["C"].USD != nil || !byID["D"].Backdated || byID["D"].PriceFrom != "2026-10-15" {
		t.Errorf("unpriced %+v, backdated %+v", byID["C"], byID["D"])
	}
	if !near(r.Total.USD, 4+40+0.1) || !r.Total.Unpriced || len(r.Unpriced) != 1 || !r.Backdated {
		t.Errorf("total %+v", r.Total)
	}
	var b bytes.Buffer
	r.Text(&b)
	if !strings.Contains(b.String(), "1 copied line(s) counted once") || !strings.Contains(b.String(), "backdated") {
		t.Errorf("text:\n%s", b.String())
	}
	b.Reset()
	if err := r.CSV(&b); err != nil || strings.Count(b.String(), "\n") != 5 {
		t.Errorf("csv:\n%s", b.String())
	}
	c := r.Comment("passed (Argus / dev)")
	for _, want := range []string{Marker, "this PR: **", "CAT-1, CAT-2, PR-9", "scenario tests: passed (Argus / dev)", "| claude-opus-5-5:fast |"} {
		if !strings.Contains(c, want) {
			t.Errorf("comment lacks %q:\n%s", want, c)
		}
	}
	if strings.Contains(c, "first") || strings.Contains(c, "squash") {
		t.Error("the comment carries numbers only, never message text")
	}
}

// With no scenario-test result the comment says nothing about it: no "not run", no Argus.
func TestCommentOmitsScenarioTestsWhenNone(t *testing.T) {
	r := Build([]Commit{{SHA: "x", Date: time.Now(), Message: line("CAT-1", "-", "claude-opus-5-5", 10, 0)}}, prices.Default(), "")
	for _, none := range []string{"", "not run"} {
		c := r.Comment(none)
		for _, bad := range []string{"not run", "Argus", "scenario tests"} {
			if strings.Contains(c, bad) {
				t.Errorf("Comment(%q) mentions %q:\n%s", none, bad, c)
			}
		}
		if !strings.Contains(c, " · no ticket\n\n") {
			t.Errorf("Comment(%q) headline should end at the ticket:\n%s", none, c)
		}
	}
}

func TestNoTicketBucketAndEstimates(t *testing.T) {
	r := Build([]Commit{{SHA: "x", Date: time.Now(), Message: line("A", "-", "claude-opus-5-5", 10, 0)}}, prices.Default(), "")
	if r.ByTicket[0].Name != "no ticket" || !strings.Contains(r.Comment(""), "no ticket") {
		t.Errorf("no ticket: %+v\n%s", r.ByTicket, r.Comment(""))
	}
	r.AddEstimates(map[string]map[string]transcript.Tokens{"2026-10-01": {"claude-opus-5-5": {Input: 1e6}}}, prices.Default())
	if len(r.Estimates) != 1 || !r.Estimates[0].Estimate || !near(r.EstimateSum.USD, 4) || r.Total.Tokens.Input != 10 {
		t.Errorf("estimates %+v", r.Estimates)
	}
	var b bytes.Buffer
	r.Text(&b)
	if !strings.Contains(b.String(), "Estimates (onedroid init --backfill") {
		t.Errorf("text:\n%s", b.String())
	}
}

func TestParseLogAndNumbers(t *testing.T) {
	cs := parseLog("a\x1f2026-10-22T10:00:00+02:00\x1fA\x1fsubj\n\nbody\n\x1e\nb\x1f2026-10-22T11:00:00Z\x1fB\x1fx\x1e\n")
	if len(cs) != 2 || cs[0].SHA != "a" || cs[0].Date.UTC().Hour() != 8 || cs[1].Author != "B" || !strings.Contains(cs[0].Message, "body") {
		t.Errorf("%+v", cs)
	}
	for v, want := range map[int64]string{0: "0", 999: "999", 1000: "1,000", 1234567: "1,234,567", -1234: "-1,234"} {
		if got := Tokens(v); got != want {
			t.Errorf("Tokens(%d) = %q", v, got)
		}
	}
	if Short(1234567) != "1.2M" || Short(830000) != "830k" || Short(12) != "12" {
		t.Error("Short")
	}
}

func near(a, b float64) bool { return a-b < 1e-9 && b-a < 1e-9 }
