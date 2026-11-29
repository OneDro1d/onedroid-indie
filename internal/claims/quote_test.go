// SPDX-License-Identifier: Apache-2.0

package claims

import (
	"strings"
	"testing"
)

// `quote` is an optional row field: the exact text the cited command or test output should contain. It is allowed only
// as a JSON string of 1 to 4000 characters, on a row with a command or test output pointer and no expect, and is never
// inferred from the row's text.

func quoteRow(quote, evidence string) string {
	return `{"id":"C-001","text":"the digest is printed","kind":"figure","quote":` + quote + `,"evidence":[` + evidence + `]}`
}

func TestQuoteOnAnOutputPointerIsValid(t *testing.T) {
	for _, ptr := range []string{cmdPointer, testPointer, filePointer + "," + cmdPointer, recPointer + "," + testPointer} {
		row := quoteRow(`"abc123 def"`, ptr)
		if ps := problemsOf(row); len(ps) != 0 {
			t.Errorf("%s: problems %v", row, ps)
		}
		if b := Find("```onedroid-claims\n" + row + "\n```"); b.Valid != 1 || len(b.Problems) != 0 {
			t.Errorf("Find %s: %+v", row, b)
		}
		rows := Rows(row)
		if len(rows) != 1 || rows[0].QuoteValue() != "abc123 def" {
			t.Errorf("QuoteValue of %s: %+v", row, rows)
		}
	}
}

func TestQuoteAtTheLimitsIsValid(t *testing.T) {
	for _, q := range []string{"x", strings.Repeat("é", 4000)} {
		row := quoteRow(`"`+q+`"`, cmdPointer)
		if ps := problemsOf(row); len(ps) != 0 {
			t.Errorf("a quote of %d characters: problems %v", len([]rune(q)), ps)
		}
	}
}

func TestQuoteThatIsNotAGoodStringIsAProblem(t *testing.T) {
	for _, q := range []string{`1`, `null`, `true`, `["a"]`, `{"a":1}`, `""`, `"` + strings.Repeat("a", 4001) + `"`, `"` + strings.Repeat("é", 4001) + `"`} {
		row := quoteRow(q, cmdPointer)
		ps := problemsOf(row)
		if len(ps) != 1 || !strings.Contains(ps[0], "quote") || !strings.Contains(ps[0], "1 to 4000") {
			t.Errorf("quote %.30s: problems %v", q, ps)
		}
		if b := Find("```onedroid-claims\n" + row + "\n```"); b.Valid != 0 || len(b.Problems) != 1 {
			t.Errorf("Find quote %.30s: %+v", q, b)
		}
		if rows := Rows(row); len(rows) == 1 && rows[0].QuoteValue() != "" {
			t.Errorf("QuoteValue of an invalid quote %.30s is %q, want empty", q, rows[0].QuoteValue())
		}
	}
}

func TestQuoteOnARowWithoutAnOutputPointerIsAProblem(t *testing.T) {
	for _, ptr := range []string{filePointer, recPointer, filePointer + "," + recPointer} {
		row := quoteRow(`"abc"`, ptr)
		ps := problemsOf(row)
		if len(ps) != 1 || !strings.Contains(ps[0], "quote needs a command or test output pointer") {
			t.Errorf("%s: problems %v", row, ps)
		}
	}
}

func TestQuoteTogetherWithExpectIsAProblem(t *testing.T) {
	row := `{"id":"C-001","text":"x","kind":"process","expect":"pass","quote":"ok","evidence":[` + cmdPointer + `]}`
	ps := problemsOf(row)
	if len(ps) != 1 || !strings.Contains(ps[0], "quote and expect") {
		t.Errorf("problems %v", ps)
	}
}

func TestRowWithoutQuoteHasNone(t *testing.T) {
	rows := Rows(expectRow(`"pass"`, cmdPointer))
	if len(rows) != 1 || rows[0].QuoteValue() != "" {
		t.Errorf("rows %+v", rows)
	}
}
