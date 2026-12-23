// SPDX-License-Identifier: Apache-2.0

package ui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The dashboard says the same as the turn end: a found quote is not a supported claim, also in an audit saved before the
// counts were kept apart.
func TestDashboardKeepsMechanicalChecksApart(t *testing.T) {
	claims := `"claims":[
{"source":"block","id":"C-001","text":"refuses a visitor","mark":"🟢","remote":{"outcome":"SUPPORTED","finding":"quote-found","method":"quote.in-source","quote":"302"}},
{"source":"block","id":"C-002","text":"reverses","mark":"🟢","remote":{"outcome":"SUPPORTED","finding":"judged-supports"}},
{"source":"block","id":"C-003","text":"tests pass","mark":"🟢","remote":{"outcome":"NOT_SUPPORTED","finding":"tests-failed","method":"tests.pass","failing":["TestQuotes"]}}]`
	const want = "witness: 1 supported, 1 quote found, 0 not supported, 1 test log not as claimed, 0 cannot witness; 13 credits"
	for name, word := range map[string]string{
		"new": "checked=3 supported=1 not_supported=0 cannot_witness=0 credits=13 quotes_found=1 quotes_absent=0 tests_as_claimed=0 tests_not_as_claimed=1",
		"old": "checked=3 supported=2 not_supported=1 cannot_witness=0 credits=13",
	} {
		dir := t.TempDir()
		p := auditsPath(dir, "s1")
		if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
			t.Fatal(err)
		}
		line := strings.ReplaceAll(`{"sequence":7,"ts":"2026-12-23T05:00:00Z",`+claims+`,"witness":"`+word+`"}`, "\n", "")
		if err := os.WriteFile(p, []byte(line+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		got := readAudits(dir, "s1", 5, func(s string) string { return s })
		if len(got) != 1 || len(got[0].Lines) != 3 {
			t.Fatalf("%s: want one audit with three claims, got %+v", name, got)
		}
		if got[0].Witness != want {
			t.Errorf("%s: counts\n got %s\nwant %s", name, got[0].Witness, want)
		}
		if w := got[0].Lines[0].Witness; w != `witness: the cited output contains "302"; the claim itself was not judged (quote.in-source)` {
			t.Errorf("%s: quote row: %s", name, w)
		}
		if w := got[0].Lines[1].Witness; w != "witness: SUPPORTED (judged-supports)" {
			t.Errorf("%s: judged row: %s", name, w)
		}
		if l := got[0].Lines[2]; l.Witness != "witness: the cited test log shows failing tests, not a pass; the claim itself was not judged (tests.pass, failing: TestQuotes)" || !l.WitnessBad {
			t.Errorf("%s: test row: %s (bad %v)", name, l.Witness, l.WitnessBad)
		}
	}
}
