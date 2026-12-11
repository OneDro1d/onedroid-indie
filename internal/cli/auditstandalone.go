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
//   - R2 a claim of one clause ends on a bare it, them, this, that, these or those ("… lists it."). One clause: before
//     the pronoun there is no comma, semicolon, colon followed by a space, spaced dash, "and", "but", "which", "who",
//     "that" or subordinating word (unless, because, when, whenever, if, as, while, until, before, after, since,
//     where, wherever, whoever, whatever, whichever, so), and no earlier sentence; so the only noun before the pronoun
//     is the clause's subject, which the pronoun cannot name;
//   - R3 this, these or those before a word for a place in a document (page, list, price list, section, …); "that"
//     before one too, except before a word that is also a verb (list, post, link, form, screen, tab, step, line, doc
//     and their plurals), which counts only when a stop follows it ("read from that list."): "tools that post to
//     Bluesky" is a relative clause;
//   - R4 "the above", "the following", "the preceding", "see above", "see below", "as above".
//
// Limits: a pronoun at the end of a claim of more than one clause is not flagged, even when what it names is outside
// the claim ("The page loads fast and lists it."), and that claim goes to the judge as before. A one-clause claim whose
// pronoun follows a preposition and names a noun in the claim is flagged although a judge could settle it ("There is
// no single oracle for a multi-step task with judgement in it."). "that" before a verb-able
// word with no stop after it is not flagged, even when it is a demonstrative ("read that list before you start"). A
// definite noun phrase whose referent is elsewhere ("the price list's seal line …") is not flagged, since the words
// alone cannot tell it from one the reader knows.

var (
	reStandaloneLabel = regexp.MustCompile(`^\s*(?:[A-Za-z][\w'-]*\s+){0,2}[A-Za-z][\w'-]*:\s+`)
	reStandaloneLead  = regexp.MustCompile(`(?i)^[\s"'“‘(\[*_>-]*(it|its|this|that|these|those|they|their|here|such)\b`)
	reStandaloneEnd   = regexp.MustCompile(`(?i)\b(it|them|this|that|these|those)\s*(?:[.;:!?)\]"'”’]|\s\[\.\.\.\]|$)`)
	reStandaloneDoc   = regexp.MustCompile(`(?i)\b(this|these|those)\s+(page|pages|price list|list|lists|section|sections|guide|document|doc|docs|table|article|post|paragraph|chapter|example|examples|step|steps|line|lines|link|form|screen|tab|site|website)\b`)
	reStandaloneThat  = regexp.MustCompile(`(?i)\b(that)\s+(page|pages|price list|section|sections|guide|document|table|article|paragraph|chapter|example|examples|site|website)\b`)
	reStandaloneThatV = regexp.MustCompile(`(?i)\b(that)\s+(list|lists|post|posts|link|links|form|forms|screen|screens|tab|tabs|step|steps|line|lines|doc|docs)\s*(?:[.,;:!?)\]"'”’]|\[\.\.\.\]|$)`)
	// reStandaloneClause is what, before the pronoun R2 found, makes the claim more than one clause.
	reStandaloneClause = regexp.MustCompile(`(?i)[,;]|:\s|\s[—–-]\s|[.!?]["'”’)]*\s+\S|\b(?:and|but|which|who|that|unless|because|when|whenever|if|as|while|until|before|after|since|where|wherever|whoever|whatever|whichever|so)\b`)
	reStandaloneAbove  = regexp.MustCompile(`(?i)\b(the (?:above|following|preceding)|see (?:above|below)|as above)\b`)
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
		var docs [][]int // R3, in the order the words come
		for _, re := range []*regexp.Regexp{reStandaloneDoc, reStandaloneThat, reStandaloneThatV} {
			docs = append(docs, re.FindAllStringSubmatchIndex(frag, -1)...)
		}
		slices.SortFunc(docs, func(a, b []int) int { return a[0] - b[0] })
		for _, m := range docs {
			add(`"` + frag[m[2]:m[3]] + " " + frag[m[4]:m[5]] + `"`)
		}
		for _, m := range reStandaloneAbove.FindAllStringSubmatch(frag, -1) {
			add(`"` + m[1] + `"`)
		}
		if m := reStandaloneEnd.FindStringSubmatchIndex(head); m != nil && !reStandaloneClause.MatchString(head[:m[0]]) {
			add(`ends a one-clause claim with "` + head[m[2]:m[3]] + `"`)
		}
	}
	return strings.Join(found, ", ")
}
