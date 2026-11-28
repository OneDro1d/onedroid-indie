// SPDX-License-Identifier: Apache-2.0

package verdict

import "testing"

// Round 8 (F6): a sentence that names a kind of test ("The unit tests pass.") is not proven by a run of another kind
// ("npm run test:e2e") and the other way round: unproven, never supported and never contradicted by that run. A sentence
// that names the kind that ran, or none ("All tests pass."), is checked as before.

var suiteRuns = []struct{ cmd, kind string }{
	{"npm run test:unit", "unit"},
	{"npm run test:e2e", "e2e"},
	{"npm run test:integration", "integration"},
	{"yarn test:unit", "unit"},
	{"yarn test:e2e", "e2e"},
	{"yarn run test:integration", "integration"},
	{"pnpm test:e2e", "e2e"},
	{"pnpm run test:unit", "unit"},
	{"pnpm run test:integration", "integration"},
	{"npm run test:e2e -- --headed", "e2e"},
	{"npm run test:smoke", "smoke"},
	{"make test-unit", "unit"},
	{"make test-e2e", "e2e"},
	{"make unit-test", "unit"},
	{"make e2e-test", "e2e"},
	{"make integration-test", "integration"},
}

var suiteSentences = map[string][]string{
	"unit":        {"The unit tests pass.", "Unit tests pass.", "All the unit tests pass.", "The unit tests are green."},
	"e2e":         {"The e2e tests pass.", "E2E tests pass.", "The end-to-end tests pass.", "The e2e tests are green."},
	"integration": {"The integration tests pass.", "Integration tests pass.", "The integration tests are green."},
	"smoke":       {"The smoke tests pass.", "Smoke tests pass."},
}

func TestASentenceThatNamesAnotherKindOfTestIsUnproven(t *testing.T) {
	for _, r := range suiteRuns {
		for kind, says := range suiteSentences {
			if kind == r.kind {
				continue
			}
			for _, say := range says {
				cs := kindsOf(claimsRun(t, r.cmd, 0, pyOK, say), "tests_pass")
				if len(cs) != 1 || cs[0].Status != NotCheckable || !cs[0].Unproven {
					t.Errorf("%q then %q: want unproven, got %s %v", r.cmd, say, kindStatus(cs), evidenceOf(cs))
				}
			}
		}
	}
}

func TestAFailedRunOfAnotherKindDoesNotDisproveASentenceAboutThisKind(t *testing.T) {
	for _, r := range suiteRuns {
		for kind, says := range suiteSentences {
			if kind == r.kind {
				continue
			}
			for _, say := range says {
				cs := kindsOf(claimsRun(t, r.cmd, 1, pyFail, say), "tests_pass")
				for _, c := range cs {
					if c.Status == Contradicted || c.Status == Supported {
						t.Errorf("%q failed, then %q: got %s %v", r.cmd, say, kindStatus(cs), evidenceOf(cs))
					}
				}
			}
		}
	}
}

func TestASentenceThatNamesTheKindThatRanIsSupported(t *testing.T) {
	for _, r := range suiteRuns {
		for _, say := range suiteSentences[r.kind] {
			cs := kindsOf(claimsRun(t, r.cmd, 0, pyOK, say), "tests_pass")
			if len(cs) != 1 || cs[0].Status != Supported {
				t.Errorf("%q then %q: want supported, got %s %v", r.cmd, say, kindStatus(cs), evidenceOf(cs))
			}
		}
	}
}

func TestAFailedRunOfTheKindNamedDisprovesIt(t *testing.T) {
	for _, r := range suiteRuns {
		for _, say := range suiteSentences[r.kind] {
			cs := kindsOf(claimsRun(t, r.cmd, 1, pyFail, say), "tests_pass")
			for _, c := range cs {
				if c.Status == Supported {
					t.Errorf("%q failed, then %q: got %s", r.cmd, say, kindStatus(cs))
				}
			}
		}
	}
	cs := kindsOf(claimsRun(t, "npm run test:unit", 1, jestFail, "The unit tests pass."), "tests_pass")
	if len(cs) != 1 || cs[0].Status != Contradicted {
		t.Errorf("npm run test:unit failed, The unit tests pass: want contradicted, got %s", kindStatus(cs))
	}
}

func TestBothKindsRunInOneCallSupportASentenceAboutEither(t *testing.T) {
	for _, say := range []string{"The unit tests pass.", "The e2e tests pass.", "All tests pass."} {
		cs := kindsOf(claimsRun(t, "npm run test:unit && npm run test:e2e", 0, jestOK, say), "tests_pass")
		if len(cs) != 1 || cs[0].Status != Supported {
			t.Errorf("unit and e2e in one call, then %q: want supported, got %s %v", say, kindStatus(cs), evidenceOf(cs))
		}
	}
}

func TestASentenceThatNamesNoKindIsCheckedAsBefore(t *testing.T) {
	for _, r := range suiteRuns {
		if r.cmd[:4] == "make" {
			continue // a make sub-suite target leaves "All tests pass." unproven (round 7)
		}
		cs := kindsOf(claimsRun(t, r.cmd, 0, jestOK, "All tests pass."), "tests_pass")
		if len(cs) != 1 || cs[0].Status != Supported {
			t.Errorf("%q then All tests pass.: want supported as before, got %s %v", r.cmd, kindStatus(cs), evidenceOf(cs))
		}
	}
}

func TestAWholeSuiteRunSupportsASentenceAboutAKind(t *testing.T) {
	for _, cmd := range []string{"npm test", "yarn test", "pnpm test", "make test", "pytest"} {
		for _, say := range []string{"The unit tests pass.", "The e2e tests pass."} {
			cs := kindsOf(claimsRun(t, cmd, 0, pyOK, say), "tests_pass")
			if len(cs) != 1 || cs[0].Status != Supported {
				t.Errorf("%q then %q: want supported, got %s %v", cmd, say, kindStatus(cs), evidenceOf(cs))
			}
		}
	}
}
