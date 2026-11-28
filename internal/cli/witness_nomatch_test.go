// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"strings"
	"testing"
)

// Round 2 of the review of PR #102: `witness --decisions` signed EVIDENCED on a command pointer that matched nothing in
// the record, with a method text that said the kit had shown the pointer. It now warns, says so inside the signed
// note, and the default method does not imply the kit checked a pointer it did not match.

const noMatchStatement = "the kit found no matching record entry"

func TestDecisionsEvidencedOnAPointerThatMatchedNothingIsWarnedAndNoted(t *testing.T) {
	chainSetup(t, []string{"echo go test ./..."}, []string{"go test ./..."}, false)
	code, out, errs := decide(t, evidencedRow)
	if code != 0 {
		t.Fatalf("%d %s %s", code, errs, out)
	}
	if !strings.Contains(out, "Warning") || !strings.Contains(out, noMatchStatement) || !strings.Contains(out, "C-001") {
		t.Errorf("no warning on stdout:\n%s", out)
	}
	w := witnessFile(t)
	if !strings.Contains(w, noMatchStatement) {
		t.Errorf("the signed note does not say the kit matched nothing:\n%s", w)
	}
	if !strings.Contains(w, "found none") {
		t.Errorf("the default method still implies the kit checked the pointer:\n%s", w)
	}
}

func TestDecisionsEvidencedOnAMatchedPointerIsNotWarned(t *testing.T) {
	chainSetup(t, []string{"go test ./..."}, []string{"go test ./..."}, false)
	code, out, errs := decide(t, evidencedRow)
	if code != 0 {
		t.Fatalf("%d %s %s", code, errs, out)
	}
	if strings.Contains(out, "Warning") || strings.Contains(witnessFile(t), noMatchStatement) {
		t.Errorf("a warning for a pointer that matched:\n%s", out)
	}
}

// A pointer the record only holds as a note-worthy match (inside an if) is a match: it has its own note, not this one.
func TestDecisionsEvidencedOnAConditionalMatchIsNotCalledUnmatched(t *testing.T) {
	chainSetup(t, []string{"if x; then go test ./...; fi"}, []string{"go test ./..."}, false)
	_, out, _ := decide(t, evidencedRow)
	if strings.Contains(out, noMatchStatement) {
		t.Errorf("%s", out)
	}
}
