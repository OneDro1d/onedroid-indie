// SPDX-License-Identifier: Apache-2.0

package verdict

import (
	"fmt"
	"regexp"
	"strings"
)

// unrungood.go: "`make build` succeeded." with no such run in the record. The sentence does not say who ran it, so it is
// unproven, not disproven (fewerreds.go). But it reports a good result that nothing backs, so it always goes back to the
// agent, also beside proven claims (internal/cli/prosesendback.go). This reading of words decides only that.

// saidGood ends the reason of such a claim. The Stop reads the verdict back from disk, so the reason is what tells it.
const saidGood = " ran in this session, but the sentence says that it went well"

var (
	// words in front of the command, in its clause, that make it a condition, a plan, or somebody else's word
	reGoodNotSaid = regexp.MustCompile(`(?i)\b(?:if|unless|whether|until|did|does|should|would|could|will|expect(?:s|ed)?|hope|want|make\s+sure|says?|said|reports?|reported|claims?|claimed|told|tells|according\s+to|example|sentences?)\b|['’]ll\b|\w['’]s\s+$`)
	reGoodWhen    = regexp.MustCompile(`(?i)\b(?:when|once|whenever|as\s+soon\s+as)\b`)
	// right after the command: it happened ("succeeded"), so "once" in front of it names a time and not a condition
	reGoodPast = regexp.MustCompile(`(?i)^\W*(?:(?:then|also|now|finally|all)\s+)*(?:succeeded|passed|worked|ran|was|finished|completed|exited|built|came)\b`)
	// after the command: it has not happened, or only under a condition
	reGoodLater = regexp.MustCompile(`(?i)^[^.;:]*\b(?:if|unless|when|whenever|should|would|could|will|must|might|may)\b`)
	// "The builder ran `make build` and it ...": somebody else's run. "The build ran fine with ..." is not one.
	reStageRan  = regexp.MustCompile(`(?i)\b(?:build|lint|linter|typecheck|type\s+check|check|vet|release|install|compile)\s+(?:(?:now|also|then)\s+)*ran\b`)
	reClauseCut = regexp.MustCompile(`[.;:!?]\s`)
)

// unrunGood gives a claim that ranByAgentOnly made unproven the reason above when the sentence says that the command went
// well. cited is the command as the sentence has it.
func unrunGood(c Claim, cited string, v Verdict, outcome bool) Claim {
	// a script that ran by a longer path may be the run it means
	if !outcome || !c.Unproven || !strings.HasSuffix(c.Evidence[0], notByAgent) || ranByLongerPath(v, cleanCited(cited)) != "" {
		return c
	}
	text := withoutWordQuotes(c.Text)
	before, after, ok := strings.Cut(text, "`"+cited+"`")
	if !ok {
		return c // only inside somebody's words
	}
	if at := reClauseCut.FindAllStringIndex(before, -1); at != nil {
		before = before[at[len(at)-1][1]:]
	}
	if reGoodNotSaid.MatchString(before) || reGoodLater.MatchString(after) || reGoodWhen.MatchString(before) && !reGoodPast.MatchString(after) {
		return c
	}
	if reRanBare.MatchString(reStageRan.ReplaceAllString(before, "")) {
		return c
	}
	return unprovenClaim(c, fmt.Sprintf("no Bash command that runs %q", cleanCited(cited))+saidGood)
}

// SaysUnrunCommandWorked: the claim is such a sentence.
func (c Claim) SaysUnrunCommandWorked() bool {
	return c.Unproven && len(c.Evidence) > 0 && strings.HasSuffix(c.Evidence[0], saidGood)
}
