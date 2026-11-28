// SPDX-License-Identifier: Apache-2.0

package claims

import (
	"strings"
	"testing"
)

// A `{…}}` line is not a valid claim (a line-by-line reader refuses it); two objects on one line
// are refused as before.
func TestTextAfterTheObjectIsRefused(t *testing.T) {
	for line, want := range map[string]string{
		good + "}":   "text after the claim object",
		good + "]":   "text after the claim object",
		good + " x":  "more than one JSON value on the line", // the decoder sees a next value starting
		good + good:  "more than one JSON value on the line",
		good + "   ": "",
		good + "\t":  "",
	} {
		b := Find("```onedroid-claims\n" + line + "\n```")
		got := strings.Join(b.Problems, " | ")
		if want == "" && (b.Valid != 1 || got != "") || want != "" && (b.Valid != 0 || !strings.Contains(got, want)) {
			t.Errorf("%q: valid %d problems %q, want %q", line, b.Valid, got, want)
		}
	}
}

// Find and Rows read the same rows. An unclosed object on line 1 swallows the lines after it into
// one spanned row; the witness is offered none of them, as Find counted none valid.
func TestFindAndRowsAgree(t *testing.T) {
	g2 := strings.Replace(good, "C-001", "C-002", 1)
	g3 := strings.Replace(good, "C-001", "C-003", 1)
	raw := "{\"id\":\"C-009\",\"text\":\"open\",\n" + g2 + "\n" + g3
	b := Find("```onedroid-claims\n" + raw + "\n```")
	if b.Rows != 1 || b.Valid != 0 {
		t.Fatalf("Find: rows %d valid %d %v", b.Rows, b.Valid, b.Problems)
	}
	if rs := Rows(raw); len(rs) != 0 {
		t.Fatalf("Rows offers %d claim(s) Find counted inside one broken object: %v", len(rs), rs)
	}
	// good rows around a spanned object are offered, the object is not
	raw = good + "\n{\"id\":\"C-002\",\n\"text\":\"t\",\"kind\":\"rule\",\"evidence\":[]}\n" + g3
	b = Find("```onedroid-claims\n" + raw + "\n```")
	rs := Rows(raw)
	if b.Rows != 3 || b.Valid != 2 || len(rs) != 2 || rs[0].ID != "C-001" || rs[1].ID != "C-003" {
		t.Fatalf("Find rows %d valid %d, Rows %v", b.Rows, b.Valid, rs)
	}
}
