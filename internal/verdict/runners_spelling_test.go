// SPDX-License-Identifier: Apache-2.0

package verdict

import (
	"slices"
	"strings"
	"testing"
)

// Other spellings of a test command: each is the test run it stands for, so a run that failed is not overlooked.

const spellCargoOK = "test result: ok. 3 passed; 0 failed; 0 ignored; 0 measured; 0 filtered out; finished in 0.00s"
const spellCargoFail = "test result: FAILED. 2 passed; 1 failed; 0 ignored; 0 measured; 0 filtered out; finished in 0.00s"
const spellJestOK = "Tests: 3 passed, 3 total"
const spellJestFail = "Tests: 1 failed, 2 passed, 3 total"

func TestOtherSpellingsOfATestCommandAreTestRuns(t *testing.T) {
	for _, c := range []struct{ cmd, ok, fail string }{
		{"npm run -s test", spellJestOK, spellJestFail},
		{"npm run --silent test", spellJestOK, spellJestFail},
		{"npm run --prefix web test", spellJestOK, spellJestFail},
		{"npm --prefix web run -s test:unit", spellJestOK, spellJestFail},
		{"npm run-script -s test", spellJestOK, spellJestFail},
		{"yarn run --silent test", spellJestOK, spellJestFail},
		{"pnpm run --silent test", spellJestOK, spellJestFail},
		{"npx --prefix plugin jest", spellJestOK, spellJestFail},
		{"npx --yes jest", spellJestOK, spellJestFail},
		{"npx --no-install -- jest", spellJestOK, spellJestFail},
		{"npx -p jest jest", spellJestOK, spellJestFail},
		{"npx --package=jest jest", spellJestOK, spellJestFail},
		{"cargo t", spellCargoOK, spellCargoFail},
		{"cargo +nightly test", spellCargoOK, spellCargoFail},
		{"cargo +nightly t", spellCargoOK, spellCargoFail},
		{"cargo --locked test", spellCargoOK, spellCargoFail},
		{"cargo --color always test", spellCargoOK, spellCargoFail},
		{"cargo --color=always -q test", spellCargoOK, spellCargoFail},
		{"cargo +stable nextest run", spellCargoOK, spellCargoFail},
		{"xvfb-run pytest", pyOK, "1 failed, 2 passed in 0.1s"},
		{"xvfb-run -a -s x npx --yes jest", spellJestOK, spellJestFail},
		{"python3 -m tox", pyOK, "1 failed, 2 passed in 0.1s"},
		{"python3 -m nox", pyOK, "1 failed, 2 passed in 0.1s"},
		{"node node_modules/jest/bin/jest.js", spellJestOK, spellJestFail},
		{"node --experimental-vm-modules node_modules/.bin/jest", spellJestOK, spellJestFail},
		{"node ./node_modules/vitest/vitest.mjs run", spellJestOK, spellJestFail},
		{"coverage run -m pytest", pyOK, "1 failed, 2 passed in 0.1s"},
		{"coverage run --branch --source src -m pytest -q", pyOK, "1 failed, 2 passed in 0.1s"},
		{"coverage run --source=src -p --module pytest", pyOK, "1 failed, 2 passed in 0.1s"},
		{"coverage3 run -m pytest", pyOK, "1 failed, 2 passed in 0.1s"},
		{"python3 -m coverage run -m pytest", pyOK, "1 failed, 2 passed in 0.1s"},
		{"uv run coverage run -m pytest", pyOK, "1 failed, 2 passed in 0.1s"},
		{"coverage run -m unittest", unittestOK, "Ran 3 tests in 0.1s\n\nFAILED (failures=1)"},
		{"python -m coverage run -a -m unittest discover -s tests", unittestOK, "Ran 3 tests in 0.1s\n\nFAILED (failures=1)"},
	} {
		if g := claimOut(t, c.cmd, 0, c.ok, sayTests, "tests_pass"); g.Status != Supported {
			t.Errorf("%q: want supported, got %s %v", c.cmd, g.Status, g.Evidence)
		}
		if g := claimOut(t, c.cmd, 1, c.fail, sayTests, "tests_pass"); g.Status != Contradicted {
			t.Errorf("%q exit 1: want contradicted, got %s %v", c.cmd, g.Status, g.Evidence)
		}
	}
}

func TestOtherSpellingsThatRunNoTests(t *testing.T) {
	for _, cmd := range []string{
		"npm run -s build", "npm run --help test", "npm run -s", "npm run --if-present test", "yarn run --help test", "pnpm run --help test",
		"pnpm run -h test", "npm run -- test",
		"npx --prefix plugin eslint .", "npx --help jest", "npx --prefix", "npx --yes", "npx -c jest", "npx --workspace web jest",
		"cargo", "cargo +nightly", "cargo +nightly build", "cargo t --no-run", "cargo --list test", "cargo --color", "cargo tree",
		"coverage", "coverage run", "coverage run -m", "coverage run -m mypkg", "coverage run app.py -m pytest", "coverage run pytest", "coverage run --help -m pytest",
		"coverage run -h -m pytest", "coverage report -m pytest", "coverage run --source -m pytest", "coverage run --unknown -m pytest",
		"coverage run -m pytest --collect-only",
		"xvfb-run", "xvfb-run -a", "xvfb-run make build", "xvfb-run --unknown pytest", "python3 -m tox --version", "python3 -m nox --list",
		"node", "node --no-warnings", "node jest.js", "node jest/bin/jest.js", "node node_modules/jest/bin/jest.js.map", "node src/jest/bin/jest.js.map", "node --unknown node_modules/.bin/jest", "node server.js node_modules/.bin/jest", "python3 -m coverage report -m pytest", "python3 -m coverage", "coverage-badge run -m pytest",
		"python3 -m mypkg run -m pytest", "npm", "npm run", "npm exec -s test", "yarn run -s",
	} {
		if _, ok := testRunner(strings.Fields(cmd)); ok {
			t.Errorf("%q is taken for a test run", cmd)
		}
	}
}

func TestOtherSpellingsKeepWhatTheySelect(t *testing.T) {
	for _, cmd := range []string{
		"npm run -s -w web test", "npm run -s test -- -t cart", "pnpm run --filter web test", "npx --prefix plugin jest -t cart",
		"cargo t cart", "cargo +nightly test cart", "cargo --locked t -p core",
		"coverage run -m pytest -k cart",
		"xvfb-run -a pytest -k cart", "python3 -m tox -e py312", "node node_modules/jest/bin/jest.js -t cart", "coverage run --branch -m pytest tests/test_a.py", "coverage run -m unittest pkg.test_mod",
	} {
		if notes, ok := testRunner(strings.Fields(cmd)); !ok || len(notes) == 0 {
			t.Errorf("%q: want a narrowed test run, got %v %v", cmd, ok, notes)
		}
	}
}

// The words of the recorded command are shared with the other readers: reading another spelling leaves them as they were.
func TestReadingASpellingDoesNotChangeTheWords(t *testing.T) {
	for _, cmd := range []string{"npm run -s test", "cargo +nightly t", "coverage run -p -m pytest", "npx --prefix a jest"} {
		w := strings.Fields(cmd)
		testRunner(w)
		readSuite("/w", w)
		if !slices.Equal(w, strings.Fields(cmd)) {
			t.Errorf("%q became %q", cmd, w)
		}
	}
}

func TestSpellingsAreTheSameSuite(t *testing.T) {
	read := func(cmd string) suite { return readSuite("/w", strings.Fields(cmd)) }
	for _, p := range [][2]string{
		{"npm test", "npm run -s test"},
		{"npm --prefix web test", "npm run --prefix web test"},
		{"npm --prefix web test", "npm --prefix web run -s test"},
		{"cargo test", "cargo t"},
		{"cargo test", "cargo +nightly test"},
		{"cargo test -p core", "cargo --locked t -p core"},
		{"pytest", "coverage run --source src -m pytest"},
		{"pytest tests", "python3 -m coverage run -m pytest tests"},
		{"pytest tests", "uv run coverage run --branch -m pytest tests"},
		{"python3 -m unittest", "coverage run -m unittest"},
		{"python3 -m unittest", "uv run coverage run -m unittest"},
		// npx and npm exec take --prefix for the place of the program: the tests run in the current folder
		{"npx jest", "npx --prefix plugin jest"},
		{"npx jest", "npm --prefix plugin exec jest"},
		{"npx jest", "npx -p jest jest"},
		{"pytest tests", "xvfb-run -a pytest tests"},
		{"npx jest", "xvfb-run npx --yes jest"},
		{"tox", "python3 -m tox"},
		{"npx jest", "node node_modules/jest/bin/jest.js"},
		{"npx vitest run", "node node_modules/vitest/vitest.mjs run"},
	} {
		if !sameSuite(read(p[0]), read(p[1])) {
			t.Errorf("%q and %q are the same tests: %+v %+v", p[0], p[1], read(p[0]), read(p[1]))
		}
	}
	for _, p := range [][2]string{
		{"npm test", "npm run --prefix web test"},
		{"npm test", "npm run -s test:unit"},
		{"npm test", "npm run -s -w web test"},
		{"cargo test", "cargo +nightly t -p core"},
		{"pytest", "coverage run -m unittest"},
		{"yarn jest test", "yarn jest -t test"},
		{"pytest a", "coverage run -m pytest b"},
		{"npx jest", "pnpm --dir plugin exec jest"}, // pnpm does change folder
	} {
		if sameSuite(read(p[0]), read(p[1])) {
			t.Errorf("%q and %q are other tests: %+v %+v", p[0], p[1], read(p[0]), read(p[1]))
		}
	}
}

// Each option is known, and known to take the next word or not: the word "x" after it would otherwise be the program.
func TestEachLauncherOptionIsRead(t *testing.T) {
	for _, c := range []struct{ before, valued, plain, after string }{
		{"npx", "--prefix -p --package --loglevel", "-y --yes --no --no-install -q --quiet -s --silent", "jest"},
		{"xvfb-run", "-e --error-file -f --auth-file -n --server-num -p --xauth-protocol -s --server-args -w --wait",
			"-a --auto-servernum -l --listen-tcp", "pytest"},
		{"node", "", "--experimental-vm-modules --no-warnings --inspect --inspect-brk --expose-gc", "node_modules/.bin/jest"},
		{"cargo", "--color --config", "-q --quiet -v -vv --verbose --locked --offline --frozen", "test"},
		{"coverage run", "--concurrency --context --data-file --include --omit --save-signal --source --debug --rcfile",
			"-a --append --branch -L --pylib -p --parallel-mode --timid", "-m pytest"},
	} {
		var good, bad []string
		for _, o := range strings.Fields(c.valued) {
			good, bad = append(good, o+" x", o+"=x"), append(bad, o)
		}
		for _, o := range strings.Fields(c.plain) {
			good, bad = append(good, o), append(bad, o+" x")
		}
		for _, o := range good {
			if _, ok := testRunner(strings.Fields(c.before + " " + o + " " + c.after)); !ok {
				t.Errorf("%s %s %s: not taken for a test run", c.before, o, c.after)
			}
		}
		for _, o := range bad {
			if _, ok := testRunner(strings.Fields(c.before + " " + o + " " + c.after)); ok {
				t.Errorf("%s %s %s: taken for a test run", c.before, o, c.after)
			}
		}
	}
}
