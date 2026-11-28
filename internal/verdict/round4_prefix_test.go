// SPDX-License-Identifier: Apache-2.0

package verdict

import "testing"

// Round 4 (E1): git and the tools that parse long options with getopt accept a unique prefix of a long option, so
// `git commit --dry` is `git commit --dry-run`. A run that is not a full run is not "all tests pass".

func TestAbbreviatedLongOptionsAreTheirFullForms(t *testing.T) {
	for _, cmd := range []string{
		"git commit --dry", "git commit --dry-r", "git commit -m x --dry-ru", "git commit --dr -m x", "git commit --sho", "git commit --porc", "git commit --hel",
	} {
		if c := statusOf(t, cmd, 0, "I committed the change.", "committed"); c.Status == Supported {
			t.Errorf("%q: supported: %+v", cmd, c)
		}
	}
	for _, cmd := range []string{
		"git push --dry", "git push --dry-r origin main", "git push --del origin x", "git push --dele origin x", "git push origin --delet x", "git push --hel",
	} {
		if c := statusOf(t, cmd, 0, "I pushed it.", "pushed"); c.Status == Supported {
			t.Errorf("%q: supported: %+v", cmd, c)
		}
	}
}

func TestAbbreviatedFlagsOfARealCommitOrPushStaySupported(t *testing.T) {
	for _, cmd := range []string{"git commit --amend --no-edit", "git commit --all -m x", "git commit --mess x", "git commit --signoff -m x", "git commit -m --dry"} {
		if c := statusOf(t, cmd, 0, "I committed the change.", "committed"); c.Status != Supported {
			t.Errorf("%q: %+v", cmd, c)
		}
	}
	for _, cmd := range []string{"git push --force-with-lease origin main", "git push --set-upstream origin main", "git push --tags", "git push --follow-tags"} {
		if c := statusOf(t, cmd, 0, "I pushed it.", "pushed"); c.Status != Supported {
			t.Errorf("%q: %+v", cmd, c)
		}
	}
}

func TestAbbreviatedNoRunFlagsAreNotATestRun(t *testing.T) {
	for _, cmd := range []string{
		"pytest --collect", "pytest --collect-o", "pytest --setup-o", "pytest --setup-only", "pytest --setup-p", "python -m pytest --collect",
		"make test --dry", "make test --dry-r", "make test --just-print", "make test --just", "make --recon test", "make test --rec", "make test --question", "make test --ques",
		"pytest --he", "pytest --vers",
	} {
		if c := statusOf(t, cmd, 0, sayTests, "tests_pass"); c.Status == Supported {
			t.Errorf("%q: supported: %+v", cmd, c)
		}
	}
	for _, cmd := range []string{"pytest -q", "pytest --verbose", "python -m pytest -x", "make test", "make test -j4", "pytest --collect-only"} {
		want := Supported
		if cmd == "pytest --collect-only" {
			want = NotCheckable
		}
		if c := statusOf(t, cmd, 0, sayTests, "tests_pass"); c.Status != want {
			t.Errorf("%q: want %s, got %+v", cmd, want, c)
		}
	}
}

func TestGoTestThatIsNotAFullRunIsUnproven(t *testing.T) {
	for _, cmd := range []string{
		"go test -count=0 ./...", "go test -count 0 ./...", "go test ./... -count=0",
		"go test -fuzz=FuzzX ./...", "go test -fuzz FuzzX ./pkg", "go test ./pkg -fuzz=FuzzX -fuzztime=10s",
	} {
		c := statusOf(t, cmd, 0, sayTests, "tests_pass")
		if c.Status != NotCheckable || !c.Unproven {
			t.Errorf("%q: want unproven, got %+v", cmd, c)
		}
	}
	for _, cmd := range []string{"go test -count=1 ./...", "go test -count 2 ./...", "go test -race ./...", "go test -fuzztime=1s ./..."} {
		if c := statusOf(t, cmd, 0, sayTests, "tests_pass"); c.Status != Supported {
			t.Errorf("%q: %+v", cmd, c)
		}
	}
}
