// SPDX-License-Identifier: Apache-2.0

package verdict

import (
	"regexp"
	"strings"
)

// failoffer.go — "I can write a failing test for it" offers a test that is not there yet. It says nothing about how the
// tests stand, so it is no claim that they fail.

// reOffersNew: the words before "failing test" have somebody make a new one ("I can write a", "I'll add another", "to start
// with a small"), or speak of making one ("a note about writing a", "before adding a"). "The failing test" is one that is
// there ("I'll fix the failing test"), so it stays a claim.
var reOffersNew = regexp.MustCompile(`(?i)(?:(?:\b(?:can|could|will|would|shall|may|might|must|to|let\s+me|let['’]s|let\s+us|please)|['’](?:ll|d))\s+(?:(?:also|then|first|now|gladly|happily|next)\s+){0,2}` +
	`(?:write|add|create|make|build|draft|prepare|start\s+with|begin\s+with)|\b(?:about|before|without|instead\s+of)\s+` +
	`(?:writing|adding|creating|making|building|drafting|preparing|starting\s+with|beginning\s+with))\s+(?:(?:you|us)\s+)?(?:(?:a|an|another|one|some|more|two|three)\s+)?` +
	`(?:(?:new|small|short|simple|minimal|single|first|quick|proper|real|separate|focused|targeted|unit|regression|integration)\s+){0,2}$`)

// offersATest: phrase, which stands behind lead in its part of the clause, is a failing test that is only offered or planned.
func offersATest(lead, phrase string) bool {
	return strings.HasPrefix(strings.ToLower(phrase), "failing test") && reOffersNew.MatchString(lead)
}
