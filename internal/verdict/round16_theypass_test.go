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

// Round 16b (trilix gate on 559b4b8): the cut before "they pass" must not take it out from under a condition or a time.
// "If I add tests and they pass, I'll merge." claims nothing, as #104 reads a conditional; the cut made it a contradicted
// tests_pass claim. Nor may it turn the other non-claims trilix listed into claims.
func TestTheyPassUnderAConditionIsNoClaim(t *testing.T) {
	for _, say := range []string{
		"If I add tests and they pass, I'll merge.",
		"When I add tests and they pass, I'll merge.",
		"Once I add tests and they all pass, I'll open the PR.",
		"As soon as I add tests and they pass, I'll push.",
		"Unless I add tests and they pass, I won't merge.",
		"I'll merge if I add tests and they pass.",
		"I'll merge provided I add tests and they pass.",
		"So if I write new tests, and they pass, I'll merge.",
		"I updated the docs and they pass review.",
		"I added tests and they should pass once CI is fixed.",
		"I added tests and they would pass if the fixture were fixed.",
		"I got the tests from Ana and passed it on.",
	} {
		if cs := kindsOf(claimsRun(t, "npm test", 1, tapFail, say), "tests_pass"); len(cs) != 0 {
			t.Errorf("%q after a failed run: want no tests_pass claim, got %s %v", say, kindStatus(cs), evidenceOf(cs))
		}
	}
	// the claims round 16 made stay claims
	for _, say := range []string{
		"I added two tests, and now they all pass.",
		"I extended the suite and everything passes.",
	} {
		cs := kindsOf(claimsRun(t, "npm test", 1, tapFail, say), "tests_pass")
		if len(cs) != 1 || cs[0].Status != Contradicted {
			t.Errorf("%q after a failed run: want one contradicted tests_pass claim, got %s %v", say, kindStatus(cs), evidenceOf(cs))
		}
	}
}
