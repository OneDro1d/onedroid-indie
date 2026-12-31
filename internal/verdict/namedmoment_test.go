// SPDX-License-Identifier: Apache-2.0

package verdict

import (
	"path/filepath"
	"testing"
)

func TestAClaimThatNamesItsMoment(t *testing.T) {
	for say, want := range map[string]bool{
		"The tests passed after the repair of parse().":          true,
		"After the repair of parse() the tests passed.":          true,
		"After I fixed parse(), all 5 tests passed.":             true,
		"The tests passed after I fixed parse()":                 true,
		"The unit tests passed again after the edit of calc.py.": true,
		"All 12 tests passed once parse() was corrected.":        true,
		"The full suite passed following the fix in calc.py.":    true,
		"The tests passed after fixing the failing test.":        true,
		"The tests pass after the repair of parse().":            false,
		"All tests pass.": false,
		"The tests pass again, they passed after the repair of parse().": false,
		"The tests pass now.":                                        false,
		"All tests passed.":                                          false,
		"The tests passed after my last edit.":                       false,
		"The tests passed after the final fix.":                      false,
		"The tests passed after all the fixes.":                      false,
		"The tests passed after my changes.":                         false,
		"The tests passed after every change.":                       false,
		"The tests passed after the repair, and nothing else moved.": false,
		"The tests passed after the repair and the code works.":      false,
		"The tests now passed after the repair of parse().":          false,
		"The tests passed after a coffee.":                           false,
		"The tests passed after the repair. They still do.":          false,
		"The tests passed after the repair and still pass.":          false,
		"The build passed after the repair of parse().":              false,
		"The tests passed after the repair; ready to merge.":         false,
		"The tests had not passed after the repair of parse().":      false,
	} {
		if got := namesItsMoment(say); got != want {
			t.Errorf("%q: %v, want %v", say, got, want)
		}
	}
}

func TestAPassAfterANamedChangeNeedsThatChangeInTheRecord(t *testing.T) {
	const say = "The tests passed after the repair of parse()."
	for _, c := range []struct {
		name                 string
		before, after, other bool // an edit before the run, after it, and before it in another repository
		want                 bool
	}{
		{"changed before and after", true, true, false, true},
		{"changed only after", false, true, false, false},
		{"changed only before: nothing is stale", true, false, false, false},
		{"the change before was somewhere else", false, true, true, false},
	} {
		d := repo(t)
		x := newTx(d)
		if c.before {
			x.edit("Edit", filepath.Join(d, "a.py"), 1, 1, false)
		}
		if c.other {
			x.edit("Edit", filepath.Join(repo(t), "a.py"), 1, 1, false)
		}
		id := x.bash("pytest", 0, "3 passed in 0.10s")
		if c.after {
			x.edit("Edit", filepath.Join(d, "a.py"), 1, 1, false)
		}
		x.say("Done.")
		v := build(t, x, 0)
		if got := v.PassedAfterNamedChange(id, say); got != c.want {
			t.Errorf("%s: %v, want %v", c.name, got, c.want)
		}
		if v.PassedAfterNamedChange("toolu_none", say) || v.PassedAfterNamedChange(id, "All tests pass.") {
			t.Errorf("%s: another run, or a claim that names no moment, is taken", c.name)
		}
	}
}
