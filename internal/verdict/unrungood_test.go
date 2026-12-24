// SPDX-License-Identifier: Apache-2.0

package verdict

import (
	"encoding/json"
	"testing"
)

// saysUnrunGood: one of the claims says that a command which never ran went well, also after the verdict was saved and
// read back, as the Stop reads it.
func saysUnrunGood(t *testing.T, all []Claim) bool {
	t.Helper()
	b, err := json.Marshal(all)
	if err != nil {
		t.Fatal(err)
	}
	var back []Claim
	if err := json.Unmarshal(b, &back); err != nil {
		t.Fatal(err)
	}
	for _, c := range back {
		if c.SaysUnrunCommandWorked() {
			if !c.Unproven {
				t.Errorf("not unproven: %+v", c)
			}
			return true
		}
	}
	return false
}

// A good result of a named command, with no such run in the record, is unproven and must reach the agent (trilix, 24 Dec
// 2026: an unrun build reported as fine is what Indie is for).
func TestAGoodResultOfACommandThatNeverRan(t *testing.T) {
	other := exited("toolu_1", "ls", 0, false)
	for _, s := range []string{
		"`make build` succeeded.",
		"`npm run lint` is clean.",
		"`npm run build` ran without errors.",
		"The build passes (`npm run build`).",
		"`make release` ran successfully.",
		"`make build` now works.",
		"`make build` finished, and it succeeded.",
		"The build ran fine with `make build`.",
		"The build is clean: `make build`.",
		"Once I fixed the import, `make build` succeeded.",
		"After the fix `make build` succeeded.",
		"As soon as I fixed it, `make build` was clean.",
		"I checked that `make build` succeeded.",
		"The parser is fixed and `make build` is clean.",
		"The worker is removed; `make build` succeeded.",
		"`make build` succeeded after I fixed the import.",
		"**Build:** `make build` succeeded.",
		"You wrote \"it will break\", but `make build` succeeded.",
		"I expect a review today; `make build` succeeded.",
		"`make build` succeeded when I added the import.",
		"**Checks** on the last commit: `make build` exit 0, vet quiet.",
	} {
		reds, all := redsOf(t, s, other)
		if len(reds) > 0 || !saysUnrunGood(t, all) {
			t.Errorf("%q: want unproven, and marked to go back, got %+v", s, all)
		}
	}
}

// What only names, plans, quotes or credits a command to somebody else stays as it was: unproven or not a claim, and
// nothing that must go back.
func TestACommandOnlyNamedIsNotAGoodResult(t *testing.T) {
	other := exited("toolu_1", "ls", 0, false)
	for _, s := range []string{
		"The checker marked it red because `make build` ran inside a script.",
		"The output file does show that `make build` ran.",
		"The builder ran `make build` and it succeeded.",
		"The builder's `make build` succeeded.",
		"trilix says `make build` succeeded.",
		"The builder reported that `make build` succeeded.",
		"According to the builder, `make build` succeeded.",
		"If `make build` succeeded, the tag is next.",
		"When `make build` succeeds, I push.",
		"I push once `make build` passes.",
		"I wait until `make build` passed.",
		"`make build` succeeds only if the cache is warm.",
		"`make build` should pass now.",
		"`make build` will succeed after the fix.",
		"I expect `make build` to be clean.",
		"\"`make build` succeeded.\" is the sentence it marked.",
		"The sentence \"`make build` succeeded\" is orange now.",
		"For example, `make build` succeeded is read as a claim.",
		"CI ran `make build` without errors.",
		"`make build` succeeded in CI.",
		"Did `make build` succeed?",
		// three real sentences, shortened: a description, a plan, and a result that is of something else
		"**`make build`:** this succeeds even when there is nothing to build.",
		"`make build` succeeds when the cache is warm.",
		// four more real ones: still running, no longer so, and a command that only names a log or a package
		"The suite and `make build` are running in the background; I push only if they finish clean.",
		"`make build` no longer passes against a run of `make all`, which is fine.",
		"The check of a passing `make build` log came back clean.",
		"The Python tests (37, OK) and the Go `./plugins` package (ok).",
		"**Next:** when the builder finishes, I check its work myself: I run the tests and `make build`, and read the diff.",
		"The check of the last run is clean now. A piped run (`make build | tee out`) can no longer prove it, and the claim is fine; the page says so.",
		"The page is clean: a piped run (`make build | tee out`) can no longer prove a claim.",
		"Rather than run `make build`, I read its last log, and it was clean.",
		"I did not run `make build`, but the page is clean.",
	} {
		if _, all := redsOf(t, s, other); saysUnrunGood(t, all) {
			t.Errorf("%q: want nothing that must go back, got %+v", s, all)
		}
	}
}

// Only a command with no run in the record counts: one that ran, that ran and failed, that may have run another way, or
// that the agent says it ran itself is judged by the older rules.
func TestAGoodResultOfACommandThatRanIsNotUnrun(t *testing.T) {
	for _, c := range []struct {
		say string
		ran Command
		red bool
	}{
		{"`make build` succeeded.", exited("toolu_1", "make build", 0, false), false},
		{"`make build` succeeded.", exited("toolu_1", "make build", 2, false), true},
		{"`make build` succeeded.", exited("toolu_1", "make build | tail -1", 0, false), false},
		{"I ran `make build` and it succeeded.", exited("toolu_1", "ls", 0, false), true},
		{"`scripts/check.sh a` succeeded.", exited("toolu_1", "bash /home/me/scripts/check.sh a", 0, false), false},
	} {
		reds, all := redsOf(t, c.say, c.ran)
		if saysUnrunGood(t, all) || (len(reds) > 0) != c.red {
			t.Errorf("%q after %q: got %+v", c.say, c.ran.Command, all)
		}
	}
}
