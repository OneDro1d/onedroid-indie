// SPDX-License-Identifier: Apache-2.0

package verdict

import (
	"fmt"
	"regexp"
	"strings"
)

// "I ran my check again and one point is still there: after `pytest --cov src/app`, an old count can stay green.": what ran
// is the check. The command stands in the part after the colon, behind a word that makes it a circumstance.
var (
	reRanObject    = regexp.MustCompile(`(?i)\b(?:ran|run|running|executed)\s+\w`)
	reCircumstance = regexp.MustCompile(`(?i)\b(?:after|when|with|for|if|once|following|like)\s+$`)
)

// namedLater takes back the red of a sentence that does not say the cited command ran: no run of it is in the record, and
// none was claimed for certain.
func namedLater(c Claim, cited string) Claim {
	before, _, _ := strings.Cut(c.Text, "`"+cited+"`")
	i := strings.LastIndex(before, ": ")
	if i < 0 || !reRanObject.MatchString(before[:i]) || reRanWord.MatchString(before[i:]) || !reCircumstance.MatchString(before[i:]) {
		return c
	}
	return unprovenClaim(c, fmt.Sprintf("no Bash command that runs %q ran in this session, but the sentence may only name it: what it says ran stands before the colon", cleanCited(cited)))
}
