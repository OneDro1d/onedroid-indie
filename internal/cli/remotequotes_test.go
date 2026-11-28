// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/OneDro1d/onedroid-indie/internal/claimcheck"
)

// The witness's quote offsets index the evidence's canon/1 text (claim_witness/methods/canon.py: line breaks unified,
// tabs to spaces, runs of spaces folded, lines trimmed, empty lines dropped), not the raw bytes sent. Indented code
// differs from its canon/1 text, so a quote sliced from the raw bytes names the wrong span.
func TestRemoteQuotesIndexTheCanonicalText(t *testing.T) {
	raw := "package reverse\r\n\r\n// Reverse reverses s.\n\tfunc  Reverse(s string) string {\n\t\treturn s\n}\n"
	canon := "package reverse\n// Reverse reverses s.\nfunc Reverse(s string) string {\nreturn s\n}"
	want := "func Reverse(s string) string {"
	start := strings.Index(canon, want)
	j, _ := json.Marshal(map[string]any{"runs": []any{map[string]any{"quotes": []any{
		map[string]any{"source": 0, "start": start, "end": start + len(want)}}}}})
	res := claimcheck.Result{Judgment: j}
	c := claimcheck.Claim{Evidence: []claimcheck.Evidence{{Slot: "evidence", Name: "reverse.go", Bytes: []byte(raw)}}}
	got := remoteQuotes(res, c, func(s string) string { return s })
	if len(got) != 1 || got[0] != want {
		t.Fatalf("quotes %q, want [%q]", got, want)
	}
}

// Evidence with non-ASCII text: canon/1 applies NFKC, which the kit does not reproduce, so no quote is shown rather
// than a wrong one.
func TestRemoteQuotesSkipTextTheKitCannotCanonicalise(t *testing.T) {
	raw := "// Ｒｅｖｅｒｓｅ — reverses s\nfunc Reverse(s string) string { return s }\n"
	j, _ := json.Marshal(map[string]any{"runs": []any{map[string]any{"quotes": []any{
		map[string]any{"source": 0, "start": 0, "end": 10}}}}})
	c := claimcheck.Claim{Evidence: []claimcheck.Evidence{{Slot: "evidence", Name: "r.go", Bytes: []byte(raw)}}}
	if got := remoteQuotes(claimcheck.Result{Judgment: j}, c, func(s string) string { return s }); len(got) != 0 {
		t.Fatalf("quoted %q from text the kit cannot canonicalise", got)
	}
}

// A relative time becomes <reltime> in canon/1, which shifts every offset after it.
func TestRemoteQuotesFollowRelativeTimes(t *testing.T) {
	raw := "built 5 minutes ago\nok  example.com/r 0.01s\n"
	canon := "built <reltime>\nok example.com/r 0.01s"
	want := "ok example.com/r 0.01s"
	start := strings.Index(canon, want)
	j, _ := json.Marshal(map[string]any{"runs": []any{map[string]any{"quotes": []any{
		map[string]any{"source": 0, "start": start, "end": start + len(want)}}}}})
	c := claimcheck.Claim{Evidence: []claimcheck.Evidence{{Slot: "evidence", Name: "go test", Bytes: []byte(raw)}}}
	if got := remoteQuotes(claimcheck.Result{Judgment: j}, c, func(s string) string { return s }); len(got) != 1 || got[0] != want {
		t.Fatalf("quotes %q, want [%q]", got, want)
	}
}
