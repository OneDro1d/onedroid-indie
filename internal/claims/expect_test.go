// SPDX-License-Identifier: Apache-2.0

package claims

import (
	"strings"
	"testing"
)

// `expect` is an optional row field, "pass" or "fail": the row says what the test output it cites should show, so the
// remote check sends it to the witness's tests.pass instead of judge.supports. It is allowed only on a row that has a
// command or test output pointer, and is never inferred from the row's text.

func expectRow(expect, evidence string) string {
	return `{"id":"C-001","text":"the tests pass","kind":"process","expect":` + expect + `,"evidence":[` + evidence + `]}`
}

const (
	cmdPointer  = `{"command":"go test -json ./...","output_sha256":"` + hex64 + `"}`
	testPointer = `{"test":"TestX","output_sha256":"` + hex64 + `"}`
	filePointer = `{"file":"a.go","line":3}`
	recPointer  = `{"record":"s1#12"}`
)

func problemsOf(row string) []string {
	rows := CheckedRows(row)
	if len(rows) != 1 {
		return []string{"row not read at all"}
	}
	return rows[0].Problems
}

func TestExpectPassOrFailOnAnOutputPointerIsValid(t *testing.T) {
	for _, e := range []string{`"pass"`, `"fail"`} {
		for _, ptr := range []string{cmdPointer, testPointer, filePointer + "," + cmdPointer, recPointer + "," + testPointer} {
			row := expectRow(e, ptr)
			if ps := problemsOf(row); len(ps) != 0 {
				t.Errorf("%s: problems %v", row, ps)
			}
			if b := Find("```onedroid-claims\n" + row + "\n```"); b.Valid != 1 || len(b.Problems) != 0 {
				t.Errorf("Find %s: %+v", row, b)
			}
		}
	}
}

func TestExpectOnARowWithoutAnOutputPointerIsAProblem(t *testing.T) {
	for _, ptr := range []string{filePointer, recPointer, filePointer + "," + recPointer} {
		row := expectRow(`"pass"`, ptr)
		ps := problemsOf(row)
		if len(ps) != 1 || !strings.Contains(ps[0], "expect needs a command or test output pointer") {
			t.Errorf("%s: problems %v", row, ps)
		}
		if b := Find("```onedroid-claims\n" + row + "\n```"); b.Valid != 0 || len(b.Problems) != 1 {
			t.Errorf("Find %s: %+v", row, b)
		}
	}
}

func TestExpectAnythingElseIsAProblem(t *testing.T) {
	for _, e := range []string{`"maybe"`, `"PASS"`, `"Pass"`, `""`, `"pass "`, `true`, `1`, `null`, `["pass"]`, `{}`} {
		row := expectRow(e, cmdPointer)
		ps := problemsOf(row)
		if len(ps) != 1 || !strings.Contains(ps[0], "expect") || !strings.Contains(ps[0], `"pass" or "fail"`) {
			t.Errorf("expect %s: problems %v", e, ps)
		}
		if b := Find("```onedroid-claims\n" + row + "\n```"); b.Valid != 0 {
			t.Errorf("expect %s counted valid: %+v", e, b)
		}
	}
}

// A row with a bad expect is still a row: it is not dropped from the rows a reader sees, so the audit's lines and the
// witness's rows keep their count.
func TestARowWithABadExpectIsStillRead(t *testing.T) {
	for _, e := range []string{`"maybe"`, `5`, `null`, `[1]`} {
		row := expectRow(e, cmdPointer)
		if n := len(CheckedRows(row)); n != 1 {
			t.Errorf("expect %s: CheckedRows returned %d rows", e, n)
		}
		if n := len(Rows(row)); n != 1 {
			t.Errorf("expect %s: Rows returned %d rows", e, n)
		}
	}
}

func TestNoExpectRowIsStillValid(t *testing.T) {
	row := `{"id":"C-001","text":"the tests pass","kind":"process","evidence":[` + filePointer + `]}`
	if ps := problemsOf(row); len(ps) != 0 {
		t.Errorf("problems %v", ps)
	}
}

// An unknown field is still refused; only expect was added.
func TestOtherUnknownFieldsAreStillRefused(t *testing.T) {
	row := `{"id":"C-001","text":"x","kind":"process","expects":"pass","evidence":[` + cmdPointer + `]}`
	if ps := problemsOf(row); len(ps) != 1 || !strings.Contains(ps[0], "unknown field") {
		t.Errorf("problems %v", ps)
	}
}
