// SPDX-License-Identifier: Apache-2.0

package claims

import "testing"

func TestNoExpectIsUnchanged(t *testing.T) {
	row := `{"id":"C-001","text":"the tests pass","kind":"process","evidence":[` + filePointer + `]}`
	if ps := problemsOf(row); len(ps) != 0 {
		t.Errorf("problems %v", ps)
	}
	if rows := CheckedRows(row); rows[0].ExpectValue() != "" {
		t.Errorf("expect inferred: %q", rows[0].ExpectValue())
	}
}

func TestExpectIsReadFromTheRowAndNeverInferred(t *testing.T) {
	rows := CheckedRows(expectRow(`"fail"`, testPointer))
	if len(rows) != 1 || rows[0].ExpectValue() != "fail" {
		t.Fatalf("rows: %+v", rows)
	}
	// the text says tests pass; with no expect field nothing is inferred from it
	rows = CheckedRows(`{"id":"C-001","text":"all tests pass","kind":"process","evidence":[` + cmdPointer + `]}`)
	if rows[0].ExpectValue() != "" {
		t.Errorf("inferred %q from the text", rows[0].ExpectValue())
	}
	if rs := Rows(expectRow(`"pass"`, cmdPointer)); len(rs) != 1 || rs[0].ExpectValue() != "pass" {
		t.Errorf("Rows: %+v", rs)
	}
}

// A bad expect gives no value: only a valid "pass" or "fail" is ever read.
func TestABadExpectReadsAsNoValue(t *testing.T) {
	for _, e := range []string{`"maybe"`, `5`, `null`, `[1]`, `""`} {
		rows := CheckedRows(expectRow(e, cmdPointer))
		if len(rows) != 1 || rows[0].ExpectValue() != "" {
			t.Errorf("expect %s: value %q", e, rows[0].ExpectValue())
		}
	}
}
