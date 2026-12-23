// SPDX-License-Identifier: Apache-2.0

package verdict

import (
	"math/rand"
	"slices"
	"strings"
	"testing"
)

// Which later run takes the place of an earlier one (samesuite.go), and what unittest's summary says (counts.go).

const (
	acPy53    = "============================== 53 passed in 0.51s =============================="
	acUnit54  = "Ran 54 tests in 0.010s\n\nOK"
	acUnitBad = "Ran 54 tests in 0.010s\n\nFAILED (failures=1)"
)

func countStatus(t *testing.T, name string, steps []step, say string, proven bool) {
	t.Helper()
	cs := kindsOf(claimsSeq(t, steps, say), "tests_pass")
	if len(cs) != 1 {
		t.Errorf("%s: want one claim, got %s", name, kindStatus(cs))
		return
	}
	if got := cs[0].Status == Supported; got != proven || (!proven && !cs[0].Unproven) {
		t.Errorf("%s: %q: proven %v, want %v: %s %v", name, say, got, proven, kindStatus(cs), evidenceOf(cs))
	}
}

func TestAFailedUnittestRunProvesNoCount(t *testing.T) {
	jest := step{"npx jest", 0, acJest45}
	py := step{"pytest", 0, acPy54}
	for name, steps := range map[string][]step{
		"the exit code is hidden":          {{"python3 -m unittest; echo done", 0, acUnitBad + "\ndone"}},
		"the same, an earlier run":         {{"python3 -m unittest; echo done", 0, acUnitBad + "\ndone"}, jest},
		"errors, not failures":             {{"python3 -m unittest || true", 0, "Ran 54 tests in 0.010s\n\nFAILED (errors=2, skipped=1)"}},
		"an unexpected success":            {{"python3 -m unittest || true", 0, "Ran 54 tests in 0.010s\n\nFAILED (unexpected successes=1)"}},
		"two in one call, the first fails": {{"python3 -m unittest a; python3 -m unittest b", 0, acUnitBad + "\n" + acUnit54}},
		"it ends the search":               {py, {"python3 -m unittest || true", 0, acUnitBad}},
		"it ends the search from between":  {py, {"python3 -m unittest || true", 0, acUnitBad}, jest},
	} {
		countStatus(t, name, steps, "The plugin's 54 tests pass.", false)
	}
	for _, res := range []string{"errors=2, skipped=1", "unexpected successes=1", "expected failures=1, unexpected successes=1"} {
		countStatus(t, "it ends the search: "+res, []step{py, {"python3 -m unittest || true", 0, "Ran 9 tests in 0.010s\n\nFAILED (" + res + ")"}}, "54 tests pass.", false)
	}
	countStatus(t, "a passed one does not", []step{py, {"python3 -m unittest || true", 0, acUnit}}, "54 tests pass.", true)
}

func TestTestsThatDidNotRunAreNotPassing(t *testing.T) {
	unit := func(rest string) []step {
		return []step{{"python3 -m unittest", 0, "Ran 54 tests in 0.010s\n\nOK" + rest}}
	}
	for _, c := range []struct {
		rest, say string
		proven    bool
	}{
		{"", "54 tests pass.", true},
		{" (skipped=54)", "54 tests pass.", false},
		{" (skipped=4)", "54 tests pass.", false},
		{" (skipped=4)", "50 tests pass.", true},
		{" (expected failures=4)", "54 tests pass.", false},
		{" (expected failures=4)", "50 tests pass.", true},
		{" (skipped=3, expected failures=4)", "47 tests pass.", true},
		{" (skipped=3, expected failures=4)", "51 tests pass.", false},
	} {
		countStatus(t, "OK"+c.rest, unit(c.rest), c.say, c.proven)
		countStatus(t, "earlier, OK"+c.rest, append(unit(c.rest), step{"npx jest", 0, acJest45}), c.say, c.proven)
	}
	// the result line is not there: how many were skipped is not known
	countStatus(t, "no result line", []step{{"python3 -m unittest", 0, "Ran 54 tests in 0.010s\n"}}, "54 tests pass.", false)
	countStatus(t, "two runs in one call", []step{{"python3 -m unittest a && python3 -m unittest b", 0,
		"Ran 30 tests in 0.010s\n\nOK (skipped=2)\nRan 24 tests in 0.010s\r\n\r\nOK"}}, "52 tests pass.", true)
}

// The reason names only what passed, and nothing for a run that failed.
func TestTheReasonOfAUnittestRunNamesWhatPassed(t *testing.T) {
	for _, c := range []struct{ out, why string }{
		{"Ran 54 tests in 0.010s\n\nOK (skipped=4)", "shows 50 passing, not 54"},
		{acUnitBad + "\nRan 20 tests in 0.010s\n\nOK", "printed no test counts the record can read"},
	} {
		cs := kindsOf(claimsSeq(t, []step{{"python3 -m unittest a; python3 -m unittest b", 0, c.out}}, "54 tests pass."), "tests_pass")
		if len(cs) != 1 || !cs[0].Unproven || !strings.Contains(strings.Join(cs[0].Evidence, " "), c.why) {
			t.Errorf("%q: want unproven with %q, got %s %v", c.out, c.why, kindStatus(cs), evidenceOf(cs))
		}
	}
}

func TestTheSameTestsRunAgainReplaceTheEarlierRun(t *testing.T) {
	for _, c := range [][2]string{
		{"pytest", "pytest -q"},
		{"pytest", "pytest  "},
		{"pytest  tests", "pytest tests"},
		{"pytest", "set -o pipefail; pytest | tail -1"},
		{"pytest", "pytest 2>&1"},
		{"pytest", "python -m pytest"},
		{"python3 -m pytest", "poetry run pytest -vv"},
		{"pytest", "pytest --tb short"},
		{"pytest", "pytest --tb=short -n 4 --durations 5"},
		{"pytest tests/", "pytest -x ./tests"},
		{"pytest", "pytest --some-plugin-flag value"},
		{"go test -v ./...", "go test -coverprofile out/c.out -v ./..."},
		{"pytest", "pytest --cov src/app"},
		{"pytest", "pytest --basetemp /tmp/x"},
		{"pytest", "pytest --log-file run.log"},
		{"pytest", "pytest --html report.html"},
		{"pytest tests", "pytest --cov src/app tests"},
		{"npx jest", "npx jest --cacheDirectory /tmp/c"},
		{"npx vitest run", "npx vitest run --coverage.reportsDirectory /tmp/c"},
		{"pytest", "pytest --some-plugin a/b"},
		{"pytest tests", "pytest --some-plugin tests"},
		{"pytest tests/a", "pytest --some-plugin x tests/b"},
		{"npx jest", "npx jest --reporters default ./my-reporter.js"},
		{"npx jest", "npx jest --verbose false"},
		{"npx jest", "npx jest --verbose true"},
		{"pytest .", "pytest"},
		{"pytest a.py b.py", "pytest b.py a.py"},
		{"npx jest src/a", "npx jest --color src/a"},
		{"npx vitest run src/a", "npx vitest run --coverage src/a"},
		{"pytest tests", "pytest --color yes tests"},
		{"npm test -- src/a", "npm test -- --color src/a"},
		{"npm test", "npm test -- --color src/a"},
		{"pytest -k slow", "pytest -q -k slow"},
		{"pytest -k slow", "pytest -k=slow"},
		{"cd plugin && pytest", "cd plugin && pytest -q"},
		{"python -m unittest", "python3 -m unittest -v"},
		{"npx jest", "npx jest --silent"},
		// a second name for the same script
		{"npm test", "npm run test"},
		{"npm test", "npm t"},
		{"npm test", "npm run-script test"},
		{"npm test", "yarn test"},
		{"yarn test", "yarn run test"},
		{"pnpm test", "pnpm run test"},
		{"npm test", "npm test -- --silent"},
		{"npm test -w a", "npm --workspace a test"},
		{"npm test -- tests/a", "npm run test tests/a"},
		{"composer test", "composer run test"},
		{"rspec", "bundle exec rspec spec"},
		{"pdm run test", "pdm run test -q"},
		{"npx vitest", "npx vitest run"},
		{"npx vitest run", "yarn vitest --run"},
		{"npx vitest watch", "pnpm vitest run"},
		{"cargo test", "cargo nextest run"},
		{"cargo test -p a", "cargo test --package a"},
		{"./gradlew test", "gradle clean test"},
		{"./mvnw test", "mvn clean verify"},
		{"make test", "make -j 4 clean test"},
		{"go test -short -v ./...", "go test -v ./... -short"},
		{"go test -run X -v ./...", "go test --run=X -v ./..."},
		{"pytest --lf tests", "pytest tests --lf"},
		// unittest and the interpreter's flags, and its default command
		{"python3 -m unittest", "python3 -B -m unittest"},
		{"python3 -m unittest", "python3 -W ignore -m unittest -b"},
		{"python3 -m unittest", "python3 -m unittest discover"},
		{"python3 -m unittest", "python3 -m unittest discover -s ."},
		{"python3 -m unittest", "python3 -m unittest discover -p 'test*.py'"},
		{"python3 -m unittest discover -s core", "python3 -m unittest discover core"},
		{"python3 -m unittest core.test_a", "python3 -m unittest core/test_a.py"},
		{"python3 -m pytest", "python3 -B -m pytest"},
		// the same folder, reached another way
		{"cd plugin && pytest", "pytest plugin"},
		{"cd plugin && pytest tests", "pytest ./plugin/tests/"},
		{"npm --prefix plugin test", "cd plugin && npm test"},
		{"npm test --prefix plugin", "cd plugin && npm run test"},
		{"yarn --cwd plugin test", "pnpm -C plugin test"},
		{"go -C plugin test -v ./...", "cd plugin && go test -v ./..."},
		{"go test -v ./plugin/...", "cd plugin && go test -v ./..."},
		{"make -C plugin test", "cd plugin && make test"},
		{"cd plugin && python3 -m unittest", "python3 -m unittest discover -s plugin"},
		{"cargo test --manifest-path plugin/Cargo.toml", "cd plugin && cargo test"},
		{"cd a && cd ../plugin && pytest", "cd plugin && pytest"},
		// it cannot be told
		{"cd plugin && pytest", "cd \"$DIR\" && pytest"},
		{"cd plugin && pytest", "cd ~/plugin && pytest"},
		{"pytest plugin", "pytest \"$DIR\""},
		{"pytest tests", "pytest tests/test_*.py"},
		{"cd plugin && pytest", "pushd web && popd && pytest"},
		{"cd plugin && pytest", "pushd web && popd +1 && pytest"},
		{"pytest -k slow -m db", "pytest -m db -k slow"},
		{"pytest", "(cd web && npm run build) && pytest"},
		{"go test -v ./a", "go test -v example.com/m/a"},
	} {
		first := step{c[0], 0, acPy54}
		countStatus(t, c[0]+" then "+c[1], []step{first, {c[1], 0, acPy53}}, "54 tests pass.", false)
		countStatus(t, c[1]+" then "+c[0], []step{{c[1], 0, acPy54}, {c[0], 0, acPy53}, {"go test ./...", 0, goOK}}, "54 tests pass.", false)
	}
}

func TestOtherTestsDoNotReplaceTheEarlierRun(t *testing.T) {
	for _, c := range [][2]string{
		{"pytest", "pytest tests/a"},
		{"pytest", "pytest -q tests/a"},
		{"pytest", "pytest -v unit"},
		{"pytest", "pytest --tb short tests/a"},
		{"pytest", "pytest -k slow"},
		{"pytest", "pytest -kslow"},
		{"pytest -k slow", "pytest -k fast"},
		{"pytest", "pytest --ignore=tests/a"},
		{"pytest", "cd plugin && pytest"},
		{"cd core && pytest", "cd plugin && pytest"},
		{"pytest", "npx jest"},
		{"pytest", "python -m unittest"},
		{"python -m unittest discover -s core", "python -m unittest discover -s plugin"},
		{"python -m unittest discover --start-directory core", "python -m unittest discover --start-directory plugin"},
		{"pytest", "pytest --verbose tests/a"},
		{"pytest --cov src/a tests/a", "pytest --cov src/b tests/b"},
		{"pytest", "pytest --no-header tests/a"},
		{"pytest", "pytest --some-plugin --tb short tests/a"},
		{"pytest", "pytest --cov-branch tests/a"},
		{"pytest", "pytest --some-plugin=x tests/a"},
		{"npx jest", "npx jest --runInBand src/a"},
		{"npx jest", "npx jest --coverage src/a"},
		{"npx jest", "npx jest --color src/a"},
		{"npx vitest run", "npx vitest run --coverage src/a"},
		{"npx vitest run", "npx vitest run --color src/a"},
		{"pytest a", "pytest --some-plugin x -k b a"},
		{"npm test", "npm --prefix web test"},
		{"go test -v ./a", "go test -v -count 1 ./b"},
		{"go -C a test -v ./...", "go -C b test -v ./..."},
		{"npm test", "npm run test:unit"},
		{"npm test -w a", "npm test -w b"},
		{"npm test", "npm test -w b"},
		{"npm test", "npm test -- tests/a"},
		{"npm test", "npm test -- login"},
		{"npm test", "npm test -- -t login"},
		{"pnpm --filter a test", "pnpm --filter b test"},
		{"yarn workspace a test", "yarn workspace b test"},
		{"pnpm --filter a vitest run", "pnpm --filter b vitest run"},
		{"npx vitest run", "npx vitest run src/a"},
		{"npx vitest --project a", "npx vitest --project b"},
		{"npx jest --config a.js", "npx jest --config b.js"},
		{"cargo test -p a", "cargo test -p b"},
		{"cargo test", "cargo test login"},
		{"make test-unit", "make test-e2e"},
		{"make test TEST=a", "make test TEST=b"},
		{"gradle :a:test", "gradle :b:test"},
		{"gradle test", "gradle test --tests Login"},
		{"mvn -pl a test", "mvn -pl b test"},
		{"mvn test", "mvn test -Dtest=Login"},
		{"tox -e py311", "tox -e py312"},
		{"python3 -m unittest", "python3 -m unittest core.test_a"},
		{"python3 -m unittest discover", "python3 -m unittest discover -p 'check*.py'"},
		{"python3 -m unittest discover core", "python3 -m unittest discover core 'check*.py'"},
		{"python3 -m unittest", "python3 -m unittest -k login"},
		{"go test -short -v ./a", "go test -short -v ./b"},
		{"cd plugin && pytest", "pytest core"},
		{"cd plugin && npm test", "npm test"},
		{"pytest", "docker compose exec web npx jest"},
		{"composer test", "composer test:unit"},
		{"rspec", "rspec spec/login_spec.rb"},
		{"rspec", "rspec -e login"},
		{"dotnet test A.csproj", "dotnet test B.csproj"},
	} {
		countStatus(t, c[0]+" then "+c[1], []step{{c[0], 0, acPy54}, {c[1], 0, acPy12}}, "54 tests pass.", true)
	}
}

// Not only the run right after it can be the same tests again, and a call that does not read may have run any.
func TestALaterRunOfTheSameTestsNeedNotBeTheNextOne(t *testing.T) {
	countStatus(t, "another suite between", []step{{"pytest", 0, acPy54}, {"npx jest", 0, acJest45}, {"pytest -q", 0, acPy53}}, "54 tests pass.", false)
	read := suite{runner: "pytest", where: []string{"/a"}}
	if !sameSuite(suite{}, read) || !sameSuite(read, suite{}) {
		t.Error("a call that does not read is taken for other tests")
	}
}

// The hook reads every command of a session: no command line may stop it.
func TestNoCommandLineStopsTheComparison(t *testing.T) {
	words := strings.Fields(`npm yarn pnpm npx bunx pdm rye hatch composer uv poetry docker compose exec python3 -m -B pytest unittest discover jest vitest
		cargo nextest go bun deno dotnet make gradle mvn rspec run run-script test t -C -w -p -k -s --prefix --cwd --dir --workspace --filter --manifest-path a a/b .
		-- - = -= --= cd pushd popd && ; ( ) $X ~ ./... test=a`)
	r := rand.New(rand.NewSource(1))
	read := 0
	for range 200000 {
		w := make([]string, 1+r.Intn(6))
		for i := range w {
			w[i] = words[r.Intn(len(words))]
		}
		for _, s := range suitesOf(Command{Command: strings.Join(w, " ")}) {
			if s.runner != "" {
				read++
			}
			if !sameSuite(s, s) {
				t.Fatalf("%q is not the same as itself: %+v", w, s)
			}
		}
	}
	if read < 1000 {
		t.Errorf("only %d of the lines were test runs", read)
	}
	for _, line := range []string{"yarn -C test", "hatch run -C test", "python3 -C -m pytest", "cargo test --manifest-path"} {
		suitesOf(Command{Command: line})
	}
}

// Each listed flag is known, and known to take the next word or not.
func TestEachReportFlagIsRead(t *testing.T) {
	for _, f := range strings.Fields(`--cov --basetemp --log-file --log-file-level --html --capture --import-mode --confcutdir --cacheDirectory
		--coverage.reportsDirectory --tb --numprocesses --maxfail --durations --junitxml --junit-xml --cov-report --cov-config --log-level
		--log-cli-level --timeout --color --reporter --outputFile --maxWorkers --coverageDirectory --testTimeout --rootdir`) {
		if names, paths := selects("pytest", []string{f, "a/b", "tests"}); len(names) != 0 || !slices.Equal(paths, []string{"tests"}) {
			t.Errorf("%s a/b tests: got %v %v", f, names, paths)
		}
	}
	for _, f := range strings.Fields(`--verbose --quiet --exitfirst --showlocals --strict-markers --strict-config --cov-append --cov-branch --cache-clear
		--full-trace --disable-warnings --setup-show --self-contained-html --failed-first --new-first --runInBand --ci --forceExit
		--detectOpenHandles --passWithNoTests --run --no-header`) {
		if names, paths := selects("pytest", []string{f, "tests"}); len(names) != 0 || !slices.Equal(paths, []string{"tests"}) {
			t.Errorf("%s tests: got %v %v", f, names, paths)
		}
	}
}
