package report

import (
	"bytes"
	"encoding/csv"
	"strings"
	"testing"
	"time"

	"github.com/OneDro1d/onedroid-indie/internal/prices"
)

// Review of 26 Oct, "Fix before the repo goes public": CSV formula injection and markdown
// injection into the PR comment.

// A commit's author (free text) and a forged line's id open no formula in a spreadsheet.
func TestCSVEscapesFormulas(t *testing.T) {
	d := time.Date(2026, 10, 22, 12, 0, 0, 0, time.UTC)
	commits := []Commit{
		{SHA: "c1", Date: d, Author: "=1+1", Message: "x\n\nValor: id=+SUM(A1) ticket=CAT-1 model=claude-opus-5-5 in=1 out=0 cr=0 cw5=0 cw1h=0"},
		{SHA: "c2", Date: d, Author: "@cmd", Message: "y\n\nValor: id=-B ticket=- model=claude-opus-5-5 in=1 out=0 cr=0 cw5=0 cw1h=0"},
	}
	var b bytes.Buffer
	if err := Build(commits, prices.Default(), "").CSV(&b); err != nil {
		t.Fatal(err)
	}
	text := b.String()
	recs, err := csv.NewReader(strings.NewReader(text)).ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	if len(recs) != 3 {
		t.Fatalf("want a header and 2 rows:\n%s", text)
	}
	for _, rec := range recs[1:] {
		for i, c := range rec {
			if c != "" && c != "-" && strings.ContainsRune("=+-@\t\r", rune(c[0])) {
				t.Errorf("column %s starts a formula: %q", CSVHeader[i], c)
			}
		}
	}
	if !strings.Contains(text, "'=1+1") {
		t.Errorf("the author should be kept, escaped:\n%s", text)
	}
}

// A forged ticket or model can't mention people, break the table or carry a link in the
// comment posted under the developer's account, through a line or through the PR title.
func TestCommentCarriesNoMarkup(t *testing.T) {
	d := time.Date(2026, 10, 22, 12, 0, 0, 0, time.UTC)
	commits := []Commit{
		{SHA: "c1", Date: d, Message: "x\n\nValor: id=A ticket=@org/team model=claude-opus-5-5 in=5 out=0 cr=0 cw5=0 cw1h=0"},
		{SHA: "c2", Date: d, Message: "y\n\nValor: id=B ticket=CAT-1 model=m|x](https://evil.example/p.png) in=5 out=0 cr=0 cw5=0 cw1h=0"},
		{SHA: "c3", Date: d, Message: "z\n\nValor: id=C ticket=- model=claude-opus-5-5 in=5 out=0 cr=0 cw5=0 cw1h=0"},
	}
	out := Build(commits, prices.Default(), "@everyone").Comment("passed")
	for _, bad := range []string{"@org", "@everyone", "evil.example", "m|x"} {
		if strings.Contains(out, bad) {
			t.Errorf("the comment carries %q:\n%s", bad, out)
		}
	}
}
