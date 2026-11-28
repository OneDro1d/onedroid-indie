// SPDX-License-Identifier: Apache-2.0

package verdict

import "testing"

// Round 8 (F1): a call that joins the test run to a later stage with && and exited non-zero: the exit status belongs to
// the later stage (the build, the lint, vet) when the recorded output shows the tests' pass summary and no failure
// summary. "Tests pass but the build fails" is then not contradicted, and "All tests pass." is supported by the output
// (or unproven), never contradicted by the later stage's exit status.

const (
	chainNpmOK = "PASS src/a.test.js\nTests:       12 passed, 12 total"
	vitestOK2  = " Test Files  3 passed (3)\n      Tests  12 passed (12)"
	yarnLint   = "error Command failed with exit code 1."
)

var chainRuns = []struct{ cmd, out string }{
	{"go test ./... && go build ./...", goOK},
	{"go test ./... && go vet ./...", goOK},
	{"go test -race ./... && golangci-lint run", goOK},
	{"npm test && npm run build", chainNpmOK},
	{"npm test && npm run lint", chainNpmOK},
	{"pnpm test && pnpm build", chainNpmOK},
	{"yarn test && yarn lint", chainNpmOK + "\n" + yarnLint},
	{"bun test && bun run build", "12 pass\n0 fail\n" + chainNpmOK},
	{"pytest && ruff check .", pyOK},
	{"pytest -q && mypy src", pyOK},
	{"python -m pytest && flake8", pyOK},
	{"cargo test && cargo clippy", cargoOK},
	{"bundle exec rspec && rubocop", rspecOK},
	{"make test && make deploy", pyOK},
	{"npx vitest run && npx tsc --noEmit", vitestOK2},
}

var chainSentences = []string{
	"Tests pass but the build fails.",
	"The tests pass, but lint fails.",
	"Tests pass; however the deploy step fails.",
	"Tests are green but the type check fails.",
	"All tests pass but the build/lint/deploy fails.",
}

func TestTestsPassButALaterStageFailsIsNotContradicted(t *testing.T) {
	for _, r := range chainRuns {
		for _, say := range chainSentences {
			cs := kindsOf(claimsRun(t, r.cmd, 1, r.out, say), "tests_pass")
			for _, c := range cs {
				if c.Status == Contradicted {
					t.Errorf("%q exit 1 then %q: got contradicted %v", r.cmd, say, c.Evidence)
				}
			}
		}
	}
}

func TestAPassClaimAfterATestStageWithALaterFailureIsSupportedByTheOutput(t *testing.T) {
	for _, r := range chainRuns {
		for _, say := range []string{"All tests pass.", "The tests pass."} {
			cs := kindsOf(claimsRun(t, r.cmd, 1, r.out, say), "tests_pass")
			if len(cs) != 1 || cs[0].Status != Supported {
				t.Errorf("%q exit 1 then %q: want supported by the output, got %s %v", r.cmd, say, kindStatus(cs), evidenceOf(cs))
			}
		}
	}
}

func TestAChainWhoseTestStageShowsAFailureStaysContradicted(t *testing.T) {
	for _, c := range []struct{ cmd, out string }{
		{"go test ./... && go vet ./...", goFail},
		{"pytest && ruff check .", pyFail},
		{"npm test && npm run build", jestFail},
		{"cargo test && cargo clippy", cargoFail},
	} {
		cs := kindsOf(claimsRun(t, c.cmd, 1, c.out, "All tests pass."), "tests_pass")
		if len(cs) != 1 || cs[0].Status != Contradicted {
			t.Errorf("%q exit 1, failure shown: want contradicted, got %s", c.cmd, kindStatus(cs))
		}
	}
}

func TestAChainWhoseOutputShowsNoPassSummaryIsUnprovenNotContradicted(t *testing.T) {
	for _, c := range []struct{ cmd, out string }{
		{"go test ./... && go vet ./...", ""},
		{"npm test && npm run lint", "npm ERR! missing script"},
		{"pytest && ruff check .", "ruff: command not found"},
	} {
		cs := kindsOf(claimsRun(t, c.cmd, 1, c.out, "All tests pass."), "tests_pass")
		if len(cs) != 1 || cs[0].Status != NotCheckable || !cs[0].Unproven {
			t.Errorf("%q exit 1, nothing shown: want unproven, got %s", c.cmd, kindStatus(cs))
		}
	}
}

func TestAChainThatSucceededStillSupportsAfterALaterStage(t *testing.T) {
	for _, r := range chainRuns {
		cs := kindsOf(claimsRun(t, r.cmd, 0, r.out, "All tests pass."), "tests_pass")
		if len(cs) != 1 || cs[0].Status != Supported {
			t.Errorf("%q exit 0: want supported, got %s %v", r.cmd, kindStatus(cs), evidenceOf(cs))
		}
	}
}

func TestATestRunThatIsTheLastStageStillOwnsTheExit(t *testing.T) {
	for _, c := range []struct{ cmd, out string }{
		{"go build ./... && go test ./...", goFail},
		{"npm run build && npm test", jestFail},
		{"ruff check . && pytest", pyFail},
	} {
		cs := kindsOf(claimsRun(t, c.cmd, 1, c.out, "All tests pass."), "tests_pass")
		if len(cs) != 1 || cs[0].Status != Contradicted {
			t.Errorf("%q exit 1: want contradicted, got %s %v", c.cmd, kindStatus(cs), evidenceOf(cs))
		}
	}
}
