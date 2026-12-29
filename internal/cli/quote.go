// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"encoding/json"
	"strings"

	"github.com/OneDro1d/onedroid-indie/internal/claimcheck"
	"github.com/OneDro1d/onedroid-indie/internal/claims"
	"github.com/OneDro1d/onedroid-indie/internal/verdict"
)

// The optional row field `quote` says the output a command or test pointer cites holds that exact text. The witness has a
// mechanical method for it, quote.in-source 1 (1 credit, no model: quote-found, quote-absent, or unreadable). The kit
// checks the same thing locally, under the witness's matching rule: both texts canon/1-normalised (line breaks unified,
// runs of spaces and tabs folded to one space, lines trimmed, empty lines dropped; NFKC, quotes and dashes unified), case
// kept, a line break counting as a space, then a plain substring.

const quoteInSourceMethod = "quote.in-source"

var quoteUnify = strings.NewReplacer(
	"‘", "'", "’", "'", "‚", "'", "‛", "'",
	"“", `"`, "”", `"`, "„", `"`, "‟", `"`,
	"‐", "-", "‑", "-", "‒", "-", "–", "-", "—", "-", "―", "-", "−", "-",
	" ", " ", " ", " ", " ", " ", " ", " ", " ", " ", " ", " ",
)

// quoteCanon is s as the matching rule reads it: canon-style lines joined by one space. ascii is whether s was printable
// ASCII plus white space, the text the kit can canonicalise exactly (NFKC changes nothing in it).
func quoteCanon(s string) (text string, ascii bool) {
	ascii = true
	for i := 0; i < len(s); i++ {
		if c := s[i]; c >= 0x80 {
			ascii = false
			break
		}
	}
	s = quoteUnify.Replace(strings.ReplaceAll(strings.ReplaceAll(s, "\r\n", "\n"), "\r", "\n"))
	var lines []string
	for _, line := range strings.Split(s, "\n") {
		if line = strings.TrimSpace(reInlineWS.ReplaceAllString(line, " ")); line != "" {
			lines = append(lines, line)
		}
	}
	return strings.Join(lines, " "), ascii
}

// quoteIn says whether out contains quote under the witness's rule. found is true when it does. When it does not, sure says
// whether the kit may rely on that: with any text outside ASCII the kit cannot apply NFKC exactly, so a miss there is
// not a finding (sure false) and the caller neither marks the row red nor routes it to quote.in-source.
func quoteIn(out, quote string) (found, sure bool) {
	o, oa := quoteCanon(out)
	q, qa := quoteCanon(quote)
	if q != "" && strings.Contains(o, q) {
		return true, true
	}
	return false, oa && qa
}

// quoteOutputs are the recorded outputs the row's command and test pointers cite (the ones whose output_sha256 matches),
// in pointer order, not redacted.
func quoteOutputs(row claims.Checked, entries []recordEntry, upTo int64, dir string, outs map[string]verdict.CallOutput) []string {
	var res []string
	for _, raw := range row.Evidence {
		var p pointer
		if json.Unmarshal(raw, &p) != nil || (p.Command == "" && p.Test == "") {
			continue
		}
		if out, ok := recordedOutput(p, entries, upTo, dir, outs); ok {
			res = append(res, out)
		}
	}
	return res
}

// quoteMark is the audit's verdict on a row's quote: disproven only when at least one cited output was found and none of
// them holds the quote, and the kit is sure of that. Anything else leaves the pointers' mark as it is: a quote that is
// found never makes a row better, and a hash that matches no output (nothing to look in) is the pointers' business.
func quoteMark(row claims.Checked, entries []recordEntry, upTo int64, dir string, outs map[string]verdict.CallOutput) (disproven bool) {
	q := row.QuoteValue()
	if q == "" {
		return false
	}
	found := quoteOutputs(row, entries, upTo, dir, outs)
	if len(found) == 0 {
		return false
	}
	for _, out := range found {
		if in, sure := quoteIn(out, q); in || !sure {
			return false
		}
	}
	return true
}

// quoteClaim is the quote.in-source claim for a row with a quote, or nil when no output it cites can go there. It walks the
// row's command and test output pointers in order and takes the first whose recorded output, redacted as every evidence
// item is, is at most remoteMaxBytes and still holds the quote: so what is sent is exactly what the witness will find the
// quote in, and the quote is never sent without bytes that hold it (a quote that sat only in redacted text falls back to
// judge.supports, which never sees it).
//
// The claim is the witness's own form for it (verified at claim_witness 47923d2): method quote.in-source 1, params
// {"quote": q} and nothing else, assertion true, no statement (a mechanical method refuses one), and the output as the one
// evidence item in the slot source.
func quoteClaim(row claims.Checked, entries []recordEntry, upTo int64, dir string, outs map[string]verdict.CallOutput, red func(string) string) *claimcheck.Claim {
	q := row.QuoteValue()
	if q == "" {
		return nil
	}
	for _, raw := range row.Evidence {
		var p pointer
		if json.Unmarshal(raw, &p) != nil || (p.Command == "" && p.Test == "") {
			continue
		}
		out, ok := recordedOutput(p, entries, upTo, dir, outs)
		if !ok || len(out) > 4*remoteMaxBytes {
			continue
		}
		text := red(out)
		if len(text) > remoteMaxBytes {
			continue
		}
		if in, _ := quoteIn(text, q); !in {
			continue
		}
		name := red(p.Test)
		if p.Command != "" {
			name = red(p.Command)
		}
		return &claimcheck.Claim{Method: quoteInSourceMethod, MethodMajor: 1, Params: map[string]any{"quote": q}, Assertion: true,
			Evidence: []claimcheck.Evidence{{Slot: "source", Name: shorten(name, 80), MediaType: "text/plain", Bytes: []byte(text)}}}
	}
	return nil
}
