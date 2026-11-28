// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"strings"
	"testing"
)

// Round 4 (E4): a CONTRADICTED decision that rests on a command pointer (a counter pointer) whose match is a caveat, or
// that matched nothing, is warned and noted the same way an EVIDENCED one is: the signed note must not read as if the
// record proved the command ran as cited.

const contradictedRow = `{"id":"C-001","verdict":"CONTRADICTED","confidence":"high","on":{"proofs":[],"counter":[0]},"note":"it did not"}`

func TestContradictedOnACaveatMatchIsWarnedAndNoted(t *testing.T) {
	for _, ran := range []string{"go test ./... -run X", "timeout 60 go test ./...", "if x; then go test ./...; fi", "export A=1; go test ./..."} {
		chainSetup(t, []string{ran}, []string{"go test ./..."}, false)
		code, out, errs := decide(t, contradictedRow)
		if code != 0 {
			t.Fatalf("%q: %d %s %s", ran, code, errs, out)
		}
		if !strings.Contains(out, "Warning") || !strings.Contains(out, "C-001") || !strings.Contains(out, "does not prove") {
			t.Errorf("%q: no warning on stdout:\n%s", ran, out)
		}
		if w := witnessFile(t); !strings.Contains(w, "does not prove it ran as claimed") {
			t.Errorf("%q: the note does not say so:\n%s", ran, w)
		}
	}
}

func TestContradictedOnAPointerThatMatchedNothingIsWarnedAndNoted(t *testing.T) {
	chainSetup(t, []string{"echo go test ./..."}, []string{"go test ./..."}, false)
	code, out, errs := decide(t, contradictedRow)
	if code != 0 {
		t.Fatalf("%d %s %s", code, errs, out)
	}
	if !strings.Contains(out, "Warning") || !strings.Contains(out, noMatchStatement) || !strings.Contains(out, "C-001") {
		t.Errorf("no warning on stdout:\n%s", out)
	}
	if w := witnessFile(t); !strings.Contains(w, noMatchStatement) {
		t.Errorf("the signed note does not say the kit matched nothing:\n%s", w)
	}
}

func TestContradictedOnAPlainMatchIsNotWarned(t *testing.T) {
	chainSetup(t, []string{"go test ./..."}, []string{"go test ./..."}, false)
	code, out, errs := decide(t, contradictedRow)
	if code != 0 {
		t.Fatalf("%d %s %s", code, errs, out)
	}
	if strings.Contains(out, "Warning") || strings.Contains(witnessFile(t), "does not prove") || strings.Contains(witnessFile(t), noMatchStatement) {
		t.Errorf("a plain match was warned:\n%s", out)
	}
}
