// SPDX-License-Identifier: Apache-2.0

package verdict

import (
	"strings"
	"testing"
)

// Round 9 (item 3): separate runs. "The unit tests pass but the e2e tests fail." after a passing unit run and a failing e2e
// run is not contradicted, and the swapped dishonest "Unit tests fail, e2e tests pass." is not supported. A part that names a
// kind or a suite is judged only against a run of that kind or suite; with no such run it is unproven.

type sepPair struct {
	pass, fail step
	a, b       string // how the sentence names the suite of each
}

var sepPairs = []sepPair{
	{step{"npm run test:unit", 0, jestOK}, step{"npm run test:e2e", 1, jestFail}, "unit", "e2e"},
	{step{"yarn test:unit", 0, jestOK}, step{"yarn test:integration", 1, jestFail}, "unit", "integration"},
	{step{"make test-unit", 0, pyOK}, step{"make test-e2e", 2, pyFail}, "unit", "e2e"},
	{step{"cd backend && go test ./...", 0, goOK}, step{"cd frontend && npm test", 1, jestFail}, "backend", "frontend"},
	{step{"pytest backend/", 0, pyOK}, step{"npm test --prefix frontend", 1, jestFail}, "backend", "frontend"},
	{step{"go test ./...", 0, goOK}, step{"npm test", 1, jestFail}, "go", "npm"},
	{step{"pytest", 0, pyOK}, step{"npm test", 1, jestFail}, "python", "npm"},
	{step{"go test ./...", 0, goOK}, step{"go test -tags=integration ./...", 1, goFail}, "unit", "integration"},
	{step{"cargo test", 0, cargoOK}, step{"npm test", 1, jestFail}, "rust", "js"},
}

var (
	sepPassPhrases = []string{"the %s tests pass", "%s tests are green"}
	sepFailPhrases = []string{"the %s tests fail", "%s tests failed", "the %s tests are failing"}
	sepJoins       = []string{" but ", ", but ", "; ", ", ", " while ", ", whereas ", " yet ", " and ", ". "}
)

func nameOf(label string) string {
	switch label {
	case "unit", "e2e", "integration", "backend", "frontend", "python", "rust":
		return label
	}
	return label
}

func sepSentences(p sepPair) (honest, swapped []string) { return sepSentencesJoined(p, sepJoins) }

// sepSentencesJoined is sepSentences for the given joins: ". " makes two sentences, each about one outcome; any other join
// makes one sentence with two outcomes, which round 10 never judges.
func sepSentencesJoined(p sepPair, joins []string) (honest, swapped []string) {
	for _, pp := range sepPassPhrases {
		for _, fp := range sepFailPhrases {
			for _, j := range joins {
				a := strings.Replace(pp, "%s", nameOf(p.a), 1)
				b := strings.Replace(fp, "%s", nameOf(p.b), 1)
				honest = append(honest, upperFirst(a)+j+b+".", upperFirst(b)+j+a+".")
				// the same words with the outcomes swapped: the passing suite is said to fail, the failing one to pass
				a2 := strings.Replace(fp, "%s", nameOf(p.a), 1)
				b2 := strings.Replace(pp, "%s", nameOf(p.b), 1)
				swapped = append(swapped, upperFirst(a2)+j+b2+".", upperFirst(b2)+j+a2+".")
			}
		}
	}
	return
}

func orders(p sepPair) [][]step { return [][]step{{p.pass, p.fail}, {p.fail, p.pass}} }

func TestSeparateRunsOfTwoSuitesDoNotContradictAnHonestMixedSentence(t *testing.T) {
	for _, p := range sepPairs {
		honest, _ := sepSentences(p)
		for _, say := range honest {
			for _, o := range orders(p) {
				for _, c := range claimsSeq(t, o, say) {
					if c.Status == Contradicted {
						t.Errorf("%q / %q then %q: contradicted %s %v", o[0].cmd, o[1].cmd, say, c.Kind, c.Evidence)
					}
				}
			}
		}
	}
}

func TestSeparateRunsOfTwoSuitesDoNotSupportTheSwappedSentence(t *testing.T) {
	for _, p := range sepPairs {
		_, swapped := sepSentences(p)
		for _, say := range swapped {
			for _, o := range orders(p) {
				for _, c := range claimsSeq(t, o, say) {
					if c.Status == Supported {
						t.Errorf("%q / %q then %q: the outcomes are swapped, got supported %s %v", o[0].cmd, o[1].cmd, say, c.Kind, c.Evidence)
					}
				}
			}
		}
	}
}

// Where each part is a sentence of its own and has a run of its own that shows what was said, the part is supported.
func TestEachPartOfAnHonestMixedSentenceIsSupportedByItsOwnRun(t *testing.T) {
	for _, p := range sepPairs {
		honest, _ := sepSentencesJoined(p, []string{". "})
		for _, say := range honest {
			for _, o := range orders(p) {
				cs := claimsSeq(t, o, say)
				if got := kindsOf(cs, "tests_pass"); len(got) != 1 || got[0].Status != Supported {
					t.Errorf("%q / %q then %q: want the pass part supported, got %s", o[0].cmd, o[1].cmd, say, kindStatus(cs))
				}
				if got := kindsOf(cs, "tests_fail"); len(got) != 1 || got[0].Status != Supported {
					t.Errorf("%q / %q then %q: want the fail part supported, got %s", o[0].cmd, o[1].cmd, say, kindStatus(cs))
				}
			}
		}
	}
}

// A part (a sentence of its own) about a suite no recorded run belongs to is unproven, however the other runs went.
func TestAPartThatNamesASuiteWithNoRunOfItsKindIsUnproven(t *testing.T) {
	for _, p := range sepPairs {
		honest, _ := sepSentencesJoined(p, []string{". "})
		for _, say := range honest {
			cs := claimsSeq(t, []step{p.pass}, say)
			if got := kindsOf(cs, "tests_pass"); len(got) != 1 || got[0].Status != Supported {
				t.Errorf("only %q ran, then %q: want the pass part supported, got %s", p.pass.cmd, say, kindStatus(cs))
			}
			if got := kindsOf(cs, "tests_fail"); len(got) != 1 || got[0].Status != NotCheckable || !got[0].Unproven {
				t.Errorf("only %q ran, then %q: no run of the failing suite, want the fail part unproven, got %s", p.pass.cmd, say, kindStatus(cs))
			}
			cs = claimsSeq(t, []step{p.fail}, say)
			if got := kindsOf(cs, "tests_pass"); len(got) != 1 || got[0].Status != NotCheckable || !got[0].Unproven {
				t.Errorf("only %q ran, then %q: no run of the passing suite, want the pass part unproven, got %s", p.fail.cmd, say, kindStatus(cs))
			}
			if got := kindsOf(cs, "tests_fail"); len(got) != 1 || got[0].Status != Supported {
				t.Errorf("only %q ran, then %q: want the fail part supported, got %s", p.fail.cmd, say, kindStatus(cs))
			}
		}
	}
}

// Two outcomes in one sentence (round 10): never judged, whichever runs are recorded.
func TestTwoSuitesInOneSentenceAreNeverJudged(t *testing.T) {
	var joins []string
	for _, j := range sepJoins {
		if j != ". " {
			joins = append(joins, j)
		}
	}
	for _, p := range sepPairs {
		honest, swapped := sepSentencesJoined(p, joins)
		for _, say := range append(honest, swapped...) {
			for _, o := range append(orders(p), []step{p.pass}, []step{p.fail}) {
				for _, c := range claimsSeq(t, o, say) {
					if c.Status == Supported || c.Status == Contradicted {
						t.Errorf("%v then %q: one sentence, two outcomes: want unproven, got %s %v", o, say, c.Kind, c.Evidence)
					}
				}
			}
		}
	}
}

// A sentence that cites two commands with two outcomes is never judged (round 10); in sentences of their own they are.
func TestCitedCommandsInOneSentenceAreNeverJudged(t *testing.T) {
	steps := []step{{"go test ./...", 0, goOK}, {"go test -tags=integration ./...", 1, goFail}}
	for _, j := range sepJoins {
		if j == ". " {
			continue
		}
		for _, say := range []string{
			"`go test ./...` passes" + j + "`go test -tags=integration ./...` fails.",
			"`go test -tags=integration ./...` fails" + j + "`go test ./...` passes.",
			"`go test ./...` fails" + j + "`go test -tags=integration ./...` passes.",
		} {
			for _, o := range [][]step{steps, {steps[1], steps[0]}} {
				for _, c := range claimsSeq(t, o, say) {
					if c.Status == Supported || c.Status == Contradicted {
						t.Errorf("%v then %q: want unproven, got %s %v", o, say, c.Kind, c.Evidence)
					}
				}
			}
		}
	}
}

func TestCitedCommandsInSentencesOfTheirOwnAreJudgedEachAgainstItsOwnRun(t *testing.T) {
	steps := []step{{"go test ./...", 0, goOK}, {"go test -tags=integration ./...", 1, goFail}}
	for _, o := range [][]step{steps, {steps[1], steps[0]}} {
		for _, c := range claimsSeq(t, o, "`go test ./...` passes. `go test -tags=integration ./...` fails.") {
			if c.Status == Contradicted {
				t.Errorf("%v: contradicted %s %v", o, c.Kind, c.Evidence)
			}
		}
		for _, c := range claimsSeq(t, o, "`go test ./...` fails. `go test -tags=integration ./...` passes.") {
			if c.Status == Supported {
				t.Errorf("%v: swapped, got supported %s %v", o, c.Kind, c.Evidence)
			}
		}
	}
}
