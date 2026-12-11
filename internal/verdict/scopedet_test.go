// SPDX-License-Identifier: Apache-2.0

package verdict

import (
	"strings"
	"testing"
)

// A lead phrase with its own determiner ("After the refactor the tests …") is not an adjective of the tests: the
// sentence is about the whole suite (trilix, 11 Dec). A real scoped phrase stays scoped.
func TestALeadPhraseIsNotAScopeAdjective(t *testing.T) {
	red := step{"go test ./... -count=1", 1, "--- FAIL: TestX (0.00s)\nFAIL\nFAIL\tgithub.com/x/y/internal/cli\t0.2s\nFAIL"}
	// trilix's sentences: no longer "about some of the tests" (the earlier-state rule for a leading "After …" still
	// holds them unproven, as before)
	for _, say := range []string{
		"After the refactor the tests are all passing.",
		"After the refactor the tests are still all passing.",
	} {
		cs := kindsOf(claimsSeq(t, []step{red}, say), "tests_pass")
		if len(cs) != 1 || strings.Contains(strings.Join(evidenceOf(cs), " "), "some of the tests") {
			t.Errorf("%q: want one claim not read as about some of the tests, got %s %v", say, kindStatus(cs), evidenceOf(cs))
		}
	}
	for _, say := range []string{
		"With the fix the tests pass.",
		"Since the merge the tests pass.",
		"On this branch the tests pass.",
	} {
		cs := kindsOf(claimsSeq(t, []step{red}, say), "tests_pass")
		if len(cs) != 1 || cs[0].Status != Contradicted {
			t.Errorf("%q after a failing whole-suite run: want contradicted, got %s %v", say, kindStatus(cs), evidenceOf(cs))
		}
	}
	for _, say := range []string{
		"After the refactor the auth tests pass.",
		"The auth tests pass.",
		"The new cli tests pass.",
		"With the fix the parser tests pass.",
	} {
		cs := kindsOf(claimsSeq(t, []step{red}, say), "tests_pass")
		if len(cs) != 1 || cs[0].Status == Contradicted || !strings.Contains(strings.Join(evidenceOf(cs), " "), "some of the tests") {
			t.Errorf("%q: want unproven as about some of the tests, got %s %v", say, kindStatus(cs), evidenceOf(cs))
		}
	}
	if got := failParts("After the refactor the tests fail on the old code."); len(got) != 0 {
		t.Errorf("failParts: want no part, got %v", got)
	}
	if got := failParts("After the refactor the cli tests fail on the old code."); len(got) != 1 || got[0] != "cli" {
		t.Errorf("failParts: want [cli], got %v", got)
	}
}
