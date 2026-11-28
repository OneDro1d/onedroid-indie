// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"strings"
	"testing"
)

// Round 3 (K): an EVIDENCED decision on a command pointer whose best match is a caveat is warned and noted.

func TestEvidencedOnACaveatMatchIsWarnedAndNoted(t *testing.T) {
	for _, ran := range []string{"go test ./... -run X", "timeout 60 go test ./...", "if x; then go test ./...; fi", "export A=1; go test ./..."} {
		chainSetup(t, []string{ran}, []string{"go test ./..."}, false)
		code, out, errs := decide(t, evidencedRow)
		if code != 0 {
			t.Fatalf("%q: %d %s %s", ran, code, errs, out)
		}
		if !strings.Contains(out, "Warning") || !strings.Contains(out, "C-001") || !strings.Contains(out, "does not prove") {
			t.Errorf("%q: no warning on stdout:\n%s", ran, out)
		}
		w := witnessFile(t)
		if !strings.Contains(w, "does not prove it ran as claimed") {
			t.Errorf("%q: the note does not say so:\n%s", ran, w)
		}
	}
}

func TestEvidencedNoteNamesTheCaveat(t *testing.T) {
	chainSetup(t, []string{"go test ./... -run X"}, []string{"go test ./..."}, false)
	if code, out, errs := decide(t, evidencedRow); code != 0 {
		t.Fatalf("%d %s %s", code, errs, out)
	}
	if w := witnessFile(t); !strings.Contains(w, "-run X") {
		t.Errorf("the caveat is not named:\n%s", w)
	}
}

func TestEvidencedOnAPlainMatchIsNotWarned(t *testing.T) {
	chainSetup(t, []string{"go test ./..."}, []string{"go test ./..."}, false)
	code, out, errs := decide(t, evidencedRow)
	if code != 0 {
		t.Fatalf("%d %s %s", code, errs, out)
	}
	if strings.Contains(out, "Warning") || strings.Contains(witnessFile(t), "does not prove") {
		t.Errorf("a plain match was warned:\n%s", out)
	}
}

// One plain call among the caveat ones: the best match is plain.
func TestEvidencedWithAPlainCallAmongCaveatsIsNotWarned(t *testing.T) {
	chainSetup(t, []string{"go test ./... -run X", "go test ./..."}, []string{"go test ./..."}, false)
	code, out, errs := decide(t, evidencedRow)
	if code != 0 {
		t.Fatalf("%d %s %s", code, errs, out)
	}
	if strings.Contains(out, "Warning") {
		t.Errorf("%s", out)
	}
}
