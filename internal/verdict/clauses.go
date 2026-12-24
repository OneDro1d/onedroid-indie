// SPDX-License-Identifier: Apache-2.0

package verdict

import (
	"regexp"
	"strings"
	"unicode/utf8"
)

// ---------- clauses ----------
//
// A sentence may say something happened and something else did not ("Committed locally; not pushed.", "Committed (not
// pushed)."). Each part is read on its own, so the negative part cannot hide the positive claim, and the positive part
// cannot turn the negative one into a claim. A sentence is cut only where the parts are separate statements: at a
// semicolon, at "but", at a dash, at a comma or "and" that is followed by a negation, and around a parenthesis that holds
// a negation. A quoted or backticked span is never cut.

// reNegStart: what a clause that opens with a negation looks like ("not pushed", "did not push", "have not pushed it",
// "will push later", "nothing was pushed").
var reNegStart = regexp.MustCompile(`(?i)^\s*(?:(?:i|we|it|they|he|she|you|that|this|there)\s+)?(?:(?:have|has|had|did|do|does|was|were|am|is|are|just|also|only|still|then)\s+){0,2}(?:not|never|nothing|none|nobody|no\s+[\w-]+|cannot|without|neither|nor|skipped|forgot|unable|will|would|shall|should|could|might|going to|plan(?:s|ned)? to|unless|[\w-]+n't|(?:\d+|one|two|three|a few|some|several)\s+skipped)\b`)

// reClauseSep: where a sentence may be cut. Always: ';', "but", "however", a dash. A ',' or "and" only when a negation
// follows (checked by the caller).
var reClauseSep = regexp.MustCompile(`(?i);|,?\s+but\s+|\s+however,?\s+|\s+[—–]\s+|\s+-\s+|,?\s+(?:while|whereas|yet|though|although)\s+|,\s+(?:and\s+)?|\s+and\s+`)

// Outcome words: a sentence that says both a pass and a failure is not read part by part (shapes.go), except counts.
var (
	reOutcomeFail = regexp.MustCompile(`(?i)\b(?:fail(?:s|ed|ing)?|broken|red)\b`)
)

// opposite: the two clauses are exact counts that say opposite things ("57 of 58 tests pass", "one fails"): two statements,
// each read against the counts of the run. Any other pass beside a failure is set aside whole (shapes.go).
func opposite(left, right string) bool { return countSide(left) && countSide(right) }

// maskQuotes returns s with every character inside backticks or double quotes replaced by 'x' (same byte length), so a
// separator inside a quoted span is not found.
func maskQuotes(s string) string {
	var b strings.Builder
	var quote rune
	for _, r := range s {
		switch {
		case quote != 0:
			if r == quote || (quote == '“' && r == '”') {
				quote = 0
				b.WriteRune(r)
			} else {
				b.WriteString(strings.Repeat("x", utf8.RuneLen(r)))
			}
		case r == '`' || r == '"' || r == '“':
			quote = r
			b.WriteRune(r)
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}

// clausesOf cuts a sentence into the statements it holds. A sentence with no negation to set apart is one clause.
func clausesOf(s string) []string {
	mask := maskQuotes(s)
	// parentheses that hold a negation become clauses of their own
	var extra []string
	var outS, outM strings.Builder
	for i := 0; i < len(s); i++ {
		if mask[i] == '(' {
			depth, j := 0, -1
			for k := i; k < len(s); k++ {
				if mask[k] == '(' {
					depth++
				} else if mask[k] == ')' {
					depth--
					if depth == 0 {
						j = k
						break
					}
				}
			}
			if j > 0 && (negatedClause(s[i+1:j]) || opposite(mask[:i]+" "+mask[j+1:], mask[i+1:j])) {
				extra = append(extra, s[i+1:j])
				outS.WriteByte(' ')
				outM.WriteByte(' ')
				i = j
				continue
			}
		}
		outS.WriteByte(s[i])
		outM.WriteByte(mask[i])
	}
	text, m := outS.String(), outM.String()
	var parts []string
	start := 0
	locs := reClauseSep.FindAllStringIndex(m, -1)
	for k, loc := range locs {
		sep := m[loc[0]:loc[1]]
		always := strings.Contains(sep, ";") || strings.Contains(strings.ToLower(sep), "but") || strings.Contains(strings.ToLower(sep), "however") || strings.ContainsAny(sep, "—–-")
		if loc[0] < start {
			continue
		}
		// "I added permanent tests and they pass": a pronoun for the tests that says they pass is a statement of its own,
		// read with the tests named before it (resolvePass). Not when the clause it would leave is under a condition or a
		// time ("If I add tests and they pass, I'll merge."): "they pass" stays under it.
		theyPass := (pronounPassStart(text[loc[1]:]) || reItPass.MatchString(text[loc[1]:])) && !conditionedClause(m[start:loc[0]])
		if !always && !reNegStart.MatchString(text[loc[1]:]) && !theyPass {
			// two exact counts, one of passes and one of failures: two statements
			end := len(m)
			for _, nx := range locs[k+1:] {
				if nx[0] >= loc[1] {
					end = nx[0]
					break
				}
			}
			if !opposite(m[start:loc[0]], m[loc[1]:end]) {
				continue
			}
		}
		parts = append(parts, text[start:loc[0]])
		start = loc[1]
	}
	parts = append(parts, text[start:])
	var out []string
	for _, p := range append(parts, extra...) {
		if p = strings.TrimSpace(p); strings.TrimFunc(p, func(r rune) bool {
			return !(r >= '0' && r <= '9' || r >= 'A' && r <= 'Z' || r >= 'a' && r <= 'z' || r >= 0x80)
		}) != "" {
			out = append(out, p)
		}
	}
	if len(out) == 0 {
		return []string{s}
	}
	return out
}

// pronounPassStart: t opens with a pronoun for the tests that says they pass ("they pass", "they all pass", "all of them
// are green").
func pronounPassStart(t string) bool {
	m := rePronounPass.FindStringSubmatch(t)
	return m != nil && rePassVerb.MatchString(m[1])
}

// reCondLead: a clause led by a condition or a time ("if I add tests", "when they land", "as soon as CI is fixed"), after
// an optional "and"/"so"/"then". reCondInside: a condition word anywhere in it ("I'll merge if I add tests").
var (
	reCondLead   = regexp.MustCompile(`(?i)^[\s,]*(?:(?:and|so|then|but|ok|okay)[\s,]+)?(?:if|when|whenever|once|unless|until|till|whether|as\s+soon\s+as|as\s+long\s+as|provided|providing|assuming|in\s+case)\b`)
	reCondInside = regexp.MustCompile(`(?i)\b(?:if|unless|whether|provided|providing|assuming|as\s+soon\s+as|as\s+long\s+as|in\s+case)\b`)
)

// conditionedClause: the clause is under a condition or a time, so what follows its "and" is too.
func conditionedClause(c string) bool {
	return reCondLead.MatchString(c) || reCondInside.MatchString(c)
}

// reNothing: "nothing", "nobody", "none", and "no <noun> was/were/has been ..." or "no changes/commits/files ...": the
// subject or object of the verb is nothing. A bare "no" elsewhere ("with no errors", "no conflicts") is not one.
var reNothing = regexp.MustCompile(`(?i)\b(?:nothing|nobody|none)\b|\bno\s+(?:[\w-]+\s+){0,2}?[\w-]+\s+(?:was|were|has|have|had|is|are|got|been|yet)\b|\bno\s+(?:[\w-]+\s+){0,2}?(?:changes?|commits?|pushes|push|files?|edits?|work|code|updates?)\b`)

// negatedText: the text (quoted spans already removed) says something did not happen, or has not happened yet.
func negatedText(p string) bool { return reNegation.MatchString(p) || saysNothing(p) }

// negatedClause: the clause says something did not happen, or has not happened yet.
func negatedClause(c string) bool {
	return negatedText(reQuoted.ReplaceAllString(c, " "))
}
