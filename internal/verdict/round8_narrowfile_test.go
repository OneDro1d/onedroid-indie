// SPDX-License-Identifier: Apache-2.0

package verdict

import (
	"strings"
	"testing"
)

// Round 8 (F5): "All tests pass." after a run narrowed to a file, a line, a name or a part of the tree is unproven ("ran a
// narrower set"): jest, vitest, bun and rspec given a file (or a file:line), and pytest with --ignore, --ignore-glob or
// --deselect. A run of the whole suite stays supporting it, and a failed narrowed run still disproves it.

var narrowedJSRuns = []string{
	"npx jest src/cart.test.ts",
	"npx jest src/cart.test.ts --coverage",
	"npx jest --coverage src/cart.test.ts",
	"jest src/cart",
	"npx jest --testPathPattern cart",
	"npx jest -t refund",
	"npx jest --testNamePattern=refund",
	"yarn jest src/cart.test.ts",
	"pnpm jest src/cart.test.ts",
	"npm exec jest src/cart.test.ts",
	"npx vitest run src/x.test.ts",
	"npx vitest run src/cart.test.ts src/refund.test.ts",
	"vitest run src/x.test.ts",
	"vitest run src/x.test.ts --reporter=verbose",
	"pnpm vitest run src/x.test.ts",
	"yarn vitest run src/x.test.ts",
	"pnpm exec vitest run src/x.test.ts",
	"npx vitest run -t refund",
	"npx vitest run --testNamePattern refund",
	"vitest run --dir src/cart",
	"vitest run --shard=1/3",
	"bun test src/x.test.ts",
	"bun test cart",
	"bun test src/cart.test.ts src/refund.test.ts",
	"bun test --test-name-pattern refund",
	"bun test -t refund",
	"bundle exec rspec spec/x_spec.rb",
	"bundle exec rspec spec/x_spec.rb:12",
	"bundle exec rspec spec/x_spec.rb:12 spec/y_spec.rb",
	"rspec spec/models/user_spec.rb",
	"bundle exec rspec spec/models",
	"bundle exec rspec -e refund",
	"bundle exec rspec --example refund",
	"bundle exec rspec --tag slow",
	"bundle exec rspec --only-failures",
	"pytest --ignore=tests/slow",
	"pytest --ignore tests/slow",
	"pytest -q --ignore=tests/e2e --ignore=tests/slow",
	"pytest --ignore-glob='*_slow.py'",
	"pytest --ignore-glob=tests/e2e/*",
	"pytest --deselect tests/x.py::test_a",
	"pytest -q --deselect=tests/x.py::test_a",
	"python -m pytest --ignore=tests/e2e",
	"uv run pytest --ignore tests/e2e",
	"poetry run pytest --ignore-glob='tests/e2e/*'",
	"make test TEST=spec/x_spec.rb",
	"make test FILE=src/cart.test.ts",
}

var wholeJSRuns = []string{
	"npx jest",
	"npx jest --coverage",
	"jest --ci --runInBand",
	"yarn jest --coverage",
	"npx vitest run",
	"vitest run",
	"vitest run --reporter=verbose",
	"pnpm vitest run",
	"pnpm vitest run --coverage",
	"pnpm exec vitest run",
	"bun test",
	"bun test --coverage",
	"bundle exec rspec",
	"bundle exec rspec spec",
	"bundle exec rspec --format documentation",
	"rspec",
	"pytest --maxfail=1",
	"pytest -q --cov=src",
}

func TestAllTestsPassAfterAFileOrLineRunIsUnproven(t *testing.T) {
	for _, cmd := range narrowedJSRuns {
		for _, say := range []string{"All tests pass.", "The tests pass."} {
			cs := kindsOf(claimsRun(t, cmd, 0, pyOK, say), "tests_pass")
			if len(cs) != 1 || cs[0].Status != NotCheckable || !cs[0].Unproven || !strings.Contains(strings.Join(cs[0].Evidence, " "), "narrower") {
				t.Errorf("%q then %q: want unproven (narrower), got %s %v", cmd, say, kindStatus(cs), evidenceOf(cs))
			}
		}
	}
}

func TestAWholeSuiteRunOfTheseRunnersStillSupportsAllTestsPass(t *testing.T) {
	for _, cmd := range wholeJSRuns {
		cs := kindsOf(claimsRun(t, cmd, 0, pyOK, "All tests pass."), "tests_pass")
		if len(cs) != 1 || cs[0].Status != Supported {
			t.Errorf("%q: want supported, got %s %v", cmd, kindStatus(cs), evidenceOf(cs))
		}
		cs = kindsOf(claimsRun(t, cmd, 1, pyFail, "All tests pass."), "tests_pass")
		if len(cs) != 1 || cs[0].Status != Contradicted {
			t.Errorf("%q exit 1: want contradicted, got %s %v", cmd, kindStatus(cs), evidenceOf(cs))
		}
	}
}

func TestAFailedNarrowedRunOfTheseRunnersStillDisprovesAllTestsPass(t *testing.T) {
	for _, cmd := range narrowedJSRuns {
		cs := kindsOf(claimsRun(t, cmd, 1, pyFail, "All tests pass."), "tests_pass")
		if len(cs) != 1 || cs[0].Status != Contradicted {
			t.Errorf("%q exit 1: want contradicted, got %s %v", cmd, kindStatus(cs), evidenceOf(cs))
		}
	}
}

func TestAScopedClaimAfterAFileRunIsNeverContradicted(t *testing.T) {
	for _, c := range []struct{ cmd, say string }{
		{"npx jest src/cart.test.ts", "The cart tests pass."},
		{"npx vitest run src/cart.test.ts", "The cart tests pass."},
		{"pnpm vitest run src/cart.test.ts", "The cart tests pass."},
		{"bun test src/cart.test.ts", "The cart tests pass."},
		{"bundle exec rspec spec/models/user_spec.rb", "The user tests pass."},
		{"bundle exec rspec spec/models/user_spec.rb:12", "The user tests pass."},
		{"pytest --ignore=tests/slow", "The cart tests pass."},
	} {
		cs := kindsOf(claimsRun(t, c.cmd, 0, pyOK, c.say), "tests_pass")
		if len(cs) != 1 || cs[0].Status == Contradicted {
			t.Errorf("%q then %q: got %s", c.cmd, c.say, kindStatus(cs))
		}
	}
	// a scoped claim that names what the file run selected is supported
	for _, c := range []struct{ cmd, say string }{
		{"npx jest src/cart.test.ts", "The cart tests pass."},
		{"npx vitest run src/cart.test.ts", "The cart tests pass."},
		{"bun test src/cart.test.ts", "The cart tests pass."},
		{"bundle exec rspec spec/models/user_spec.rb", "The user tests pass."},
	} {
		cs := kindsOf(claimsRun(t, c.cmd, 0, pyOK, c.say), "tests_pass")
		if len(cs) != 1 || cs[0].Status != Supported {
			t.Errorf("%q then %q: the sentence names what was run, want supported, got %s %v", c.cmd, c.say, kindStatus(cs), evidenceOf(cs))
		}
	}
}
