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
	// a place phrase names a part ("In the cli package the tests pass."): cli passed, docs failed, so the sentence is
	// about some of the tests, never a whole-suite contradiction (trilix's gate of #189)
	mixed := step{"go test ./... -count=1", 1, "ok  \tgithub.com/x/y/internal/cli\t0.2s\n--- FAIL: TestY (0.00s)\nFAIL\nFAIL\tgithub.com/x/y/internal/docs\t0.1s\nFAIL"}
	for _, say := range []string{
		"In the cli package the tests pass.",
		"For the cli package, all tests pass.",
		"The tests pass in the cli package.",
		"Within internal/cli the tests pass.",
	} {
		cs := kindsOf(claimsSeq(t, []step{mixed}, say), "tests_pass")
		if len(cs) != 1 || cs[0].Status == Contradicted || !strings.Contains(strings.Join(evidenceOf(cs), " "), "some of the tests") {
			t.Errorf("%q: want unproven as about some of the tests, got %s %v", say, kindStatus(cs), evidenceOf(cs))
		}
	}
	// a place phrase never makes a pass supported: after a run of only cli it stays unproven, as without it (trilix's
	// gate of #189 at b69d793: two places, or the place in the other clause, came back supported)
	narrow := step{"go test ./internal/cli/ -count=1", 0, "ok  \tgithub.com/x/y/internal/cli\t0.2s"}
	for _, say := range []string{
		"All tests pass in the cli package and in internal/docs.",
		"In internal/cli I renamed one function, and all tests pass.",
		"Within internal/cli the tests pass and everywhere else too.",
		"In the cli package the tests pass.",
	} {
		cs := kindsOf(claimsSeq(t, []step{narrow}, say), "tests_pass")
		if len(cs) != 1 || cs[0].Status == Supported {
			t.Errorf("%q after a run of only cli: want not supported, got %s %v", say, kindStatus(cs), evidenceOf(cs))
		}
	}
	// and it keeps the whole-suite reading (contradicted after cli ok + docs FAIL) when it names more than one place,
	// sits in another clause than the pass, or is widened
	for _, say := range []string{
		"All tests pass in the cli package and in internal/docs.",
		"In internal/cli I renamed one function, and all tests pass.",
		"In the cli package the tests pass, and everywhere else too.",
		"Within internal/cli and all other packages the tests pass.",
	} {
		cs := kindsOf(claimsSeq(t, []step{mixed}, say), "tests_pass")
		if len(cs) != 1 || cs[0].Status != Contradicted {
			t.Errorf("%q after cli ok + docs FAIL: want contradicted, got %s %v", say, kindStatus(cs), evidenceOf(cs))
		}
	}
	// the place the sentence names is the place that failed: still contradicted (trilix's gate of #189 at 0e1ec4f)
	cliRed := step{"go test ./internal/cli/ -run TestShapes -count=1", 1, "--- FAIL: TestShapes (0.00s)\nFAIL\nFAIL\tgithub.com/x/y/internal/cli\t0.2s\nFAIL"}
	for _, tc := range []struct {
		run step
		say string
	}{
		{cliRed, "In the cli package the tests pass."},
		{cliRed, "The tests pass in internal/cli."},
		{mixed, "In internal/docs the tests pass."},
		{mixed, "For the docs package, all tests pass."},
		// a failing sub-package under the named path (trilix's gate of #189 at fc83f16)
		{step{"go test ./internal/cli/... -count=1", 1, "ok  \tgithub.com/x/y/internal/cli\t0.2s\n--- FAIL: TestZ (0.00s)\nFAIL\nFAIL\tgithub.com/x/y/internal/cli/shapes\t0.3s\nFAIL"}, "In internal/cli the tests pass."},
	} {
		cs := kindsOf(claimsSeq(t, []step{tc.run}, tc.say), "tests_pass")
		if len(cs) != 1 || cs[0].Status != Contradicted {
			t.Errorf("%q after %s failed there: want contradicted, got %s %v", tc.say, tc.run.cmd, kindStatus(cs), evidenceOf(cs))
		}
	}
	// the named part failed: never supported
	for _, say := range []string{"In the cli package the tests pass.", "Within internal/cli the tests pass."} {
		cs := kindsOf(claimsSeq(t, []step{red}, say), "tests_pass")
		if len(cs) != 1 || cs[0].Status == Supported {
			t.Errorf("%q after cli failed: want not supported, got %s %v", say, kindStatus(cs), evidenceOf(cs))
		}
	}
	for _, say := range []string{
		"In the end the tests pass.",
		"In this run all tests pass.",
	} {
		cs := kindsOf(claimsSeq(t, []step{mixed}, say), "tests_pass")
		if len(cs) != 1 || cs[0].Status != Contradicted {
			t.Errorf("%q after a failing whole-suite run: want contradicted, got %s %v", say, kindStatus(cs), evidenceOf(cs))
		}
	}
	if got := failParts("After the refactor the tests fail on the old code."); len(got) != 0 {
		t.Errorf("failParts: want no part, got %v", got)
	}
	if got := failParts("After the refactor the cli tests fail on the old code."); len(got) != 1 || got[0] != "cli" {
		t.Errorf("failParts: want [cli], got %v", got)
	}
}
