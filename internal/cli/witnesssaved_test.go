// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/OneDro1d/onedroid-indie/internal/recorder"
)

// `onedroid show` prints the saved word as the dashboard does, also for an audit saved by v0.6.34, whose word counted a
// found quote as a supported claim.
func TestShowReadsASavedWordAsTheDashboardDoes(t *testing.T) {
	claims := `"claims":[{"source":"block","id":"C-001","text":"a","mark":"🟢","remote":{"outcome":"SUPPORTED","finding":"quote-found","method":"quote.in-source"}},` +
		`{"source":"block","id":"C-002","text":"b","mark":"🟢","remote":{"outcome":"SUPPORTED","finding":"judged-supports"}},` +
		`{"source":"block","id":"C-003","text":"c","mark":"⚪","remote":{"note":"not sent: a promise, nothing to check yet"}}]`
	const want = "witness: 1 supported, 1 quote found, 0 not supported, 0 cannot witness; 12 credits"
	for name, word := range map[string]string{
		"v0.6.34": "checked=2 supported=2 not_supported=0 cannot_witness=0 credits=12",
		"now":     "checked=2 supported=1 not_supported=0 cannot_witness=0 credits=12 quotes_found=1 quotes_absent=0 tests_as_claimed=0 tests_not_as_claimed=0",
	} {
		s := recorder.Store{Dir: t.TempDir()}
		p := auditFile(s, "s1", ".jsonl")
		if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(`{"sequence":7,"ts":"2026-12-23T05:00:00Z",`+claims+`,"witness":"`+word+`"}`+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		ws := witnessWords(s, "s1")[7]
		if len(ws) != 1 || ws[0].Witness != want {
			t.Errorf("%s: got %+v\nwant %s", name, ws, want)
		}
	}
}

// What an Indie before v0.6.35 does with a word saved now: it reads the first five fields and drops the rest, so it shows
// the judged claims alone and never counts a quote as one.
func TestAnOlderIndieReadsANewWordWithoutTheQuotes(t *testing.T) {
	var checked, sup, not, cannot, credits int
	n, _ := fmt.Sscanf(checkedRecord(mixedAnswers()), "checked=%d supported=%d not_supported=%d cannot_witness=%d credits=%d", &checked, &sup, &not, &cannot, &credits)
	if n != 5 || checked != 5 || sup != 1 || not != 0 || cannot != 0 || credits != 15 {
		t.Errorf("fields %d: checked=%d supported=%d not_supported=%d cannot_witness=%d credits=%d", n, checked, sup, not, cannot, credits)
	}
}
