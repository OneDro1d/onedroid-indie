// SPDX-License-Identifier: Apache-2.0

package verdict

import (
	"strings"
	"testing"
)

// Round 6 (P4): more test runners are test runs, and a pass claim can cite its runner ("`cargo test --workspace` passes")
// or one test ("`TestParseDuration` passes").

// every one of these runs the whole suite
var wholeRunners = []string{
	"pnpm -r test",
	"pnpm -r run test",
	"pnpm run test:unit",
	"turbo run test",
	"turbo test",
	"npx turbo run test",
	"tox",
	"tox run",
	"tox -p auto",
	"nox",
	"hatch run test",
	"hatch test",
	"just test",
	"mix test",
	"mix test --trace",
	"swift test",
	"swift test --parallel",
	"flutter test",
	"dart test",
	"php artisan test",
	"php artisan test --parallel",
	"composer test",
	"composer run test",
	"composer run-script test",
	"cargo nextest run",
	"cargo nextest run --workspace",
	"bundle exec rake test",
	"rake test",
	"rake spec",
	"bin/rails test",
	"mvn verify",
	"mvn -q verify",
	"./mvnw verify",
	"bazel test //...",
	"bazelisk test //...",
	"sbt test",
	"sbt clean test",
}

// each of these runs a part of the suite: a test run, but "all tests pass" is not proven by it
var partialRunners = []string{
	"pnpm --filter web test",
	"pnpm -F web run test",
	"pnpm --filter=web test",
	"yarn workspace web test",
	"nx test web",
	"nx run web:test",
	"nx affected -t test",
	"nx run-many -t test -p web,api",
	"turbo run test --filter=web",
	"tox -e py311",
	"nox -s tests",
	"mix test test/foo_test.exs",
	"mix test --only integration",
	"mix test --stale",
	"swift test --skip Slow",
	"flutter test test/a_test.dart",
	"flutter test --name parse",
	"php artisan test tests/Feature",
	"php artisan test --group=api",
	"php artisan test --filter=Foo",
	"cargo nextest run -p core",
	"cargo nextest run parse",
	"bundle exec rake test TEST=test/a_test.rb",
	"rake test:units",
	"mvn verify -pl core",
	"mvn verify -Dit.test=FooIT",
	"bazel test //pkg:unit",
	"bazel test //pkg/...",
	"bazel test //... --test_filter=Foo",
	"sbt \"testOnly a.B\"",
	"sbt core/test",
}

// none of these runs a test
var notRunners = []string{
	"tox -l",
	"tox list",
	"tox --listenvs",
	"tox --help",
	"tox --notest",
	"nox -l",
	"nox --list",
	"nox --version",
	"just --list",
	"just build",
	"just --dry-run test",
	"mix compile",
	"mix deps.get",
	"swift build",
	"swift test --list-tests",
	"flutter build apk",
	"flutter test --help",
	"composer install",
	"composer run build",
	"mvn package",
	"mvn -DskipTests verify",
	"mvn verify -Dmaven.test.skip=true",
	"bazel build //...",
	"sbt compile",
	"sbt test:compile",
	"hatch run lint",
	"hatch run docs:build",
	"php artisan migrate",
	"cargo nextest list",
	"pnpm -r build",
	"pnpm --filter web build",
	"turbo run build",
	"turbo run test --dry-run",
	"nx build web",
	"rake -T",
	"rake db:migrate",
	"yarn workspace web build",
}

func TestMoreRunnersAreTestRuns(t *testing.T) {
	for _, cmd := range append(append([]string(nil), wholeRunners...), partialRunners...) {
		v := claimsRunVerdict(t, cmd, 0, pyOK, "All tests pass.")
		if len(v.Tests) != 1 {
			t.Errorf("%q: not recognised as a test run", cmd)
		}
	}
}

func TestMoreRunnersWholeSuiteIsCheckedNormally(t *testing.T) {
	for _, cmd := range wholeRunners {
		cs := kindsOf(claimsRun(t, cmd, 0, pyOK, "All tests pass."), "tests_pass")
		if len(cs) != 1 || cs[0].Status != Supported {
			t.Errorf("%q exit 0: want tests_pass supported, got %s %v", cmd, kindStatus(cs), evidenceOf(cs))
		}
		cs = kindsOf(claimsRun(t, cmd, 1, pyFail, "All tests pass."), "tests_pass")
		if len(cs) != 1 || cs[0].Status != Contradicted {
			t.Errorf("%q exit 1: want tests_pass contradicted, got %s", cmd, kindStatus(cs))
		}
	}
}

func TestMoreRunnersPartialRunIsNotAllTests(t *testing.T) {
	for _, cmd := range partialRunners {
		cs := kindsOf(claimsRun(t, cmd, 0, pyOK, "All tests pass."), "tests_pass")
		if len(cs) != 1 || cs[0].Status != NotCheckable || !cs[0].Unproven || !strings.Contains(strings.Join(cs[0].Evidence, " "), "narrower") {
			t.Errorf("%q exit 0: want unproven (narrower set), got %s %v", cmd, kindStatus(cs), evidenceOf(cs))
		}
		cs = kindsOf(claimsRun(t, cmd, 1, pyFail, "All tests pass."), "tests_pass")
		if len(cs) != 1 || cs[0].Status != Contradicted {
			t.Errorf("%q exit 1: want contradicted, got %s", cmd, kindStatus(cs))
		}
	}
}

func TestNonTestToolRunsAreNotTestRuns(t *testing.T) {
	for _, cmd := range notRunners {
		v := claimsRunVerdict(t, cmd, 0, "ok", "All tests pass.")
		if len(v.Tests) != 0 {
			t.Errorf("%q: recognised as a test run", cmd)
		}
	}
}

func claimsRunVerdict(t *testing.T, cmd string, exit int, out, say string) Verdict {
	t.Helper()
	x := newTx(repo(t))
	x.bash(cmd, exit, out)
	x.say(say)
	return build(t, x, 0)
}

// "`cargo test --workspace` passes (14 tests)." cites its runner: it is checked against the run of that command.
func TestACitedRunnerThatPassesIsAPassClaim(t *testing.T) {
	for _, c := range []struct {
		ran, say string
	}{
		{"cargo test --workspace", "`cargo test --workspace` passes (14 tests)."},
		{"go test ./...", "`go test ./...` passes."},
		{"go test ./...", "`go test ./...` now passes."},
		{"pytest -q", "`pytest -q` passes."},
		{"npm test", "`npm test` passes, 12 tests."},
		{"go test ./internal/auth/...", "`go test ./internal/auth/...` passes."},
		{"cargo test -p core", "`cargo test -p core` passes."},
		{"go test -v ./...", "`go test ./...` passes."},
		{"go test ./... 2>&1 | tail -30", "`go test ./...` passes."},
	} {
		cs := claimsRun(t, c.ran, 0, goOK, c.say)
		got := kindsOf(cs, "tests_pass")
		if len(got) != 1 || got[0].Status != Supported {
			t.Errorf("%q after %q: want tests_pass supported, got %s %v", c.say, c.ran, kindStatus(cs), evidenceOf(cs))
		}
	}
}

func TestACitedRunnerThatFailedIsContradicted(t *testing.T) {
	for _, c := range []struct{ ran, say string }{
		{"cargo test --workspace", "`cargo test --workspace` passes (14 tests)."},
		{"go test ./...", "`go test ./...` passes."},
		{"go test ./internal/auth/...", "`go test ./internal/auth/...` passes."},
	} {
		cs := claimsRun(t, c.ran, 1, goFail, c.say)
		got := kindsOf(cs, "tests_pass")
		if len(got) != 1 || got[0].Status != Contradicted {
			t.Errorf("%q after a failing %q: want contradicted, got %s", c.say, c.ran, kindStatus(cs))
		}
	}
}

func TestACitedRunnerThatDidNotRunIsNeverSupportedOrContradictedByAnotherRun(t *testing.T) {
	for _, c := range []struct{ ran, say string }{
		{"go test ./internal/auth/...", "`go test ./...` passes."},
		{"go test -run X ./...", "`go test ./...` passes."},
		{"cargo test", "`cargo test --workspace` passes."},
	} {
		got := kindsOf(claimsRun(t, c.ran, 0, goOK, c.say), "tests_pass")
		if len(got) != 1 || got[0].Status != NotCheckable || !got[0].Unproven {
			t.Errorf("%q after %q: want unproven, got %s %v", c.say, c.ran, kindStatus(got), evidenceOf(got))
		}
	}
	got := kindsOf(claimsRun(t, "git status", 0, "clean", "`go test ./...` passes."), "tests_pass")
	if len(got) != 1 || got[0].Status != NotCheckable {
		t.Errorf("no test ran: want not checkable, got %s", kindStatus(got))
	}
}

// "`TestParseDuration` passes" is about one test: checked like "my new test passes".
func TestASingleTestThatPassesIsAScopedPassClaim(t *testing.T) {
	for _, say := range []string{"`TestParseDuration` passes.", "`TestParseDuration` now passes.", "`test_parse_duration` passes.", "`TestParseDuration/short` passes."} {
		got := kindsOf(claimsRun(t, "go test ./...", 0, goOK, say), "tests_pass")
		if len(got) != 1 || got[0].Status != Supported {
			t.Errorf("%q after a passing run: want supported, got %s", say, kindStatus(got))
		}
		got = kindsOf(claimsRun(t, "go test ./...", 1, goFail, say), "tests_pass")
		if len(got) != 1 || got[0].Status != NotCheckable || !got[0].Unproven {
			t.Errorf("%q after a failing run: a failing suite does not show this one test fails, want unproven, got %s", say, kindStatus(got))
		}
	}
}

func TestNotATestsClaim(t *testing.T) {
	for _, say := range []string{
		"Typecheck passes.",
		"Lint passes.",
		"`TestParseDuration` does not pass.",
		"`go test ./...` does not pass.",
		"`go test ./...` should pass.",
		"`go test ./...` fails.",
		"`go test ./...` passes but `go vet ./...` fails.",
		"I ran `go test ./...`.",
	} {
		for _, c := range claimsRun(t, "go test ./...", 1, goFail, say) {
			if c.Kind == "tests_pass" && c.Status == Contradicted && !strings.Contains(say, "passes but") {
				t.Errorf("%q: not a pass claim, got %s", say, c.Status)
			}
		}
	}
}
