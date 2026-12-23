// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/OneDro1d/onedroid-indie/internal/claimcheck"
	"github.com/OneDro1d/onedroid-indie/internal/recorder"
)

// The witness's mechanical checks (quote.in-source, tests.pass) never read the claim's words. What a person reads must say
// what was checked, and never that the witness supports the claim.

func mixedAnswers() turnAudit {
	row := func(id, text, mark string, r *remoteInfo) auditLine {
		return auditLine{Source: "block", ID: id, Text: text, Mark: mark, Remote: r}
	}
	return turnAudit{Lines: []auditLine{
		row("C-001", "The preview refuses an anonymous visitor with a redirect", markGreen,
			&remoteInfo{Outcome: "SUPPORTED", Finding: "quote-found", Method: quoteInSourceMethod, Quote: "302", RecordID: "rq1", Credits: 1}),
		row("C-002", "Reverse reverses its argument", markGreen,
			&remoteInfo{Outcome: "SUPPORTED", Finding: "judged-supports", RecordID: "rj1", Credits: 11}),
		row("C-003", "The page names the film", markGreen,
			&remoteInfo{Outcome: "NOT_SUPPORTED", Finding: "quote-absent", Method: quoteInSourceMethod, Quote: "the film", RecordID: "rq2", Credits: 1}),
		row("C-004", "The parser is complete", markOrange,
			&remoteInfo{Outcome: "SUPPORTED", Finding: "tests-passed", Method: testsPassMethod, RecordID: "rt1", Credits: 1}),
		row("C-005", "The parser tests pass", markGreen,
			&remoteInfo{Outcome: "NOT_SUPPORTED", Finding: "tests-failed", Method: testsPassMethod, Failing: []string{"TestQuotes"}, Credits: 1}),
	}}
}

func TestFooterSaysWhatAMechanicalCheckFound(t *testing.T) {
	got := footerText(mixedAnswers())
	for _, want := range []string{
		"A line about a cited output or test log says what that holds, not that the claim is true.\n\n",
		"C-001** The preview refuses an anonymous visitor with a redirect\n  - witness: the cited output contains `302`; the claim itself was not judged (quote.in-source)\n  - record: `rq1`\n",
		"C-002** Reverse reverses its argument\n  - witness: SUPPORTED (judged-supports)\n  - record: `rj1`\n",
		"C-003** The page names the film\n  - witness: the cited output does not contain `the film`; the claim itself was not judged (quote.in-source)\n",
		"C-004** The parser is complete\n  - witness: the cited test log shows that the tests passed; the claim itself was not judged (tests.pass)\n",
		"C-005** The parser tests pass\n  - witness: the cited test log shows failing tests, not a pass; the claim itself was not judged (tests.pass, failing: TestQuotes)\n",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("the footer lacks:\n%s\ngot:\n%s", want, got)
		}
	}
	if n := strings.Count(got, "SUPPORTED"); n != 1 {
		t.Errorf("SUPPORTED stands %d times, want once, for the judged claim:\n%s", n, got)
	}
}

func TestTurnEndCountsKeepMechanicalChecksApart(t *testing.T) {
	const counts = "1 supported, 1 quote found, 1 test log as claimed, 0 not supported, 1 quote not found, 1 test log not as claimed, 0 cannot witness"
	if got, want := witnessedLine("release", "gh release create v0.7.0", mixedAnswers()), "witnessed (release: gh release create v0.7.0): "+counts+"; 15 credits"; got != want {
		t.Errorf("turn-end line\n got %s\nwant %s", got, want)
	}
	sum := mixedAnswers().remoteSummary()
	want := "Claim witness: 1 SUPPORTED, 1 quote found, 1 test log as claimed, 1 quote not found, 1 test log not as claimed; 15 credits. " +
		"Differences from Indie's marks: C-003 (Indie 🟢, quote not found); C-005 (Indie 🟢, test log not as claimed)"
	if sum != want {
		t.Errorf("summary\n got %s\nwant %s", sum, want)
	}
	rec := checkedRecord(mixedAnswers())
	if want := "checked=5 supported=1 not_supported=0 cannot_witness=0 credits=15 quotes_found=1 quotes_absent=1 tests_as_claimed=1 tests_not_as_claimed=1"; rec != want {
		t.Errorf("saved word\n got %s\nwant %s", rec, want)
	}
}

// With judged answers only, every line reads as it always did.
func TestJudgedAnswersReadAsBefore(t *testing.T) {
	a := mixedAnswers()
	a.Lines = a.Lines[1:2]
	if got, want := witnessedLine("document", "Write guide.md", a), "witnessed (document: Write guide.md): 1 supported, 0 not supported, 0 cannot witness; 11 credits"; got != want {
		t.Errorf("got %s\nwant %s", got, want)
	}
	if got, want := checkedRecord(a), "checked=1 supported=1 not_supported=0 cannot_witness=0 credits=11"; got != want {
		t.Errorf("got %s\nwant %s", got, want)
	}
	if got, want := a.remoteSummary(), "Claim witness: 1 SUPPORTED; 11 credits"; got != want {
		t.Errorf("got %s\nwant %s", got, want)
	}
}

// An answer saved before the quote was kept has none: the line says what was checked without it.
func TestAnOldQuoteAnswerReadsWithoutItsQuote(t *testing.T) {
	var r remoteInfo
	if err := json.Unmarshal([]byte(`{"outcome":"SUPPORTED","finding":"quote-found","method":"quote.in-source","cached":true}`), &r); err != nil {
		t.Fatal(err)
	}
	if got, want := r.text(), "witness: the cited output contains the quote; the claim itself was not judged (quote.in-source, cached)"; got != want {
		t.Errorf("got %s\nwant %s", got, want)
	}
}

// What the witness could not read is said as before, and what goes back to the agent says what was checked too.
func TestMechanicalAnswersElsewhere(t *testing.T) {
	r := remoteInfo{Outcome: "CANNOT_WITNESS", Reason: "unreadable", Method: testsPassMethod}
	if got, want := r.text(), "witness: CANNOT WITNESS (unreadable, tests.pass)"; got != want {
		t.Errorf("got %s\nwant %s", got, want)
	}
	back := witnessReason(mixedAnswers().Lines[2].Remote)
	if want := `Claim witness: the cited output does not contain "the film"; the claim itself was not judged (quote.in-source).`; back != want {
		t.Errorf("sent back\n got %s\nwant %s", back, want)
	}
	expectFail := remoteInfo{Outcome: "SUPPORTED", Finding: "tests-failed", Method: testsPassMethod}
	if got, want := expectFail.text(), "witness: the cited test log shows failing tests; the claim itself was not judged (tests.pass)"; got != want {
		t.Errorf("got %s\nwant %s", got, want)
	}
	expectFail.Outcome, expectFail.Finding = "NOT_SUPPORTED", "tests-passed"
	if got, want := expectFail.text(), "witness: the cited test log shows that the tests passed, not a failure; the claim itself was not judged (tests.pass)"; got != want {
		t.Errorf("got %s\nwant %s", got, want)
	}
}

// The quote kept beside the answer is one line, cut to 120 characters, with the registered keys taken out.
func TestTheKeptQuoteIsOneShortCleanLine(t *testing.T) {
	hide := func(s string) string { return strings.ReplaceAll(s, "KEY1", "[key]") }
	mk := func(method, q string) claimcheck.Claim {
		return claimcheck.Claim{Method: method, Params: map[string]any{"quote": q}}
	}
	if got, want := sentQuote(mk(quoteInSourceMethod, "a KEY1\n\tb"), hide), "a [key] b"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
	if got, want := sentQuote(mk(quoteInSourceMethod, strings.Repeat("é", 121)), hide), strings.Repeat("é", 119)+"…"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
	if got := sentQuote(mk("judge.supports", "x"), hide); got != "" {
		t.Errorf("another method's claim gave a quote: %q", got)
	}
}

// A cached answer shows the quote too.
func TestACachedQuoteAnswerShowsItsQuote(t *testing.T) {
	out := "status 302\n"
	f := &rcFake{reply: func(c rcCall) rcReply { return rcTestsAnswer("SUPPORTED", "quote-found", "quote-found", nil) }}
	dir, tp, _ := rcStart(t, f, []auditCall{{id: "toolu_q1", cmd: quoteCmd, out: out}}, "show")
	row := block(quoteRowText("C-001", `"302"`, quoteCmd, sha(out)))
	stopWith(t, dir, tp, row)
	m := stopWith(t, dir, tp, row)["systemMessage"]
	if n := len(f.claimCalls()); n != 1 {
		t.Fatalf("%d claims sent, want 1: the second answer is the cached one", n)
	}
	if want := `the cited output contains "302"; the claim itself was not judged (quote.in-source, cached)`; !strings.Contains(m, want) {
		t.Errorf("message lacks %s:\n%s", want, m)
	}
}

// Nothing in a quote ends its code span in the footer.
func TestCodeSpanHoldsAnyQuote(t *testing.T) {
	for q, want := range map[string]string{"": "", "302": "`302`", "a`b": "`` a`b ``", "```x``": "```` ```x`` ````"} {
		if got := codeSpan(q); got != want {
			t.Errorf("codeSpan(%q) = %q, want %q", q, got, want)
		}
	}
}

// The saved audit's kept quote is scrubbed as the rest of the answer is.
func TestTheSavedQuoteIsScrubbed(t *testing.T) {
	secret := "ghp_" + strings.Repeat("a1B2c3", 6)
	a := turnAudit{Lines: []auditLine{{Source: "block", ID: "C-001", Remote: &remoteInfo{Outcome: "SUPPORTED", Method: quoteInSourceMethod, Quote: "token " + secret}}}}
	if got := scrubAudit(recorder.Store{Dir: t.TempDir()}, a).Lines[0].Remote.Quote; strings.Contains(got, secret) || !strings.HasPrefix(got, "token ") {
		t.Errorf("the saved quote is %q", got)
	}
}
