// SPDX-License-Identifier: Apache-2.0

// Package witnessline is how the claim witness's answers read to a person, for the turn end, the footer and the dashboard.
//
// Two of the witness's checks run no model and never see the claim's words: quote.in-source looks for a text in an output,
// tests.pass reads a test log. Their yes is about that output, not about the claim. So their line says what was found, and
// the counts keep them apart from the claims the witness judged.
package witnessline

import (
	"fmt"
	"strings"
)

const (
	QuoteInSource = "quote.in-source"
	TestsPass     = "tests.pass"

	supported    = "SUPPORTED"
	notSupported = "NOT_SUPPORTED"
	cannot       = "CANNOT_WITNESS"

	notJudged = "; the claim itself was not judged"
)

// Found says what a mechanical check found, or "" for an answer that is not one: a judged claim, or a check that could not
// be made. quote is the quote as it is to be shown, with its marks; "" when it is not known.
func Found(method, outcome, finding, quote string) string {
	yes := outcome == supported
	if !yes && outcome != notSupported {
		return ""
	}
	switch method {
	case QuoteInSource:
		if quote == "" {
			quote = "the quote"
		}
		if yes {
			return "the cited output contains " + quote + notJudged
		}
		return "the cited output does not contain " + quote + notJudged
	case TestsPass:
		switch {
		case finding == "tests-passed" && yes:
			return "the cited test log shows that the tests passed" + notJudged
		case finding == "tests-passed":
			return "the cited test log shows that the tests passed, not a failure" + notJudged
		case finding == "tests-failed" && yes:
			return "the cited test log shows failing tests" + notJudged
		case finding == "tests-failed":
			return "the cited test log shows failing tests, not a pass" + notJudged
		case yes:
			return "the cited test log shows what the row expects" + notJudged
		}
		return "the cited test log does not show what the row expects" + notJudged
	}
	return ""
}

// Counts are a turn's answers. Supported, NotSupported and Cannot are about claims; the others about an output.
type Counts struct {
	Supported, NotSupported, Cannot int
	QuotesFound, QuotesAbsent       int
	TestsAs, TestsNotAs             int // a test log that shows what the row expects, or does not
}

// Add counts one answer. An answer that could not be given counts as that, whatever the check.
func (c *Counts) Add(method, outcome string) {
	n := map[string]*int{supported: &c.Supported, notSupported: &c.NotSupported, cannot: &c.Cannot}
	switch method {
	case QuoteInSource:
		n[supported], n[notSupported] = &c.QuotesFound, &c.QuotesAbsent
	case TestsPass:
		n[supported], n[notSupported] = &c.TestsAs, &c.TestsNotAs
	}
	if p := n[outcome]; p != nil {
		*p++
	}
}

// Answered is how many answers were counted.
func (c Counts) Answered() int {
	return c.Supported + c.NotSupported + c.Cannot + c.QuotesFound + c.QuotesAbsent + c.TestsAs + c.TestsNotAs
}

// Kind names one mechanical answer as the counts do: "quote not found", "test log not as claimed"; "" for any other.
func Kind(method, outcome string) string {
	var c Counts
	c.Add(method, outcome)
	for _, p := range append(c.good(), c.bad()...) {
		return strings.TrimPrefix(p, "1 ")
	}
	return ""
}

func (c Counts) good() []string {
	return present(c.QuotesFound, "quote found", "quotes found", c.TestsAs, "test log as claimed", "test logs as claimed")
}

func (c Counts) bad() []string {
	return present(c.QuotesAbsent, "quote not found", "quotes not found", c.TestsNotAs, "test log not as claimed", "test logs not as claimed")
}

func present(quotes int, quote, manyQuotes string, logs int, log, manyLogs string) []string {
	var out []string
	add := func(n int, one, many string) {
		switch {
		case n == 1:
			out = append(out, "1 "+one)
		case n > 1:
			out = append(out, fmt.Sprintf("%d %s", n, many))
		}
	}
	add(quotes, quote, manyQuotes)
	add(logs, log, manyLogs)
	return out
}

// Line is "2 supported, 1 quote found, 0 not supported, 0 cannot witness": the claims always, the outputs when there are any.
func (c Counts) Line() string {
	parts := append([]string{fmt.Sprintf("%d supported", c.Supported)}, c.good()...)
	parts = append(parts, fmt.Sprintf("%d not supported", c.NotSupported))
	parts = append(parts, c.bad()...)
	return strings.Join(append(parts, fmt.Sprintf("%d cannot witness", c.Cannot)), ", ")
}

// Summary is Line in the words of the end-of-audit line, without what did not happen: "2 SUPPORTED, 1 quote found".
func (c Counts) Summary() string {
	var parts []string
	add := func(n int, name string) {
		if n > 0 {
			parts = append(parts, fmt.Sprintf("%d %s", n, name))
		}
	}
	add(c.Supported, "SUPPORTED")
	parts = append(parts, c.good()...)
	add(c.NotSupported, "NOT SUPPORTED")
	parts = append(parts, c.bad()...)
	add(c.Cannot, "CANNOT WITNESS")
	return strings.Join(parts, ", ")
}

// Word is the counts as the saved turn audit keeps them. The first five fields are those of every audit; the others are
// written only when a mechanical check answered.
func (c Counts) Word(credits int) string {
	s := fmt.Sprintf("checked=%d supported=%d not_supported=%d cannot_witness=%d credits=%d", c.Answered(), c.Supported, c.NotSupported, c.Cannot, credits)
	if c.QuotesFound+c.QuotesAbsent+c.TestsAs+c.TestsNotAs > 0 {
		s += fmt.Sprintf(" quotes_found=%d quotes_absent=%d tests_as_claimed=%d tests_not_as_claimed=%d", c.QuotesFound, c.QuotesAbsent, c.TestsAs, c.TestsNotAs)
	}
	return s
}

// ReadWord reads a saved word's first five fields; ok is false for any other text. A word saved before v0.6.35 counted
// what the mechanical checks found as supported and not supported claims.
func ReadWord(w string) (c Counts, credits int, ok bool) {
	var checked int
	n, _ := fmt.Sscanf(w, "checked=%d supported=%d not_supported=%d cannot_witness=%d credits=%d", &checked, &c.Supported, &c.NotSupported, &c.Cannot, &credits)
	return c, credits, n == 5
}
