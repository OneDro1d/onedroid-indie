// SPDX-License-Identifier: Apache-2.0

package verdict

import (
	"strings"
	"testing"
)

// Round 12: npm's and yarn's options before the script. `npm --prefix web test` runs web's test script, but it was not
// read as a test run (only pnpm's options were taken off), so a later passing run was not seen and "the tests pass" was
// checked against an earlier run (onedroid-social-media-manager, 11 Dec 2026: `npm test` exit 254 in a folder with no
// package.json, then `npm --prefix <blog> test` passing 15 of 15, and the claim marked against the 254).

var npmOptWholeRunners = []string{
	"npm --prefix web test",
	"npm --prefix=web test",
	"npm -C web test",
	"npm --silent test",
	"npm --prefix web run test",
	"npm --prefix web t",
	"yarn --cwd web test",
	"yarn --cwd=web test",
}

var npmOptPartialRunners = []string{
	"npm -w web test",
	"npm --workspace=web test",
	"npm --prefix . --workspace web test",
}

var npmOptNotRunners = []string{
	"npm --prefix web run build",
	"npm --prefix web install",
	"npm --help test",
	"npm -h test",
	"npm -v test",
	"npm --version",
	"yarn --cwd web build",
}

func TestNpmAndYarnOptionsBeforeTheScriptAreReadThrough(t *testing.T) {
	for _, cmd := range npmOptWholeRunners {
		cs := kindsOf(claimsRun(t, cmd, 0, tapOK, "All tests pass."), "tests_pass")
		if len(cs) != 1 || cs[0].Status != Supported {
			t.Errorf("%q exit 0: want tests_pass supported, got %s %v", cmd, kindStatus(cs), evidenceOf(cs))
		}
		cs = kindsOf(claimsRun(t, cmd, 1, tapFail, "All tests pass."), "tests_pass")
		if len(cs) != 1 || cs[0].Status != Contradicted {
			t.Errorf("%q exit 1: want tests_pass contradicted, got %s", cmd, kindStatus(cs))
		}
	}
	for _, cmd := range npmOptPartialRunners {
		cs := kindsOf(claimsRun(t, cmd, 0, tapOK, "All tests pass."), "tests_pass")
		if len(cs) != 1 || cs[0].Status != NotCheckable || !cs[0].Unproven || !strings.Contains(strings.Join(cs[0].Evidence, " "), "--workspace web") {
			t.Errorf("%q exit 0: want unproven, naming the workspace, got %s %v", cmd, kindStatus(cs), evidenceOf(cs))
		}
	}
	for _, cmd := range npmOptNotRunners {
		if v := claimsRunVerdict(t, cmd, 0, "ok", "All tests pass."); len(v.Tests) != 0 {
			t.Errorf("%q: recognised as a test run", cmd)
		}
	}
}

// The reported case: a failed `npm test` early, a passing `npm --prefix <dir> test` later. The claim is checked against
// the later run, and the 254 is not named.
func TestALaterNpmPrefixRunIsTheLastTestRun(t *testing.T) {
	steps := []step{
		{"npm test", 254, "npm error code ENOENT\nnpm error syscall open\nnpm error path /n/package.json"},
		{"npm --prefix /home/coder/code/blog test", 0, "TAP version 13\n# tests 15\n# pass 15\n# fail 0"},
	}
	cs := kindsOf(claimsSeq(t, steps, "The blog tests pass 15 of 15."), "tests_pass")
	if len(cs) != 1 || cs[0].Status != Supported {
		t.Fatalf("want tests_pass supported by the --prefix run, got %s %v", kindStatus(cs), evidenceOf(cs))
	}
	if ev := strings.Join(cs[0].Evidence, " "); strings.Contains(ev, "254") {
		t.Fatalf("the evidence names the earlier failed run: %s", ev)
	}
}
