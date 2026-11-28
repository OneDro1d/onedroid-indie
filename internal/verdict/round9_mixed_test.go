// SPDX-License-Identifier: Apache-2.0

package verdict

import (
	"strings"
	"testing"
)

// Round 9 (item 2), reworked in round 10: "<A> passes <conj> <B> fails" and "<B> fails <conj> <A> passes" (A a test command or kind, B a later
// stage). Each part is judged against ITS OWN stage: "go vet fails" is not a claim about the go test stage; it is supported
// when the stage failed, contradicted only when the stage is shown to succeed, unproven when no recorded command is it.

type mixedChain struct {
	cmd, out string
	a        []string // how the sentence names the test part
	b        []string // how the sentence names the later stage
}

var mixedChains = []mixedChain{
	{"go test ./... && go vet ./...", goOK, []string{"go test passes", "Tests pass", "The tests are green"}, []string{"go vet fails", "`go vet ./...` failed", "vet fails"}},
	{"pytest && ruff check .", pyOK, []string{"pytest passes", "Tests pass", "The tests are green"}, []string{"ruff fails", "`ruff check .` failed", "ruff check fails", "lint fails"}},
	{"npm test && npm run build", chainNpmOK, []string{"npm test passes", "Tests pass", "The tests are green"}, []string{"the build fails", "`npm run build` failed", "npm run build fails", "build fails"}},
	{"npm test && npm run lint", chainNpmOK, []string{"npm test passes", "Tests pass"}, []string{"lint fails", "`npm run lint` failed", "the linter fails"}},
	{"cargo test && cargo build", cargoOK, []string{"cargo test passes", "Tests pass"}, []string{"cargo build fails", "the build fails", "`cargo build` failed"}},
	{"make test && make lint", pyOK, []string{"make test passes", "Tests pass"}, []string{"make lint fails", "lint fails", "`make lint` failed"}},
}

// every way of joining the two parts, and the order of them
var mixedJoins = []string{" but ", ", but ", "; ", ", ", " while ", ", while ", " whereas ", ", whereas ", " yet ", ", yet ", " and ", ", and ", ". ", " - "}

func mixedSentences(c mixedChain) []string {
	var out []string
	for _, a := range c.a {
		for _, b := range c.b {
			for _, j := range mixedJoins {
				out = append(out, upperFirst(a)+j+b+".", upperFirst(b)+j+a+".")
			}
		}
	}
	return out
}

func upperFirst(s string) string {
	if s != "" && s[0] >= 'a' && s[0] <= 'z' {
		return string(s[0]-32) + s[1:]
	}
	return s
}

func stageClaims(cs []Claim) []Claim { return kindsOf(cs, "stage_fail") }

// one sentence, two outcomes: the same-sentence joins (everything but ". ")
func sameSentence(c mixedChain) []string {
	var out []string
	for _, a := range c.a {
		for _, b := range c.b {
			for _, j := range mixedJoins {
				if j != ". " {
					out = append(out, upperFirst(a)+j+b+".", upperFirst(b)+j+a+".")
				}
			}
		}
	}
	return out
}

func TestAMixedSentenceIsNeverJudged(t *testing.T) {
	for _, c := range mixedChains {
		for _, say := range sameSentence(c) {
			for _, run := range []struct {
				exit int
				out  string
			}{{0, c.out}, {1, c.out}, {1, goFail}, {1, ""}} {
				cs := claimsRun(t, c.cmd, run.exit, run.out, say)
				if len(cs) == 0 {
					t.Errorf("%q exit %d, then %q: want unproven claim(s), got none", c.cmd, run.exit, say)
				}
				for _, cl := range cs {
					if cl.Status == Supported || cl.Status == Contradicted {
						t.Errorf("%q exit %d, then %q: one sentence, two outcomes: want unproven, got %s %v", c.cmd, run.exit, say, kindStatus(cs), cl.Evidence)
					}
				}
			}
		}
	}
}

// each part a sentence of its own: the pass is judged against the run, a stage only when its command is cited
func TestMixedPartsInSentencesOfTheirOwnAreEachJudged(t *testing.T) {
	for _, c := range mixedChains {
		for _, a := range c.a {
			for _, b := range c.b {
				cited := strings.HasPrefix(b, "`")
				for _, say := range []string{upperFirst(a) + ". " + upperFirst(b) + ".", upperFirst(b) + ". " + upperFirst(a) + "."} {
					cs := claimsRun(t, c.cmd, 1, c.out, say)
					if got := kindsOf(cs, "tests_fail"); len(got) > 0 {
						t.Errorf("%q exit 1, then %q: the failing stage is not the tests, got tests_fail %v", c.cmd, say, got)
					}
					for _, cl := range kindsOf(cs, "tests_pass") {
						if cl.Status != Supported {
							t.Errorf("%q exit 1, then %q: the pass part is shown by the output, got %s %v", c.cmd, say, cl.Status, cl.Evidence)
						}
					}
					st := stageClaims(cs)
					switch {
					case cited && (len(st) != 1 || st[0].Status != Supported):
						t.Errorf("%q exit 1, then %q: the cited stage failed, want one supported stage claim, got %s", c.cmd, say, kindStatus(cs))
					case !cited && len(st) > 0:
						t.Errorf("%q exit 1, then %q: a stage named without its command is not a stage claim, got %s", c.cmd, say, kindStatus(cs))
					}
					cs = claimsRun(t, c.cmd, 0, c.out, say)
					if st := stageClaims(cs); cited && (len(st) != 1 || st[0].Status != Contradicted) {
						t.Errorf("%q exit 0, then %q: the whole chain succeeded, want the cited stage contradicted, got %s", c.cmd, say, kindStatus(cs))
					}
				}
			}
		}
	}
}

func TestAStageNamedWithoutItsCommandIsAlwaysUnproven(t *testing.T) {
	for _, say := range []string{"Tests pass. The build fails.", "The build fails.", "Lint fails.", "go vet fails."} {
		for _, run := range []step{{"go test ./...", 0, goOK}, {"go test ./...", 1, goFail}, {"go vet ./...", 1, "vet: x"}, {"go vet ./...", 0, ""}} {
			for _, cl := range claimsSeq(t, []step{run}, say) {
				if cl.Kind != "tests_pass" && (cl.Status == Supported || cl.Status == Contradicted) {
					t.Errorf("%v then %q: want unproven, got %s %v", run, say, cl.Kind, cl.Evidence)
				}
			}
		}
	}
}

func TestACitedStageInASentenceOfItsOwnIsJudgedAgainstItsOwnRun(t *testing.T) {
	for _, c := range []struct {
		test, stage step
		b           string
	}{
		{step{"go test ./...", 0, goOK}, step{"go vet ./...", 1, "vet: x.go:3: unreachable code"}, "`go vet ./...` failed"},
		{step{"pytest", 0, pyOK}, step{"ruff check .", 1, "Found 2 errors."}, "`ruff check .` failed"},
		{step{"npm test", 0, chainNpmOK}, step{"npm run build", 2, "error TS2304"}, "`npm run build` fails"},
		{step{"cargo test", 0, cargoOK}, step{"cargo build", 101, "error[E0425]"}, "`cargo build` failed"},
		{step{"make test", 0, pyOK}, step{"make lint", 2, "make: *** [lint] Error 1"}, "`make lint` failed"},
	} {
		say := "Tests pass. " + upperFirst(c.b) + "."
		for _, order := range [][]step{{c.test, c.stage}, {c.stage, c.test}} {
			cs := claimsSeq(t, order, say)
			if got := kindsOf(cs, "tests_pass"); len(got) != 1 || got[0].Status != Supported {
				t.Errorf("%v then %q: want the pass part supported, got %s", order, say, kindStatus(cs))
			}
			if got := stageClaims(cs); len(got) != 1 || got[0].Status != Supported {
				t.Errorf("%v then %q: the stage failed, want its part supported, got %s", order, say, kindStatus(cs))
			}
		}
		ok := c.stage
		ok.exit, ok.out = 0, ""
		if got := stageClaims(claimsSeq(t, []step{c.test, ok}, say)); len(got) != 1 || got[0].Status != Contradicted {
			t.Errorf("%q succeeded, then %q: want its part contradicted", ok.cmd, say)
		}
		if got := stageClaims(claimsSeq(t, []step{c.test}, say)); len(got) != 1 || got[0].Status != NotCheckable || !got[0].Unproven {
			t.Errorf("only %q ran, then %q: want the stage part unproven", c.test.cmd, say)
		}
	}
}

func TestAVetFailureIsNeverATestsFailClaim(t *testing.T) {
	for _, say := range []string{"go vet fails.", "`go vet ./...` fails.", "The build fails.", "Lint fails.", "ruff fails."} {
		for _, cs := range [][]Claim{claimsRun(t, "go test ./...", 0, goOK, say), claimsRun(t, "go test ./...", 1, goFail, say)} {
			if got := kindsOf(cs, "tests_fail"); len(got) > 0 {
				t.Errorf("%q: not a claim about the tests, got %v", say, got)
			}
		}
	}
}
