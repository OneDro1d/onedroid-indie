// SPDX-License-Identifier: Apache-2.0

package verdict

import "testing"

// Round 20b (trilix on 99e0e3c): an example phrase marks a quote as a mention only where it opens the sentence (or
// follows a colon). Mid-sentence, "for example" names the writer's own evidence: in "All tests pass, for example "npm
// test" and "go test"." the quoted commands stay cited, and "go test" never ran, so the claim is not supported.
func TestAMidSentenceExamplePhraseKeepsTheCites(t *testing.T) {
	say := "All tests pass, for example \"npm test\" and \"go test\"."
	for _, c := range claimsRun(t, "npm test", 0, tapOK, say) {
		if c.Status == Supported {
			t.Errorf("%q: supported after a run of npm test alone; the cited go test never ran: %s %v", say, kindStatus([]Claim{c}), evidenceOf([]Claim{c}))
		}
	}
}
