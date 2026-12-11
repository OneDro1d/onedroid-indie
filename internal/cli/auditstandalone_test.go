// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The witness API guide (https://onedroid.ai/evidence/docs/claim-witness.md, lines 55, 57 and 61), audited on 9 Dec
// (run sla-pilot-witness-api-2026-12-09): each statement below went to judge.supports unchanged on 11 Dec.
const (
	guideL55 = "GET https://evidence.onedroid.ai/api/witness/price (no key needed) lists it"                                                                                                               // C-042: CANNOT_WITNESS
	guideL61 = "The ranked models a judged check can use (rank 1 first, with each one's kind, rank note and credits_per_run, the per-claim minimum) are read from that price list when you open this page" // C-061: CANNOT_WITNESS
	guideL57 = "the price list's seal line says what sealing costs today"                                                                                                                                  // C-053: NOT_SUPPORTED
)

func TestClaimStandsAloneOnTheWitnessGuide(t *testing.T) {
	for _, tc := range []struct{ claim, want string }{
		{guideL55, `ends a clause with "it"`},
		{guideL55 + ": a mechanical check over files costs 1 credit", `ends a clause with "it"`},
		{guideL61, `"that price list", "this page"`},
		{guideL61 + ":", `"that price list", "this page"`},
		// Limit: "the price list" names its referent with a definite noun phrase, which words alone cannot tell from one
		// the reader knows; this claim still goes to the judge.
		{guideL57, ""},
		{"Sealing: " + guideL57 + ".", ""},
	} {
		if got := claimStandsAlone(tc.claim); got != tc.want {
			t.Errorf("claimStandsAlone(%q) = %q; want %q", tc.claim, got, tc.want)
		}
	}
}

func TestClaimStandsAloneShapes(t *testing.T) {
	for _, tc := range []struct{ claim, want string }{
		// R1: a pronoun or demonstrative subject, also after a label
		{"It is free for open source projects.", `starts with "It"`},
		{"Its API answers within one second.", `starts with "Its"`},
		{"These are signed by the witness's key.", `starts with "These"`},
		{"Note: this costs 12 credits.", `starts with "this"`},
		{"Here you can see each claim's record.", `starts with "Here"`},
		{"Such checks are free.", `starts with "Such"`},
		// R2: a clause that ends on a bare pronoun
		{"The price endpoint lists them.", `ends a clause with "them"`},
		{"Support answers within one business day [...] and we mean it", `ends a clause with "it"`},
		// R3 and R4: a place in a document
		{"The models in this list are ranked by price.", `"this list"`},
		{"The limits in the above table apply to every plan.", `"the above"`},
		{"Each record is kept for 30 days, see below.", `"see below"`},
		// self-contained claims: nothing
		{"We ship every Friday.", ""},
		{"There is no free trial.", ""},
		{"Support answers within one business day. [...] Open source projects use it free of charge.", ""},
		{"A judged check costs at least 12 credits.", ""},
		{"The witness says that each record is signed.", ""},
		{"Thatcher's law does not apply to records.", ""},
		{"Customers keep their own keys.", ""},
		{"GET https://evidence.onedroid.ai/api/witness/price lists the price of every method.", ""},
	} {
		if got := claimStandsAlone(tc.claim); got != tc.want {
			t.Errorf("claimStandsAlone(%q) = %q; want %q", tc.claim, got, tc.want)
		}
	}
}

// judgeClaim holds such a claim back with the reason, before it looks at any evidence.
func TestJudgeClaimHoldsAClaimThatDoesNotStandAlone(t *testing.T) {
	r := &auditRunData{}
	for _, text := range []string{guideL55, guideL61} {
		c, asked, why := r.judgeClaim(nil, auditClaim{ID: "C-042", Claim: text}, true, nil)
		if c != nil || asked != nil || !strings.HasPrefix(why, "the claim's words do not stand alone (") {
			t.Fatalf("judgeClaim(%q) = %v, %v, %q; want no claim and the reason", text, c, asked, why)
		}
	}
	if _, _, why := r.judgeClaim(nil, auditClaim{ID: "C-001", Claim: "We ship every Friday."}, true, nil); strings.Contains(why, "stand alone") {
		t.Fatalf("a claim that stands alone was held for it: %q", why)
	}
}

// In a run: the claim is not judged and its line says why, its words are still looked for in the page, and the other
// claims are judged as before.
func TestAuditWitnessDoesNotJudgeAClaimThatDoesNotStandAlone(t *testing.T) {
	f := &awFake{}
	e := awStart(t, f, true, true)
	e.setVerdicts(t, ajEvidenced, ajNoEvidence, ajContradicted)
	p := filepath.Join(e.run, "claims.jsonl")
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	s := strings.Replace(string(b), `"claim":"There is no free trial."`, `"claim":"There is no free trial for it."`, 1)
	if s == string(b) {
		t.Fatal("the fixture's C-003 text changed")
	}
	if err := os.WriteFile(p, []byte(s), 0o644); err != nil {
		t.Fatal(err)
	}
	if code := e.witness(t); code != 0 {
		t.Fatalf("exit %d\n%s%s", code, e.stdout.String(), e.stderr.String())
	}
	if got := e.judged(); got != "C-001 true" {
		t.Fatalf("judged: %s; want C-001 true", got)
	}
	l := lineFor(e.lines(t), "C-003", "judge.supports", 0)
	want := `not sent: the claim's words do not stand alone (ends a clause with "it")`
	if l == nil || l.Outcome != "" || !strings.HasPrefix(l.Note, want) {
		t.Fatalf("C-003's judge line: %+v; want %q", l, want)
	}
	if n := len(f.checksOf("quote.in-source")); n != 4 {
		t.Fatalf("%d quote checks, want 4: the claim's words are still looked for in the page", n)
	}
	if !strings.Contains(e.stdout.String(), "1 judged claim(s) x") {
		t.Fatalf("the estimate counts a claim that is not judged:\n%s", e.stdout.String())
	}
}
