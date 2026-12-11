// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"regexp"
	"slices"
	"strings"
)

// An audit claim is the page's words, verbatim (the lister never paraphrases). judge.supports gets those words as its
// statement and nothing around them, so a claim whose subject lives in the sentence before it ("GET …/price lists it",
// "read from that price list when you open this page") cannot be settled by any judge: the witness answers
// CANNOT_WITNESS and still charges the judged price. claimStandsAlone finds the words that point outside the claim, and
// judgeClaimNoting holds such a claim back from judge.supports with the reason; its quote.in-source check is unchanged.
//
// It reads words, not meaning. It flags only these shapes:
//   - R1 the claim (after an optional "Label:" of up to three words) starts with it, its, this, that, these, those,
//     they, their, here or such;
//   - R2 the claim, or a clause of it, ends on a bare it, them, this, that, these or those ("… lists it.");
//   - R3 this, that, these or those before a word for a place in a document (page, list, price list, section, …);
//   - R4 "the above", "the following", "the preceding", "see above", "see below", "as above".
//
// Limits: a pronoun whose referent is in the same claim but that ends a clause ("keeps it.") is flagged too (R2), and
// such a claim is held back although a judge could settle it; a definite noun phrase whose referent is elsewhere ("the
// price list's seal line …") is not flagged, since the words alone cannot tell it from one the reader knows.

var (
	reStandaloneLabel = regexp.MustCompile(`^\s*(?:[A-Za-z][\w'-]*\s+){0,2}[A-Za-z][\w'-]*:\s+`)
	reStandaloneLead  = regexp.MustCompile(`(?i)^[\s"'“‘(\[*_>-]*(it|its|this|that|these|those|they|their|here|such)\b`)
	reStandaloneEnd   = regexp.MustCompile(`(?i)\b(it|them|this|that|these|those)\s*(?:[.;:!?)\]"'”’]|\s\[\.\.\.\]|$)`)
	reStandaloneDoc   = regexp.MustCompile(`(?i)\b(this|that|these|those)\s+(page|pages|price list|list|lists|section|sections|guide|document|doc|docs|table|article|post|paragraph|chapter|example|examples|step|steps|line|lines|link|form|screen|tab|site|website)\b`)
	reStandaloneAbove = regexp.MustCompile(`(?i)\b(the (?:above|following|preceding)|see (?:above|below)|as above)\b`)
)

// notStandingAlone is the reason a claim whose words point outside themselves (why, from claimStandsAlone) is not judged.
func notStandingAlone(why string) string {
	return "the claim's words do not stand alone (" + why + "): what they refer to is in the text around them, which the judge is not sent, so it is not judged"
}

// claimStandsAlone is "" when the claim's words do not point outside themselves by one of the shapes above, else the
// words that do, quoted, and the shape's name.
func claimStandsAlone(claim string) string {
	var found []string
	add := func(s string) {
		if !slices.Contains(found, s) {
			found = append(found, s)
		}
	}
	for _, frag := range strings.Split(claim, "[...]") {
		frag = strings.TrimSpace(frag)
		if frag == "" {
			continue
		}
		head := reStandaloneLabel.ReplaceAllString(frag, "")
		if m := reStandaloneLead.FindStringSubmatch(head); m != nil {
			add(`starts with "` + m[1] + `"`)
		}
		for _, m := range reStandaloneDoc.FindAllStringSubmatch(frag, -1) {
			add(`"` + m[1] + " " + m[2] + `"`)
		}
		for _, m := range reStandaloneAbove.FindAllStringSubmatch(frag, -1) {
			add(`"` + m[1] + `"`)
		}
		for _, m := range reStandaloneEnd.FindAllStringSubmatch(frag, -1) {
			add(`ends a clause with "` + m[1] + `"`)
		}
	}
	return strings.Join(found, ", ")
}
