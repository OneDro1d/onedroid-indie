package report

import (
	"bytes"
	"encoding/csv"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/OneDro1d/onedroid-indie/internal/prices"
)

func TestBreakdownByCommitTextJSONAndCSV(t *testing.T) {
	cs := groupFixture()
	cs[0].Message = "=cmd|' /C calc'!A0 first\n\n" + line("A", "CAT-1", "claude-opus-5-5", 1e6, 0)
	r := Build(cs, prices.Default(), "")
	b, err := r.Breakdown("commit")
	if err != nil {
		t.Fatal(err)
	}
	var txt bytes.Buffer
	b.Text(&txt)
	for _, want := range []string{"commit", "c2", "second change", "$40.00", "Total:", "Valor:", "list price", "not a bill"} {
		if !strings.Contains(txt.String(), want) {
			t.Errorf("text lacks %q:\n%s", want, txt.String())
		}
	}
	if strings.Contains(txt.String(), "ESTIMATE") {
		t.Errorf("commit lines are recorded token counts, not an estimate of them; only the dollars are list-price:\n%s", txt.String())
	}
	js, err := json.Marshal(b)
	if err != nil {
		t.Fatal(err)
	}
	var back struct {
		By     string  `json:"by"`
		Groups []Group `json:"groups"`
		Total  Group   `json:"total"`
		Basis  string  `json:"basis"`
	}
	if err := json.Unmarshal(js, &back); err != nil || back.By != "commit" || len(back.Groups) != 3 || back.Groups[0].Name != "c2" || !near(back.Total.USD, 48) || back.Basis == "" {
		t.Fatalf("json %s (%v)", js, err)
	}
	var cb bytes.Buffer
	if err := b.CSV(&cb); err != nil {
		t.Fatal(err)
	}
	rows, err := csv.NewReader(&cb).ReadAll()
	if err != nil || len(rows) != 4 {
		t.Fatalf("csv rows %d: %v", len(rows), err)
	}
	if strings.Join(rows[0], ",") != "by,name,label,in,out,cr,cw5,cw1h,usd_list_price,lines,unpriced,list_price_estimate" {
		t.Errorf("header %v", rows[0])
	}
	if rows[1][0] != "commit" || rows[1][1] != "c2" || rows[1][8] != "40.000000" {
		t.Errorf("first row %v", rows[1])
	}
	for _, row := range rows[1:] {
		if strings.HasPrefix(row[2], "=") {
			t.Errorf("a subject that starts with = is a formula in a spreadsheet: %q", row[2])
		}
	}
}

func TestBreakdownByRepoNeedsRepos(t *testing.T) {
	r := Build(groupFixture(), prices.Default(), "")
	b, err := r.Breakdown("repo")
	if err != nil || len(b.Groups) != 2 || b.Groups[0].Name != "/work/a" {
		t.Fatalf("%+v %v", b, err)
	}
	if _, err := r.Breakdown("week"); err == nil {
		t.Error("an unknown grouping is refused")
	}
	if _, err := r.Breakdown("day"); err == nil {
		t.Error("day and session come from transcripts, not from commits: Report.Breakdown refuses them")
	}
}

// Per day and per session say plainly they are list-price estimates, and name what is missing.
func TestUsageBreakdownSaysItIsAnEstimateAndNamesGaps(t *testing.T) {
	roots, sessions := usageFixture(t)
	u := ReadUsage(sessions, roots, prices.Default())
	b, err := u.Breakdown("day")
	if err != nil || b.By != "day" || !b.Estimate || len(b.Groups) != 2 {
		t.Fatalf("%+v %v", b, err)
	}
	var txt bytes.Buffer
	b.Text(&txt)
	for _, want := range []string{"2026-11-01", "ESTIMATE", "list price", "not a bill", "S3", "no transcript", "mystery-1", "UTC"} {
		if !strings.Contains(txt.String(), want) {
			t.Errorf("text lacks %q:\n%s", want, txt.String())
		}
	}
	js, _ := json.Marshal(b)
	if !strings.Contains(string(js), `"list_price_estimate":true`) || !strings.Contains(string(js), "S3") {
		t.Errorf("json: %s", js)
	}
	if _, err := u.Breakdown("commit"); err == nil {
		t.Error("Usage.Breakdown refuses commit and repo")
	}
	s, _ := u.Breakdown("session")
	if len(s.Groups) != 2 || s.Groups[0].Name != "S1" {
		t.Errorf("session: %+v", s.Groups)
	}
}

// Rows of two repositories whose copies of one line are the same line are counted once.
func TestBreakdownTotalMatchesTheDefaultReport(t *testing.T) {
	cs := groupFixture()
	cs = append(cs, Commit{SHA: "c9", Repo: "/work/b", Date: cs[0].Date.Add(48 * time.Hour), Message: "copy\n\n" + line("A", "CAT-1", "claude-opus-5-5", 1e6, 0)})
	r := Build(cs, prices.Default(), "")
	b, _ := r.Breakdown("repo")
	if !near(b.Total.USD, r.Total.USD) || !near(r.Total.USD, 48) {
		t.Errorf("breakdown %v, report %v", b.Total.USD, r.Total.USD)
	}
}
