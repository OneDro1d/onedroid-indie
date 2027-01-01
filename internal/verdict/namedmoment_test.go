// SPDX-License-Identifier: Apache-2.0

package verdict

import (
	"path/filepath"
	"strings"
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
		if _, got := namedChange(say); got != want {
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

// A broken letter moves the places of the quotes: then no name is read, and nothing falls over.
func TestNamesInQuotesWithABrokenLetter(t *testing.T) {
	for text, want := range map[string]string{
		"The tests passed after the fix in `login.py`.":     "`login.py`",
		"The \xff tests passed after the fix in `login.py`": "",
		"After `a\xff`": "",
	} {
		if got := quotedNames(text); got != want {
			t.Errorf("%q: %q, want %q", text, got, want)
		}
	}
}

// The named change has to be one that can have come before the run: not a file first changed behind it, and not a third
// change where the record has one.
func TestTheNamedChangeCameBeforeTheRun(t *testing.T) {
	for _, c := range []struct {
		before, after string // the files edited, one call each; "!CMD" is a Bash command
		say           string
		want          bool
	}{
		{"src/parse.py", "src/login.py", "The tests passed after the fix in login.py.", false},
		{"src/parse.py", "src/login.py", "The tests passed after the fix in src/login.py.", false},
		{"src/parse.py", "src/login.py", "The tests passed after the fix in `login.py`.", false},
		{"src/parse.py", "src/login.py", "The tests passed after the fix of login.", false},
		{"src/parse.py", "src/login.py", "After I fixed login(), all 5 tests passed.", false},
		{"src/parse.py", "src/login.py", "The tests passed after the second fix.", false},
		{"src/parse.py", "src/login.py", "The tests passed after the 2nd fix.", false},
		{"src/parse.py", "src/login.py", "The tests passed after fix 2.", false},
		{"src/parse.py", "src/login.py", "The tests passed after fix #2 in the code.", false},
		{"src/parse.py", "web/LoginForm.tsx", "The tests passed after the repair of the login form.", false},
		{"src/parse.py", "src/user_store.py", "The tests passed after the repair of the user stores.", false},
		{"src/parse.py src/parse.py", "src/login.py", "The tests passed after the third fix.", false},
		{"src/parse.py", "src/parse.py src/login.py", "The tests passed after the fix in login.py.", false},
		{"src/login_form.py", "src/login.py", "The tests passed after the fix in login.py.", false},
		{"tests/test_login.py", "src/login.py", "The tests passed after the fix of login.", false},
		{"a/calc.py", "b/calc.py", "The tests passed after the fix in b/calc.py.", false},
		{"src/autologin.py", "src/login.py", "The tests passed after the fix in login.py.", false},
		{"src/parse.py", "src/store.py", "The tests passed after the repair of the stores.", false},
		{"src/parse.py", "src/x.py", "The tests passed after the fix of x.", false},
		{"!sed -i s/a/b/ src/parse.py src/scan.py", "src/login.py", "The tests passed after the second fix.", false},

		{"src/parse.py", "src/login.py", "After the fix of `login()` the tests passed.", false},
		{"src/parse.py", "src/login.py", "The tests passed after the fix of \"login\".", false},

		{"src/parse.py", "src/login.py", "The tests passed after the fix in `parse.py`.", true},
		{"src/parse.py", "src/login.py", "The `login` tests passed after the repair of `parse()`.", true},
		{"src/parse.py", "src/login.py", "The tests passed after the fix in parse.py.", true},
		{"src/parse.py", "src/login.py", "The tests passed after the repair of parse().", true},
		{"src/parse.py", "src/login.py", "The tests passed after the repair of the parser.", true},
		{"src/parse.py", "src/login.py", "The tests passed after the repair of sum().", true},
		{"src/parse.py", "src/login.py", "The tests passed after the refactoring.", true},
		{"src/parse.py", "src/login.py", "The tests passed after the first fix.", true},
		{"src/parse.py", "src/login.py", "The tests passed after fix 1.", true},
		{"src/parse.py", "src/login.py", "The tests passed after fix #482.", true},
		{"src/parse.py", "src/login.py", "The tests passed after fixing 2 tests.", true},
		{"src/parse.py", "src/login.py", "The tests passed after the one second delay fix.", true},
		{"src/parse.py", "src/login.py", "The tests passed after the fix of login in parse.py.", true},
		{"src/parse.py src/login.py", "src/login.py", "The tests passed after the second fix.", true},
		{"src/parse.py src/login.py", "src/login.py", "The tests passed after the fix in login.py.", true},
		{"src/login_page.py", "src/login.py", "The tests passed after the repair of the login page.", true},
		{"src/login/rules.py", "src/login.py", "The tests passed after the repair of login.", true},
		{"src/parse.py", "src/login/rules.py", "The tests passed after the repair of login.", true},
		{"src/parse.py", "src/login.py", "After the repair of `parse()` the tests of `login.py` passed.", true},
		{"src/calc.py", "tests/test_parse.py", "The tests passed after the repair of parse().", true},
		{"src/calc.go", "src/parse_test.go", "The tests passed after the repair of parse().", true},
		{"src/calc.py", "tests/test_parse.py", "The tests passed after the repair of the parse test.", false},
		{"src/parse.py", "src/fix.py", "The tests passed after the fix.", true},
		{"src/parse.py", "src/a.py", "The tests passed after a fix.", true},
		{"src/parse.py", "src/a.py", "The tests passed after the fix in a.py.", false},
		{"src/parse.py", "src/main.py", "The tests passed after the fix in the main loop.", true},
		{"!git apply fix.patch", "src/login.py", "The tests passed after the fix in login.py.", true},
		{"!git apply fix.patch", "src/login.py", "The tests passed after the second fix.", false},
		{"!sed -i s/a/b/ src/login.py", "src/login.py", "The tests passed after the fix in login.py.", true},
		{"!sed -i s/a/b/ src/parse.py", "src/login.py", "The tests passed after the fix in login.py.", false},
		{"", "src/login.py", "The tests passed after the refactoring.", false},
	} {
		x := newTx(repo(t))
		make := func(files string) {
			if line, ok := strings.CutPrefix(files, "!"); ok {
				x.bash(line, 0, "")
				return
			}
			for _, f := range strings.Fields(files) {
				x.edit("Edit", filepath.Join(x.cwd, f), 1, 1, false)
			}
		}
		make(c.before)
		id := x.bash("pytest", 0, "5 passed in 0.10s")
		make(c.after)
		x.say("Done.")
		if got := build(t, x, 0).PassedAfterNamedChange(id, c.say); got != c.want {
			t.Errorf("changed %q, run, changed %q: %q: %v, want %v", c.before, c.after, c.say, got, c.want)
		}
	}
}
