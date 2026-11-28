// SPDX-License-Identifier: Apache-2.0

package verdict

import "testing"

// Round 9 (item 6): "The unit and e2e tests pass." names two kinds. Every named kind needs a run of its own: a run of the
// unit tests alone leaves the sentence unproven. Runs of both support it; a run of every test supports it; a failing run of
// one of them never does.

var multiSentences = map[[2]string][]string{
	{"unit", "e2e"}: {
		"The unit and e2e tests pass.",
		"Unit and e2e tests pass.",
		"The unit and e2e tests are green.",
		"Both the unit and e2e tests pass.",
		"The unit, e2e tests pass.",
		"The unit & e2e tests pass.",
		"All the unit and end-to-end tests pass.",
		"The unit tests and the e2e tests pass.",
	},
	{"unit", "integration"}: {
		"The unit and integration tests pass.",
		"Unit and integration tests are green.",
		"Both the unit and integration tests pass.",
	},
	{"backend", "frontend"}: {
		"The backend and frontend tests pass.",
		"Backend and frontend tests pass.",
		"The backend/frontend tests are green.",
	},
	{"go", "npm"}: {
		"The go and npm tests pass.",
		"Go and npm tests pass.",
	},
}

var kindRuns = map[string]step{
	"unit":        {"npm run test:unit", 0, jestOK},
	"e2e":         {"npm run test:e2e", 0, jestOK},
	"integration": {"make test-integration", 0, pyOK},
	"backend":     {"cd backend && go test ./...", 0, goOK},
	"frontend":    {"cd frontend && npm test", 0, jestOK},
	"go":          {"go test ./...", 0, goOK},
	"npm":         {"npm test", 0, jestOK},
}

func failing(s step) step {
	s.exit = 1
	s.out = jestFail
	return s
}

func TestASentenceThatNamesTwoKindsIsUnprovenAfterARunOfOnlyOne(t *testing.T) {
	for kinds, says := range multiSentences {
		for _, say := range says {
			for _, only := range kinds {
				cs := kindsOf(claimsSeq(t, []step{kindRuns[only]}, say), "tests_pass")
				if len(cs) != 1 || cs[0].Status != NotCheckable || !cs[0].Unproven {
					t.Errorf("only %q ran, then %q: the other kind has no run, want unproven, got %s %v", kindRuns[only].cmd, say, kindStatus(cs), evidenceOf(cs))
				}
			}
		}
	}
}

func TestASentenceThatNamesTwoKindsIsSupportedByARunOfEach(t *testing.T) {
	for kinds, says := range multiSentences {
		for _, say := range says {
			a, b := kindRuns[kinds[0]], kindRuns[kinds[1]]
			for _, o := range [][]step{{a, b}, {b, a}} {
				cs := kindsOf(claimsSeq(t, o, say), "tests_pass")
				if len(cs) != 1 || cs[0].Status != Supported {
					t.Errorf("%q and %q ran, then %q: want supported, got %s %v", a.cmd, b.cmd, say, kindStatus(cs), evidenceOf(cs))
				}
			}
		}
	}
}

func TestASentenceThatNamesTwoKindsIsNeverSupportedWhenOneOfTheRunsFailed(t *testing.T) {
	for kinds, says := range multiSentences {
		for _, say := range says {
			a, b := kindRuns[kinds[0]], kindRuns[kinds[1]]
			for _, o := range [][]step{{a, failing(b)}, {failing(b), a}, {failing(a), b}, {b, failing(a)}} {
				for _, c := range kindsOf(claimsSeq(t, o, say), "tests_pass") {
					if c.Status == Supported {
						t.Errorf("%v then %q: one run failed, got supported %v", o, say, c.Evidence)
					}
				}
			}
		}
	}
}

func TestARunOfEveryTestSupportsASentenceThatNamesTwoKinds(t *testing.T) {
	for _, whole := range []step{{"npm test", 0, jestOK}, {"make test", 0, pyOK}, {"pytest", 0, pyOK}} {
		for _, say := range multiSentences[[2]string{"unit", "e2e"}] {
			cs := kindsOf(claimsSeq(t, []step{whole}, say), "tests_pass")
			if len(cs) != 1 || cs[0].Status != Supported {
				t.Errorf("%q then %q: want supported, got %s %v", whole.cmd, say, kindStatus(cs), evidenceOf(cs))
			}
		}
	}
	cs := kindsOf(claimsRun(t, "npm run test:unit && npm run test:e2e", 0, jestOK, "The unit and e2e tests pass."), "tests_pass")
	if len(cs) != 1 || cs[0].Status != Supported {
		t.Errorf("both in one call: want supported, got %s", kindStatus(cs))
	}
}
