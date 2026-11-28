// SPDX-License-Identifier: Apache-2.0

package recorder

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

// The eighth check of #28, its final report (F3/F4), G3: on darwin and windows the claims calls' files are not replaced in one step
// (claimsreplace_other.go: the old file is removed, the new one created and written in the held claims/), so a submit
// command killed in the middle of its write leaves <k>.submitted short. Raw rows cut at a line's end are rows too, and
// the Stop took them as what the turn submitted, though the command never said "received". The received rows are now
// kept in a JSON object (receivedRows, claimsubmit.go), which no part of parses, and takeSubmitted takes only that.

// twoRows are the rows a submit hands over in the tests below: two claims, so a cut at the first line's end is rows.
const twoRows = `{"id":"C-001","text":"first","kind":"other","evidence":[{"file":"a.go","line":1}]}` + "\n" +
	`{"id":"C-002","text":"second","kind":"other","evidence":[{"file":"a.go","line":2}]}`

// keptBytes returns what the submit command keeps at <k>.submitted for rows: a submit call kept (keepPending), then
// received (ReceiveSubmitted), in a store of its own. The tests use it rather than spelling the kept form out.
func keptBytes(t *testing.T, rows string) []byte {
	t.Helper()
	s := Store{Dir: t.TempDir()}
	keepPending(s, sess, rows, "", "toolu_kept")
	if r := ReceiveSubmitted(s, sess, rows, "", time.Minute); !r.OK {
		t.Fatalf("setup: the rows were not received: %+v", r)
	}
	b, err := os.ReadFile(submittedPath(s, sess))
	if err != nil {
		t.Fatalf("setup: no kept rows: %v", err)
	}
	return b
}

// TestTakeSubmittedNeverTakesAShortKeptFile: every prefix of a kept <k>.submitted (all lengths 0..n-1), as a write
// killed in the middle leaves it, is put at the name, and takeSubmitted takes none of them; the short file does not
// outlive that Stop. The whole file is taken, once, as the rows.
func TestTakeSubmittedNeverTakesAShortKeptFile(t *testing.T) {
	full := keptBytes(t, twoRows)
	s := Store{Dir: t.TempDir()}
	claims := filepath.Join(s.Dir, "claims")
	if err := os.MkdirAll(claims, 0o700); err != nil {
		t.Fatal(err)
	}
	p := submittedPath(s, sess)
	taken := 0
	for n := 0; n < len(full); n++ {
		if err := os.WriteFile(p, full[:n], 0o600); err != nil {
			t.Fatal(err)
		}
		if rows, ok := takeSubmitted(s, sess); ok {
			taken++
			if taken <= 5 {
				t.Errorf("takeSubmitted took the first %d of %d bytes of the kept file as rows: %q", n, len(full), rows)
			}
		}
		if _, err := os.Lstat(p); err == nil {
			t.Errorf("the short kept file (%d of %d bytes) outlived the Stop that refused it", n, len(full))
		}
	}
	if taken > 0 {
		t.Errorf("%d of the %d short kept files were taken as rows", taken, len(full))
	}
	if err := os.WriteFile(p, full, 0o600); err != nil {
		t.Fatal(err)
	}
	if rows, ok := takeSubmitted(s, sess); !ok || rows != twoRows {
		t.Fatalf("the whole kept file: takeSubmitted = %q, %t; want the rows", rows, ok)
	}
	if rows, ok := takeSubmitted(s, sess); ok {
		t.Errorf("a second takeSubmitted took the rows again: %q", rows)
	}
}
