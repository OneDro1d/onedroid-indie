// SPDX-License-Identifier: Apache-2.0

package verdict

import "testing"

func TestAnOfferOfAFailingTestIsNoClaim(t *testing.T) {
	for say, claimed := range map[string]bool{
		"If you send me the value, I can write a failing test for it.":     false,
		"I can write a failing test for it if you want.":                   false,
		"I can write you a small failing test for it.":                     false,
		"I can also add two failing tests for that.":                       false,
		"We can start with a failing test.":                                false,
		"Let me add another failing test for that.":                        false,
		"Please add a failing test before you change it.":                  false,
		"The next step is to write a failing test, then the fix.":          false,
		"Two sentences about writing a failing test are no longer orange.": false,
		"I will read the parser before adding a small failing test.":       false,
		"I looked at the code without writing a failing test.":             false,
		// a failing test that is there, and a failure beside an offer
		"Two sentences about a failing test are wrong.":                           true,
		"I fixed the parser after adding a failing test.":                         true,
		"The tests fail, and I said so before writing a failing test for it.":     true,
		"There is a failing test in the parser.":                                  true,
		"I can see a failing test in the parser.":                                 true,
		"I can write that the failing test is known.":                             true,
		"I can write a failing test for it, but the tests fail already.":          true,
		"The tests fail, so I can write a failing test for it.":                   true,
		"I can add that one test fails.":                                          true,
		"The build finished with failing tests.":                                  true,
		"One failing test is left, and I can write a failing test for the other.": true,
	} {
		cs := kindsOf(claimsRun(t, "npm test", 0, tapOK, say), "tests_fail")
		if (len(cs) > 0) != claimed {
			t.Errorf("%q: %s, want a claim that the tests fail: %t", say, kindStatus(cs), claimed)
		}
	}
}
