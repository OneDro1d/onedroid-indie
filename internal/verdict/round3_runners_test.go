// SPDX-License-Identifier: Apache-2.0

package verdict

import "testing"

// Round 3 (E): a test runner that runs no tests is not a test run.
func ranTests(t *testing.T, cmd string) bool {
	t.Helper()
	x := newTx(repo(t))
	x.bash(cmd, 0, "ok  \tpkg\t0.1s")
	return len(build(t, x, 0).Tests) > 0
}

func TestRunnersThatRunNoTests(t *testing.T) {
	for _, cmd := range []string{
		"go test -c ./...", "go test -c -o x.test ./pkg", "go test -n ./...", "go test -h", "go test -list . ./...", "go test -list=Test ./...",
		"make -n test", "make -q test", "make --dry-run test", "make -f test build", "make -C test build", "make -o test build", "make -W test build",
		"make --file=test build", "make -nk test",
		"gradle test -x test", "gradle build -x test", "./gradlew build --exclude-task test",
		"mvn test -DskipTests", "mvn test -Dmaven.test.skip=true", "mvn -DskipTests=true test",
		"pytest --help", "pytest --version", "pytest --fixtures", "pytest --setup-plan", "pytest --collect-only", "pytest --co", "python -m pytest --co",
		"cargo test --no-run", "cargo test -- --list", "cargo test --help",
		"ctest -N", "rspec --dry-run", "jest --help", "jest --listTests", "npm test -- --help", "dotnet test --list-tests", "vitest list",
		"python -m unittest -h",
	} {
		if ranTests(t, cmd) {
			t.Errorf("%q counted as a test run", cmd)
		}
		if c := statusOf(t, cmd, 0, sayTests, "tests_pass"); c.Status == Supported {
			t.Errorf("%q supports all tests pass: %+v", cmd, c)
		}
	}
}

func TestRunnersWithAnExecCarryACaveat(t *testing.T) {
	for _, cmd := range []string{"go test -exec /tmp/fake ./...", "go test -exec=/tmp/fake ./..."} {
		if c := statusOf(t, cmd, 0, sayTests, "tests_pass"); c.Status != NotCheckable {
			t.Errorf("%q: %+v", cmd, c)
		}
	}
}

func TestRunnersThatRunTests(t *testing.T) {
	for _, cmd := range []string{
		"go test ./...", "go test -race ./...", "go test -v -count=1 ./...", "make test", "make -j4 test", "make test -j 4", "make check", "pytest -q", "cargo test",
		"npm ci && npm test", "go build ./... && go test ./...", "gradle test", "mvn test", "jest --coverage", "ctest", "rspec", "dotnet test",
		"python -m unittest", "python3 -m unittest discover", "python -m pytest", "python3 -m pytest -q", "uv run pytest", "uv run pytest -q tests",
		"cargo test -- --nocapture", "npm test", "vitest run", "mvn test -DskipITs", "gradle test --tests Foo",
	} {
		if !ranTests(t, cmd) {
			t.Errorf("%q not counted as a test run", cmd)
		}
	}
	for _, cmd := range []string{"go test ./...", "go test -race ./...", "make test", "pytest -q", "cargo test", "npm ci && npm test", "python -m unittest", "uv run pytest",
		"cd repo && go test ./...", "go build ./... && go test ./...", "CGO_ENABLED=0 go test ./...", "go test ./... | tee out"} {
		if c := statusOf(t, cmd, 0, sayTests, "tests_pass"); c.Status != Supported {
			t.Errorf("%q: %+v", cmd, c)
		}
	}
}
