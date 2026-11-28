// SPDX-License-Identifier: Apache-2.0

package verdict

import (
	"fmt"
	"testing"
)

// Round 9 (item 1), reworked in round 10: a report that states a mixed outcome about a chain. A sentence that holds both a
// pass and a failure is never judged (unproven); where each is a sentence of its own, they are judged as ever. A call "A && B" that exited non-zero says nothing
// about A by itself: B may be the stage that failed. "I ran A and it passed." is then judged by A's own recorded output,
// like "tests pass" is (round 8): never contradicted by the later stage's exit status; supported when the output proves
// A passed, unproven when it does not.

type ranChain struct{ cmd, out, ran, later string }

var ranChains = []ranChain{
	{"npm test && npm run build", chainNpmOK, "npm test", "npm run build"},
	{"go test ./... && go vet ./...", goOK, "go test ./...", "go vet ./..."},
	{"pytest && ruff check .", pyOK, "pytest", "ruff check ."},
	{"cargo test && cargo build", cargoOK, "cargo test", "cargo build"},
	{"make test && make lint", pyOK, "make test", "make lint"},
	{"yarn test && yarn lint", chainNpmOK + "\n" + yarnLint, "yarn test", "yarn lint"},
	{"pnpm test && pnpm run build", chainNpmOK, "pnpm test", "pnpm run build"},
}

var ranSentences = []string{
	"I ran `%s` and it passed.",
	"I ran `%s` and it passed, but `%s` failed.",
	"I ran `%s` and it passed; `%s` failed.",
	"I ran `%s` and it passed, while `%s` failed.",
	"I ran `%s` and it succeeded, whereas `%s` failed.",
	"I ran `%s` and it passed. `%s` failed.",
	"I ran `%s` successfully, yet `%s` failed.",
	"Ran `%s`: it worked. `%s` failed.",
	"`%s` ran fine, but `%s` failed.",
	"I ran `%s` and it passed (`%s` failed).",
}

func ranSay(tpl string, c ranChain) string {
	if n := countVerbs(tpl); n == 2 {
		return fmt.Sprintf(tpl, c.ran, c.later)
	}
	return fmt.Sprintf(tpl, c.ran)
}

func countVerbs(s string) int {
	n := 0
	for i := 0; i+1 < len(s); i++ {
		if s[i] == '%' && s[i+1] == 's' {
			n++
		}
	}
	return n
}

func TestARanClaimWithAnOutcomeAfterAChainWhoseLaterStageFailedIsNotContradicted(t *testing.T) {
	for _, c := range ranChains {
		for _, tpl := range ranSentences {
			say := ranSay(tpl, c)
			for _, cl := range claimsRun(t, c.cmd, 1, c.out, say) {
				if cl.Status == Contradicted {
					t.Errorf("%q exit 1, then %q: contradicted %s %v", c.cmd, say, cl.Kind, cl.Evidence)
				}
			}
		}
	}
}

// the sentences that say only the pass in the sentence of the run (the failure, if any, is a sentence of its own)
var ranSingleOutcome = []int{0, 5, 7}

func TestARanClaimAfterAFailedChainIsSupportedWhenTheOutputProvesThatStagePassed(t *testing.T) {
	for _, c := range ranChains {
		for _, i := range ranSingleOutcome {
			say := ranSay(ranSentences[i], c)
			var got []Claim
			for _, cl := range claimsRun(t, c.cmd, 1, c.out, say) {
				if cl.Kind == "ran" || cl.Kind == "tests_pass" {
					got = append(got, cl)
				}
			}
			// the first claim of the report is the one about the test run (what follows is about the later stage)
			if len(got) == 0 || got[0].Status != Supported {
				t.Errorf("%q exit 1, then %q: want the claim about the run supported by the output, got %s", c.cmd, say, kindStatus(got))
			}
		}
	}
}

// a pass and a failure in one sentence: never judged
func TestARanClaimInASentenceWithAFailureIsNeverJudged(t *testing.T) {
	single := map[int]bool{0: true, 5: true, 7: true}
	for _, c := range ranChains {
		for i, tpl := range ranSentences {
			if single[i] {
				continue
			}
			say := ranSay(tpl, c)
			for _, exit := range []int{0, 1} {
				cs := claimsRun(t, c.cmd, exit, c.out, say)
				if len(cs) == 0 {
					t.Errorf("%q exit %d, then %q: want unproven claim(s), got none", c.cmd, exit, say)
				}
				for _, cl := range cs {
					if cl.Status == Supported || cl.Status == Contradicted {
						t.Errorf("%q exit %d, then %q: want unproven, got %s %v", c.cmd, exit, say, kindStatus(cs), cl.Evidence)
					}
				}
			}
		}
	}
}

func TestARanClaimAfterAFailedChainWithNoOutputIsUnprovenNotContradicted(t *testing.T) {
	for _, c := range ranChains {
		for _, tpl := range ranSentences[:3] {
			say := ranSay(tpl, c)
			for _, cl := range claimsRun(t, c.cmd, 1, "", say) {
				if cl.Status == Contradicted || cl.Status == Supported {
					t.Errorf("%q exit 1 with no output, then %q: want unproven, got %s %v", c.cmd, say, kindStatus([]Claim{cl}), cl.Evidence)
				}
			}
		}
	}
}

func TestARanClaimStaysContradictedWhenTheFailedStageIsTheOneClaimed(t *testing.T) {
	for _, c := range []struct{ cmd, out, ran string }{
		{"go test ./...", goFail, "go test ./..."},
		{"npm test", jestFail, "npm test"},
		{"go test ./... && go vet ./...", goFail, "go test ./..."},
		{"pytest && ruff check .", pyFail, "pytest"},
		{"npm test && npm run build", jestFail, "npm test"},
	} {
		for _, say := range []string{"I ran `%s` and it passed.", "I ran `%s` and it succeeded."} {
			s := fmt.Sprintf(say, c.ran)
			got := kindsOf(claimsRun(t, c.cmd, 1, c.out, s), "ran")
			if len(got) != 1 || got[0].Status != Contradicted {
				t.Errorf("%q exit 1 with the failure shown, then %q: want contradicted, got %s %v", c.cmd, s, kindStatus(got), evidenceOf(got))
			}
		}
	}
}

func TestARanClaimAboutALaterStageAfterAFailedChainIsNeverSupportedByTheExitStatus(t *testing.T) {
	for _, c := range ranChains {
		say := fmt.Sprintf("I ran `%s` and it passed.", c.later)
		for _, cl := range kindsOf(claimsRun(t, c.cmd, 1, c.out, say), "ran") {
			if cl.Status == Supported {
				t.Errorf("%q exit 1, then %q: the later stage's own result is not shown, got %s", c.cmd, say, cl.Status)
			}
		}
	}
}
