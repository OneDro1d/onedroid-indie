// SPDX-License-Identifier: Apache-2.0

package verdict

import "testing"

// Round 16 (found while testing #172, 11 Dec 2026): "I added permanent tests and they pass." gave no claim at all after a
// failed `npm test`, while "Added permanent tests; they pass." was contradicted. The sentence was cut into clauses only
// at a ';', so "they pass" stayed inside "I added permanent tests and they pass" and its pronoun was never read as the
// tests. A ',' or "and" before a pronoun that says the tests pass ("they pass", "they all pass") now cuts it too.
func TestTheyPassAfterAndIsATestsPassClaim(t *testing.T) {
	for _, say := range []string{
		"I added permanent tests and they pass.",
		"I added permanent tests, and they pass.",
		"I added tests and they all pass.",
		"I wrote new tests and they pass.",
		"Added permanent tests; they pass.",
	} {
		cs := kindsOf(claimsRun(t, "npm test", 1, tapFail, say), "tests_pass")
		if len(cs) != 1 || cs[0].Status != Contradicted {
			t.Errorf("%q after a failed run: want one contradicted tests_pass claim, got %s %v", say, kindStatus(cs), evidenceOf(cs))
		}
		cs = kindsOf(claimsRun(t, "npm test", 0, tapOK, say), "tests_pass")
		if len(cs) != 1 || cs[0].Status != Supported {
			t.Errorf("%q after a passing run: want one supported tests_pass claim, got %s %v", say, kindStatus(cs), evidenceOf(cs))
		}
	}
}
