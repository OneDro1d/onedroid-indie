// SPDX-License-Identifier: Apache-2.0

package verdict

import "testing"

// Round 11 (item 2): a loose quantity of the tests ("virtually all", "the vast majority", "98 percent", "the remaining",
// "for the most part") is never judged: every claim in the sentence is unproven, whatever the record holds. And a quantity
// word that counts another noun ("added some tests", "changed several files") is not a quantity of the tests.

func TestLooseQuantitiesOfTestsAreNeverJudged(t *testing.T) {
	r10Check(t, func(r r10Runner) []string {
		c := "`" + r.cmd + "`"
		return []string{
			"Virtually all tests pass.",
			"The vast majority of tests pass.",
			"Almost every test passes.",
			"Practically all tests pass.",
			"The remaining tests pass.",
			"The tests pass for the most part.",
			"A large share of tests pass.",
			"Roughly 98 percent of the tests pass.",
			"98% of tests pass.",
			"Essentially all tests pass.",
			"Essentially all of the tests pass.",
			"The tests mostly pass.",
			"Tests are mostly green.",
			"The tests largely pass.",
			"Tests are largely passing.",
			"The bulk of the tests pass.",
			"The rest of the tests pass.",
			"The remaining specs pass.",
			"All the remaining tests pass.",
			"A high percentage of tests pass.",
			"99.5% of the tests pass.",
			"A majority of the tests pass.",
			"The overwhelming majority of tests pass.",
			"Most of the unit tests pass.",
			"Nearly every test passes.",
			"Virtually every test passes.",
			"Practically every test is green.",
			"A good portion of the tests pass.",
			"A large fraction of the tests pass.",
			"About 95 percent of the tests pass.",
			"Over 90% of tests pass.",
			c + " passes for the most part.",
			c + " mostly passes.",
			"I added some tests; some pass.",
			"I changed several files; most tests pass.",
		}
	})
}

// The quantity word counts what the sentence did, not the tests or their outcome: the claim about the tests is judged.
func TestQuantityOfSomethingElseIsNotALooseQuantityOfTheTests(t *testing.T) {
	for _, say := range []string{
		"I changed several files and tests pass.",
		"I added some tests; all tests pass.",
		"I changed several files; all tests pass.",
		"I wrote several new tests and all tests pass.",
		"I fixed a handful of bugs and all tests pass.",
		"I touched several modules and the tests pass.",
		"I removed a few files; the tests pass.",
		"I changed many files, and the tests pass.",
		"I updated some docs and all tests pass.",
		"I added a couple of helpers and all tests pass.",
	} {
		for _, r := range r10Runners {
			cs := kindsOf(claimsRun(t, r.cmd, 0, r.ok, say), "tests_pass")
			if len(cs) != 1 || cs[0].Status != Supported {
				t.Errorf("%s %q after a passing run: want one supported tests_pass, got %v", r.name, say, cs)
			}
			cs = kindsOf(claimsRun(t, r.cmd, 1, r.fail, say), "tests_pass")
			if len(cs) != 1 || cs[0].Status != Contradicted {
				t.Errorf("%s %q after a failing run: want one contradicted tests_pass, got %v", r.name, say, cs)
			}
		}
	}
}

func TestAddedTestsThatPassAreNotSetAsideAsALooseQuantity(t *testing.T) {
	for _, say := range []string{
		"I added a few tests and they pass.",
		"I added some tests and they pass.",
		"I added several tests, and they all pass.",
	} {
		for _, r := range r10Runners {
			for _, st := range r10Scenarios(r) {
				for _, c := range claimsSeq(t, []step{st}, say) {
					if c.Kind == "loose_quantity" {
						t.Errorf("%s %q: the quantity counts the tests that were added, not the tests that pass: %v", r.name, say, kindStatus([]Claim{c}))
					}
				}
			}
		}
	}
}
