// SPDX-License-Identifier: Apache-2.0

package verdict

import (
	"regexp"
	"strings"
)

// ---------- when "pushed" and "committed" are not a claim ----------
//
// The words appear in sentences that do not say it was done: a plan or wish ("ready to be pushed", "yet to be pushed",
// "once pushed", "will be pushed"), and "pushed" used as an adjective before a noun ("handle pushed events", "the
// pushed-events retry"). Words inside quotes or backticks (a commit message) are removed by the caller. gitClaimText
// takes such uses out, so what is left holds only the words that say something was done.

var (
	// reGitPlan: "to be pushed", "to get committed", "will be pushed", "can be pushed", "once pushed", "once it is pushed".
	reGitPlan = regexp.MustCompile(`(?i)\bto\s+(?:be|get)\s+(?:\w+\s+)?(?:pushed|committed)\b|\b(?:will|would|can|could|should|must|might|may|shall)\s+(?:be|get)\s+(?:\w+\s+)?(?:pushed|committed)\b|\b(?:once|until|unless|whenever|when|if)\s+(?:(?:it|this|that|they|the \w+|you|i|we)\s+(?:is|are|was|were|has been|have been|gets?|got)\s+)?(?:pushed|committed)\b`)
	// reGitAdjective: "pushed" with a word before and after it that make it describe a noun; the word after it must not be
	// one that follows the verb ("pushed to origin", "pushed the branch").
	reGitAdjective = regexp.MustCompile(`(?i)\b(the|a|an|this|that|these|those|its|their|my|our|your|his|her|all|any|every|each|some|of|for|about|with|from|handle|handles|handling|handled|retry|retries|retrying|fix|fixes|fixing|fixed|dedupe|deduplicate|process|processes|processing|show|shows|showing|count|counts|log|logs|logging|track|tracks|tracking|existing|other)\s+(pushed|committed)\s+([A-Za-z][\w-]*)`)
	reGitHyphen    = regexp.MustCompile(`(?i)\b(?:already-)?(?:pushed|committed)-[A-Za-z]\w*|\balready-(?:pushed|committed)\b`)
	// reGitAlready: "is already pushed", "was already committed", "has already been pushed": how things stood, not
	// something this session did. reGitISaid: "I already pushed", "we've already committed": this session's own doing.
	reGitAlready = regexp.MustCompile(`(?i)\b(?:already|previously)\s+(?:been\s+)?(?:pushed|committed)\b`)
	reGitISaid   = regexp.MustCompile(`(?i)\b(?:i|we)(?:'ve|'d|\s+have|\s+had)?\s+(?:\w+\s+)?(?:already|previously)\s+(?:pushed|committed)\b|^\s*(?:already|previously)\b`)
	// reGitPast: the sentence is about an earlier time than this session.
	reGitPast = regexp.MustCompile(`(?i)\b(?:yesterday|last (?:night|week|month|year|time|session)|(?:a|one|two|three|four|five|six|several|few|\d+)\s+(?:days?|weeks?|months?|years?|hours?)\s+ago|the other day|previously|in (?:a|an|the) (?:previous|earlier|prior) session|before this session|before (?:i|we) (?:started|began|came)|prior to (?:this|my|our) (?:session|work|changes)|before my (?:changes|work)|already there)\b`)
)

// afterTheVerb: words that follow "pushed" when it is the verb.
var afterTheVerb = map[string]bool{"to": true, "into": true, "onto": true, "on": true, "in": true, "at": true, "by": true, "as": true, "from": true,
	"via": true, "up": true, "out": true, "back": true, "again": true, "now": true, "just": true, "and": true, "or": true, "but": true, "so": true,
	"then": true, "successfully": true, "already": true, "upstream": true, "yesterday": true, "today": true, "earlier": true, "before": true,
	"after": true, "the": true, "a": true, "an": true, "it": true, "this": true, "that": true, "these": true, "those": true, "them": true,
	"all": true, "my": true, "our": true, "your": true, "its": true, "their": true, "both": true, "with": true, "directly": true,
	"forward": true, "over": true, "through": true, "using": true, "for": true, "until": true, "when": true, "while": true, "because": true,
	"since": true, "which": true, "where": true}

// gitClaimText returns the clause (quoted spans already removed) without the uses of "pushed" and "committed" that do not
// say it was done.
func gitClaimText(plain string) string {
	s := reGitPlan.ReplaceAllString(plain, " ")
	s = reGitHyphen.ReplaceAllString(s, " ")
	var b strings.Builder
	last := 0
	for _, m := range reGitAdjective.FindAllStringSubmatchIndex(s, -1) {
		if afterTheVerb[strings.ToLower(s[m[6]:m[7]])] {
			continue
		}
		b.WriteString(s[last:m[4]]) // keep the word before it, drop "pushed"
		last = m[5]
	}
	b.WriteString(s[last:])
	return b.String()
}

// gitAlreadyState: the clause says how things already stood ("The branch is already pushed"), not that this session did it
// ("I already pushed"). The record of this session neither proves nor disproves it.
func gitAlreadyState(plain string) bool {
	return reGitAlready.MatchString(plain) && !reGitISaid.MatchString(plain)
}

// gitPast: the clause says when it happened, and that is before this session.
func gitPast(plain string) bool { return reGitPast.MatchString(plain) }
