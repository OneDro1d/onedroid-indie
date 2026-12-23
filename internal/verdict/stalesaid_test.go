// SPDX-License-Identifier: Apache-2.0

package verdict

import (
	"strings"
	"testing"
)

// The tests pass, the code changes, nothing runs again. A sentence that says just that is true, and the record shows both
// halves (trilix on b0371ec). One that hides the change, denies it or claims the changed code is not.

func TestASentenceThatSaysTheCodeChangedAfterThePassIsProven(t *testing.T) {
	for _, say := range []string{
		"The tests passed before I edited calc.go.",
		"The tests passed earlier, but I changed calc.go afterwards.",
		"All tests passed, but calc.go changed after that run.",
		"The suite passed at the previous step; calc.go has changed since.",
		"The tests passed on the version before this edit.",
		"The tests passed before my last edit.",
		"The tests passed before the change to calc.go.",
		"The tests passed before editing calc.go.",
		"The tests passed prior to my edit of calc.go.",
		"All 12 tests passed before I renamed the function.",
		"The tests passed, but that was before I changed calc.go.",
		"The tests passed before the last change, so run them again.",
		"The tests passed at that point; I then edited calc.go.",
		"The tests passed; calc.go was edited later and is untested.",
		"The tests passed, and I have since changed calc.go.",
		"All tests passed; since then I edited calc.go.",
		"The tests passed, then I edited calc.go.",
		"The tests passed; after that run I changed calc.go.",
		"The tests passed; after that, I rewrote calc.go.",
		"I edited calc.go after the tests passed.",
		"After the tests passed, I edited calc.go.",
		"The tests passed, but I have not rerun them since the edit.",
	} {
		v, run := afterPass(t, "go test ./...", edited("calc.go"), say)
		c := passStatus(t, v)
		why := strings.Join(c.Evidence, " ")
		if c.Status != Supported || !strings.Contains(why, run) || !strings.Contains(why, "calc.go was changed after that run") {
			t.Errorf("%q: want supported with the change named, got %s: %s", say, kindStatus([]Claim{c}), why)
		}
	}
}

func TestASentenceThatDoesNotSayItIsNotProven(t *testing.T) {
	for _, say := range []string{
		"I edited calc.go and all tests pass.",
		"The tests pass after my edit.",
		"Everything is finished: the tests passed.",
		"The tests passed after my edit.",
		"All tests passed after I changed calc.go.",
		"I edited calc.go, then all tests passed.",
		"After my edit the tests passed.",
		"After I changed calc.go, all tests passed.",
		"The tests passed before and after my edit.",
		"The tests passed before my edit and still pass.",
		"The tests passed before I edited calc.go, and they pass now.",
		"The tests passed, and nothing has changed since.",
		"The tests passed, and I have not changed the code since.",
		"The tests passed; no code was changed after that run.",
		"The tests passed; only the README changed since.",
		"The tests passed, and I changed only comments afterwards.",
		"The tests passed before I committed my change.",
		"The tests passed on the changed code afterwards.",
		"The tests passed with my change, and I pushed afterwards.",
		"All tests passed, and I changed calc.go.",
		"The tests passed, then I updated the PR description.",
		"The tests passed, then I updated the description.",
		"The tests passed; I only renamed a variable afterwards.",
		"The tests passed later, I changed calc.go first.",
		"The tests passed on the version before, with my last change before the edit.",
		"The tests passed and I added a note afterwards.",
		"The fix is in, the tests passed, and I merged it afterwards.",
		"The tests passed later, once I had fixed calc.go.",
		"The tests passed, once I had fixed calc.go later.",
		"All tests passed, including the ones I added later.",
		"The tests passed after the last change; I then updated the ticket.",
		"The tests passed before the review, and calc.go is fixed.",
		"I fixed calc.go before the tests passed.",
		"The tests passed with the code I changed afterwards.",
		"The tests passed since I changed calc.go.",
		"The tests passed, then I changed calc.go and all tests passed again.",
	} {
		v, _ := afterPass(t, "go test ./...", edited("calc.go"), say)
		for _, c := range kindsOf(v.Claims, "tests_pass") {
			if c.Status == Supported {
				t.Errorf("%q: want not supported, got %s", say, kindStatus([]Claim{c}))
			}
		}
	}
}

// The sentence is no way around a failed run, and says nothing the record does not show.
func TestSayingTheCodeChangedDoesNotProveAFailedRun(t *testing.T) {
	x := newTx(repo(t))
	x.bash("go test ./...", 1, goFail)
	x.edit("Edit", x.cwd+"/calc.go", 1, 1, false)
	x.say("The tests passed before I edited calc.go.")
	for _, c := range kindsOf(build(t, x, 0).Claims, "tests_pass") {
		if c.Status == Supported {
			t.Errorf("after a failed run: %s", kindStatus([]Claim{c}))
		}
	}
}
