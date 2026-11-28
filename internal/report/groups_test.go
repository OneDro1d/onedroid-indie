package report

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/OneDro1d/onedroid-indie/internal/prices"
)

func groupFixture() []Commit {
	d := time.Date(2026, 10, 22, 12, 0, 0, 0, time.UTC)
	return []Commit{
		{SHA: "c1", Repo: "/work/a", Date: d, Author: "A", Message: "first change\n\n" + line("A", "CAT-1", "claude-opus-5-5", 1e6, 0)},
		{SHA: "c2", Repo: "/work/a", Date: d.Add(time.Hour), Author: "A", Message: "second change\n\nbody text\n\n" + line("B", "CAT-1", "claude-opus-5-5:fast", 0, 1e6)},
		{SHA: "c3", Repo: "/work/b", Date: d.Add(2 * time.Hour), Author: "B", Message: "other repo\n\n" + line("C", "CAT-2", "claude-opus-5-5", 1e6, 0)},
		{SHA: "c4", Repo: "/work/b", Date: d.Add(3 * time.Hour), Author: "B", Message: "no lines here"},
	}
}

// Per commit: one group per commit that carries lines, named by the full sha, labelled with the
// subject line only, most expensive first.
func TestByCommitGroupsRowsAndLabelsWithTheSubject(t *testing.T) {
	r := Build(groupFixture(), prices.Default(), "")
	gs := r.ByCommit()
	if len(gs) != 3 {
		t.Fatalf("a commit with no lines has no group: %+v", gs)
	}
	if gs[0].Name != "c2" || gs[0].Label != "second change" || !near(gs[0].USD, 40) {
		t.Errorf("most expensive first, subject only: %+v", gs[0])
	}
	if gs[1].Name != "c1" || gs[2].Name != "c3" || !near(gs[1].USD, 4) || gs[1].Lines != 1 {
		t.Errorf("ties by name: %+v %+v", gs[1], gs[2])
	}
}

// Per repo: the commits' repository; a repo with no commit carrying lines is not listed.
func TestByRepoSumsTheRowsOfEachRepository(t *testing.T) {
	r := Build(groupFixture(), prices.Default(), "")
	gs := r.ByRepo()
	if len(gs) != 2 || gs[0].Name != "/work/a" || !near(gs[0].USD, 44) || gs[0].Lines != 2 || gs[1].Name != "/work/b" || !near(gs[1].USD, 4) {
		t.Fatalf("by repo: %+v", gs)
	}
	if gs[0].Tokens.Input != 1e6 || gs[0].Tokens.Output != 1e6 {
		t.Errorf("tokens summed: %+v", gs[0].Tokens)
	}
}

// A line copied into a second commit is counted once, on the oldest commit, so a repo's total
// never counts it twice.
func TestByCommitCountsACopiedLineOnce(t *testing.T) {
	cs := groupFixture()
	cs = append(cs, Commit{SHA: "c5", Repo: "/work/a", Date: cs[0].Date.Add(9 * time.Hour), Message: "squash\n\n" + line("A", "CAT-1", "claude-opus-5-5", 1e6, 0)})
	r := Build(cs, prices.Default(), "")
	var sum float64
	for _, g := range r.ByCommit() {
		sum += g.USD
	}
	if !near(sum, r.Total.USD) || !near(r.Total.USD, 48) {
		t.Errorf("sum of commits %v, total %v", sum, r.Total.USD)
	}
}

// Without a repo on the commits (the default report) the JSON gains nothing: the default output
// stays what it was.
func TestDefaultReportJSONCarriesNoRepoOrSubject(t *testing.T) {
	cs := groupFixture()
	for i := range cs {
		cs[i].Repo = ""
	}
	b, err := json.Marshal(Build(cs, prices.Default(), ""))
	if err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{`"repo"`, `"subject"`, `"label"`, "second change"} {
		if strings.Contains(string(b), bad) {
			t.Errorf("default JSON mentions %s: %s", bad, b)
		}
	}
}
