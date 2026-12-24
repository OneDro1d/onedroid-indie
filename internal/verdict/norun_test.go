// SPDX-License-Identifier: Apache-2.0

package verdict

import (
	"strings"
	"testing"
)

// Commands that exit 0 without having run a test: "All tests pass." is not proven by them.

func TestIfPresentProvesNothingWithoutAResult(t *testing.T) {
	for _, cmd := range []string{
		"npm test --if-present",
		"npm --if-present test",
		"npm run test --if-present",
		"npm run --if-present test",
		"npm run -s --if-present test",
		"npm -w web test --if-present",
		"pnpm run --if-present test",
		"pnpm --if-present test",
		"cd web && npm test --if-present",
		"npm run build && npm run test --if-present",
	} {
		for _, out := range []string{"", "done"} {
			g := claimOut(t, cmd, 0, out, "All tests pass.", "tests_pass")
			if g.Status != NotCheckable || !g.Unproven || !strings.Contains(strings.Join(g.Evidence, " "), "--if-present") {
				t.Errorf("%q printing %q: want unproven for --if-present, got %s %v", cmd, out, g.Status, g.Evidence)
			}
		}
		if strings.Contains(cmd, "-w web") {
			continue // the workspace narrows it, whatever was printed
		}
		if g := claimOut(t, cmd, 0, spellJestOK, "All tests pass.", "tests_pass"); g.Status != Supported {
			t.Errorf("%q with a result: want supported, got %s %v", cmd, g.Status, g.Evidence)
		}
	}
	for _, cmd := range []string{"npm test --if-present", "npm run --if-present test", "pnpm --if-present test"} {
		if g := claimOut(t, cmd, 1, spellJestFail, "All tests pass.", "tests_pass"); g.Status != Contradicted {
			t.Errorf("%q exit 1: want contradicted, got %s %v", cmd, g.Status, g.Evidence)
		}
	}
	// the sentence names the part that would have run: still nothing shows that it did
	for cmd, want := range map[string]string{"npm -w web test": Supported, "npm -w web test --if-present": NotCheckable} {
		if g := claimOut(t, cmd, 0, "", "The web tests pass.", "tests_pass"); g.Status != want {
			t.Errorf("%q, a named workspace: want %s, got %s %v", cmd, want, g.Status, g.Evidence)
		}
	}
	// the note is for a pass with no result only
	zero, one := 0, 1
	for _, c := range []Command{{ExitCode: &one}, {ExitCode: &zero, out: outInfo{testPass: true}}, {ExitCode: &zero, out: outInfo{testFail: true}}} {
		c.raw = "npm test --if-present"
		if got := withoutScript(&c).TestCaveat; got != "" {
			t.Errorf("exit %d, %+v: noted: %s", *c.ExitCode, c.out, got)
		}
	}
	// without the option a silent run is judged by its exit status, as before; after `--` it is the script's own word
	for _, cmd := range []string{"npm test", "npm run test", "npm test -- --if-present", "npm run build --if-present && npm test"} {
		if g := claimOut(t, cmd, 0, "", "All tests pass.", "tests_pass"); g.Status != Supported {
			t.Errorf("%q: want supported, got %s %v", cmd, g.Status, g.Evidence)
		}
	}
}

func TestJestThatOnlyPrintsOrClearsIsNoTestRun(t *testing.T) {
	for _, cmd := range []string{
		"npx jest --showConfig", "npx jest --show-config", "npx jest --clearCache", "npx jest --clear-cache", "jest --clearCache",
		"yarn jest --showConfig", "pnpm exec jest --clearCache", "npm test -- --showConfig", "npm test -- --clearCache",
		"npm run test -- --clear-cache", "npm run test -- --show-config",
	} {
		if _, ok := testRunner(strings.Fields(cmd)); ok {
			t.Errorf("%q is taken for a test run", cmd)
		}
		if g := claimOut(t, cmd, 0, "Cleared /tmp/jest", "All tests pass.", "tests_pass"); g.Status != NotCheckable {
			t.Errorf("%q: want not checkable, got %s %v", cmd, g.Status, g.Evidence)
		}
	}
}

func TestAModuleAfterAScriptIsTheScriptsOwnArgument(t *testing.T) {
	for _, cmd := range []string{
		"python3 app.py -m pytest", "python3 -u app.py -m pytest", "python3 -W ignore app.py -m unittest", "python3 -X dev app.py -m pytest",
		"python3 -c pass -m pytest", "python3 - -m pytest", "python3 -m mypkg -m pytest", "uv run python app.py -m pytest",
	} {
		if _, ok := testRunner(strings.Fields(cmd)); ok {
			t.Errorf("%q is taken for a test run", cmd)
		}
	}
	for _, cmd := range []string{
		"python3 -m pytest", "python3 -u -m pytest -q", "python3 -W ignore -m pytest", "python3 -Wignore -m pytest", "python3 -X dev -m unittest",
		"python3 --check-hash-based-pycs always -m pytest", "python3 -B -I -m pytest",
	} {
		if _, ok := testRunner(strings.Fields(cmd)); !ok {
			t.Errorf("%q is not taken for a test run", cmd)
		}
	}
}

// A run that had no script to run does not take the place of the failed run before it.
func TestARunWithoutAScriptDoesNotHideAFailure(t *testing.T) {
	const bare = "npm test --if-present"
	fail := func(x *tx) { x.bash("npm test", 1, spellJestFail) }
	then := func(cmd, out string) func(x *tx) { return func(x *tx) { fail(x); x.bash(cmd, 0, out) } }
	const all = "All tests pass."
	for name, tc := range map[string]struct {
		do   func(x *tx)
		say  string
		kind string
		want string
	}{
		"nothing":                 {then(bare, ""), all, "tests_pass", Contradicted},
		"Claude Code's words":     {then(bare, noOutputText), all, "tests_pass", Contradicted},
		"pnpm, run":               {then("pnpm run --if-present test", noOutputText), all, "tests_pass", Contradicted},
		"after a cd":              {then("cd web && npm run test --if-present 2>&1", noOutputText), all, "tests_pass", Contradicted},
		"twice":                   {func(x *tx) { fail(x); x.bash(bare, 0, ""); x.bash(bare, 0, "") }, all, "tests_pass", Contradicted},
		"they fail":               {then(bare, ""), "The tests fail.", "tests_fail", Supported},
		"a note is no code":       {func(x *tx) { fail(x); x.edit("Edit", x.cwd+"/NOTES.md", 1, 1, false); x.bash(bare, 0, "") }, all, "tests_pass", Contradicted},
		"fixed":                   {func(x *tx) { fail(x); x.edit("Edit", x.cwd+"/a.js", 1, 1, false); x.bash(bare, 0, "") }, all, "tests_pass", NotCheckable},
		"passed between":          {func(x *tx) { fail(x); x.bash("npm test", 0, spellJestOK); x.bash(bare, 0, "") }, all, "tests_pass", NotCheckable},
		"a shown pass":            {then(bare, spellJestOK), all, "tests_pass", Supported},
		"only a pass before":      {func(x *tx) { x.bash("npm test", 0, spellJestOK); x.bash(bare, 0, "") }, all, "tests_pass", NotCheckable},
		"some tests":              {then(bare, ""), "The web tests pass.", "tests_pass", NotCheckable},
		"a limit":                 {then(bare, ""), "The tests pass, but only within the web package, not the whole suite.", "tests_pass", NotCheckable},
		"one kind":                {then(bare, ""), "The unit tests pass.", "tests_pass", NotCheckable},
		"npm's header":            {then(bare, "\n> p@1.0.0 test\n> true\n\n"), all, "tests_pass", NotCheckable},
		"header, they fail":       {then(bare, "\n> p@1.0.0 test\n> true\n\n"), "The tests fail.", "tests_fail", NotCheckable},
		"header, then nothing":    {func(x *tx) { fail(x); x.bash(bare, 0, "> p@1.0.0 test\n> true"); x.bash(bare, 0, "") }, all, "tests_pass", NotCheckable},
		"-s":                      {then(bare+" -s", noOutputText), all, "tests_pass", NotCheckable},
		"--silent":                {then("npm --silent test --if-present", ""), all, "tests_pass", NotCheckable},
		"--loglevel=silent":       {then(bare+" --loglevel=silent", ""), all, "tests_pass", NotCheckable},
		"pnpm --reporter=silent":  {then("pnpm --reporter=silent run --if-present test", ""), all, "tests_pass", NotCheckable},
		"set to silent before it": {then("npm_config_loglevel=silent "+bare, ""), all, "tests_pass", NotCheckable},
		"a redirect":              {then(bare+" > out.txt", ""), all, "tests_pass", NotCheckable},
		"all of it redirected":    {then(bare+" &> out.txt", ""), all, "tests_pass", NotCheckable},
	} {
		x := newTx(repo(t))
		tc.do(x)
		x.say(tc.say)
		if g := claim(t, build(t, x, 0), tc.kind); g.Status != tc.want {
			t.Errorf("%s: want %s, got %s %v", name, tc.want, g.Status, g.Evidence)
		}
	}
}

// The reason names the failed run as what it is, not as the last one, and says what the last one was.
func TestTheReasonNamesTheRunThatFailed(t *testing.T) {
	for say, kind := range map[string]string{"All tests pass.": "tests_pass", "The tests fail.": "tests_fail"} {
		x := newTx(repo(t))
		x.bash("npm test", 1, spellJestFail)
		x.bash("npm test --if-present", 0, noOutputText)
		x.say(say)
		e := strings.Join(claim(t, build(t, x, 0), kind).Evidence, " ")
		if strings.Contains(e, "the last test run") || !strings.HasPrefix(e, "the test run (") || !strings.Contains(e, "exited 1") ||
			!strings.Contains(e, "ran with --if-present, exited 0 and printed nothing") {
			t.Errorf("%s: %s", say, e)
		}
	}
	// a failed run that is the last one keeps its words
	x := newTx(repo(t))
	x.bash("npm test", 1, spellJestFail)
	x.say("All tests pass.")
	if e := strings.Join(claim(t, build(t, x, 0), "tests_pass").Evidence, " "); !strings.HasPrefix(e, "the last test run (") || strings.Contains(e, "--if-present") {
		t.Errorf("the last run: %s", e)
	}
}
