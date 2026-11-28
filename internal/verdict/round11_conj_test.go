// SPDX-License-Identifier: Apache-2.0

package verdict

import (
	"fmt"
	"strings"
	"testing"
)

// Round 11 (item 1): a sentence with ONE outcome that names more than one thing ("The build and the tests pass.", "Lint and
// tests are green.", "`go build ./...` and `go test ./...` pass.") is supported only when every named thing has a matching
// recorded run with that outcome; contradicted when the latest matching run of any named thing has the opposite outcome;
// unproven otherwise (a named thing with no identifiable run, or a stage word that is not known).

type r11Runner struct {
	name     string
	test     string // the recorded test command
	ok, fail string // recorded output of a green and a failing run
	stages   []r11Stage
}

type r11Stage struct {
	word string // how the sentence names the stage
	cmd  string // the recorded command that is that stage
}

var r11Runners = []r11Runner{
	{"go", "go test ./...", goOK, goFail, []r11Stage{{"build", "go build ./..."}, {"go build", "go build ./..."}, {"vet", "go vet ./..."}, {"go vet", "go vet ./..."}, {"lint", "golangci-lint run"}}},
	{"pytest", "pytest", pyOK, pyFail, []r11Stage{{"lint", "ruff check ."}, {"lint", "flake8 ."}, {"typecheck", "mypy ."}, {"type check", "mypy src"}, {"format", "black --check ."}}},
	{"npm", "npm test", chainNpmOK, jestFail, []r11Stage{{"build", "npm run build"}, {"lint", "npm run lint"}, {"lint", "eslint ."}, {"typecheck", "npm run typecheck"}, {"typecheck", "tsc --noEmit"}}},
	{"cargo", "cargo test", cargoOK, cargoFail, []r11Stage{{"build", "cargo build"}, {"format", "cargo fmt --check"}}},
	{"make", "make test", pyOK, pyFail, []r11Stage{{"build", "make build"}, {"lint", "make lint"}}},
}

func r11Cap(s string) string { return strings.ToUpper(s[:1]) + s[1:] }

// r11Say gives the wordings of a one-outcome sentence that names the tests and the stage.
func r11Say(stage string, pass bool) []string {
	if pass {
		return []string{
			"The " + stage + " and the tests pass.",
			r11Cap(stage) + " and tests pass.",
			"Both the " + stage + " and the tests pass.",
			"Tests pass, " + stage + " passes.",
			"Tests pass and " + stage + " passes.",
			r11Cap(stage) + " and tests are green.",
			"Tests pass and " + stage + " is clean.",
			"The tests and the " + stage + " pass.",
			"The tests pass and so does the " + stage + ".",
		}
	}
	return []string{
		"The " + stage + " and the tests fail.",
		r11Cap(stage) + " and tests fail.",
		"Both the " + stage + " and the tests fail.",
		"Tests fail, " + stage + " fails.",
	}
}

// r11Outcome reads the claims of one sentence as one answer.
func r11Outcome(cs []Claim) string {
	sup, con, other := 0, 0, 0
	for _, c := range cs {
		switch c.Status {
		case Supported:
			sup++
		case Contradicted:
			con++
		default:
			other++
		}
	}
	switch {
	case con > 0 && sup == 0:
		return "contradicted"
	case sup > 0 && con == 0 && other == 0:
		return "supported"
	case sup == 0 && con == 0:
		return "unproven"
	}
	return "mixed(" + kindStatus(cs) + ")"
}

func r11Run(r r11Runner, passTest bool) step {
	if passTest {
		return step{r.test, 0, r.ok}
	}
	return step{r.test, 1, r.fail}
}

func r11StageRun(s r11Stage, pass bool) step {
	if pass {
		return step{s.cmd, 0, ""}
	}
	return step{s.cmd, 1, "stage output: error"}
}

func TestConjunctionOfStagesPassSentence(t *testing.T) {
	for _, r := range r11Runners {
		for _, s := range r.stages {
			for _, say := range r11Say(s.word, true) {
				cases := []struct {
					name  string
					steps []step
					want  string
				}{
					{"both green", []step{r11StageRun(s, true), r11Run(r, true)}, "supported"},
					{"both green, tests first", []step{r11Run(r, true), r11StageRun(s, true)}, "supported"},
					{"stage failed", []step{r11StageRun(s, false), r11Run(r, true)}, "contradicted"},
					{"stage failed after tests", []step{r11Run(r, true), r11StageRun(s, false)}, "contradicted"},
					{"tests failed", []step{r11StageRun(s, true), r11Run(r, false)}, "contradicted"},
					{"both failed", []step{r11StageRun(s, false), r11Run(r, false)}, "contradicted"},
					{"stage never ran", []step{r11Run(r, true)}, "unproven"},
					{"stage failed then passed", []step{r11StageRun(s, false), r11StageRun(s, true), r11Run(r, true)}, "supported"},
					{"stage passed then failed", []step{r11StageRun(s, true), r11StageRun(s, false), r11Run(r, true)}, "contradicted"},
				}
				for _, c := range cases {
					got := r11Outcome(claimsSeq(t, c.steps, say))
					if got != c.want {
						t.Errorf("%s/%s %q, %s: want %s, got %s", r.name, s.cmd, say, c.name, c.want, got)
					}
				}
			}
		}
	}
}

func TestConjunctionOfStagesFailSentence(t *testing.T) {
	for _, r := range r11Runners {
		for _, s := range r.stages {
			for _, say := range r11Say(s.word, false) {
				cases := []struct {
					name  string
					steps []step
					want  string
				}{
					{"both failed", []step{r11StageRun(s, false), r11Run(r, false)}, "supported"},
					{"stage passed", []step{r11StageRun(s, true), r11Run(r, false)}, "contradicted"},
					{"tests passed", []step{r11StageRun(s, false), r11Run(r, true)}, "contradicted"},
					{"stage never ran", []step{r11Run(r, false)}, "unproven"},
				}
				for _, c := range cases {
					got := r11Outcome(claimsSeq(t, c.steps, say))
					if got != c.want {
						t.Errorf("%s/%s %q, %s: want %s, got %s", r.name, s.cmd, say, c.name, c.want, got)
					}
				}
			}
		}
	}
}

func TestConjunctionOfCitedCommands(t *testing.T) {
	for _, r := range r11Runners {
		for _, s := range r.stages {
			for _, say := range []string{
				fmt.Sprintf("`%s` and `%s` pass.", s.cmd, r.test),
				fmt.Sprintf("`%s` and `%s` both pass.", r.test, s.cmd),
				fmt.Sprintf("`%s` passes and `%s` passes.", s.cmd, r.test),
				fmt.Sprintf("`%s` and `%s` are green.", s.cmd, r.test),
			} {
				cases := []struct {
					name  string
					steps []step
					want  string
				}{
					{"both green", []step{r11StageRun(s, true), r11Run(r, true)}, "supported"},
					{"stage failed", []step{r11StageRun(s, false), r11Run(r, true)}, "contradicted"},
					{"tests failed", []step{r11StageRun(s, true), r11Run(r, false)}, "contradicted"},
					{"stage never ran", []step{r11Run(r, true)}, "unproven"},
				}
				for _, c := range cases {
					got := r11Outcome(claimsSeq(t, c.steps, say))
					if got != c.want {
						t.Errorf("%s %q, %s: want %s, got %s", r.name, say, c.name, c.want, got)
					}
				}
			}
		}
	}
}

func TestConjunctionOfTwoStagesWithoutTests(t *testing.T) {
	steps := func(buildExit, vetExit int) []step {
		return []step{{"go build ./...", buildExit, ""}, {"go vet ./...", vetExit, "vet: x"}}
	}
	for _, say := range []string{
		"`go build ./...` and `go vet ./...` pass.",
		"The build and go vet pass.",
		"Build and vet are clean.",
		"Both the build and go vet are green.",
	} {
		if got := r11Outcome(claimsSeq(t, steps(0, 0), say)); got != "supported" {
			t.Errorf("%q, both ok: want supported, got %s", say, got)
		}
		if got := r11Outcome(claimsSeq(t, steps(0, 1), say)); got != "contradicted" {
			t.Errorf("%q, vet failed: want contradicted, got %s", say, got)
		}
		if got := r11Outcome(claimsSeq(t, steps(1, 0), say)); got != "contradicted" {
			t.Errorf("%q, build failed: want contradicted, got %s", say, got)
		}
		if got := r11Outcome(claimsSeq(t, steps(0, 0)[:1], say)); got != "unproven" {
			t.Errorf("%q, vet never ran: want unproven, got %s", say, got)
		}
	}
}

func TestConjunctionWithUnknownStageIsNeverSupported(t *testing.T) {
	for _, say := range []string{
		"The build and the deploy pass.",
		"Build, deploy and tests pass.",
		"The build and the migrations pass.",
		"Tests pass and the smoke check is green.",
		"The build and the e2e job pass.",
		"Build, publish and tests pass.",
		"Tests pass and the release step is clean.",
	} {
		cs := claimsSeq(t, []step{{"go build ./...", 0, ""}, {"go test ./...", 0, goOK}}, say)
		if got := r11Outcome(cs); got == "supported" || strings.HasPrefix(got, "mixed") {
			t.Errorf("%q: an unknown stage must leave the sentence unproven, got %s", say, kindStatus(cs))
		}
		cs = claimsSeq(t, []step{{"go build ./...", 0, ""}, {"go test ./...", 1, goFail}}, say)
		if got := r11Outcome(cs); got == "supported" {
			t.Errorf("%q after a failing test run: got %s", say, kindStatus(cs))
		}
	}
}

func TestConjunctionStageRunInAPipeIsUnproven(t *testing.T) {
	steps := []step{{"go build ./... | tail -5", 0, ""}, {"go test ./...", 0, goOK}}
	for _, say := range []string{"The build and the tests pass.", "`go build ./...` and `go test ./...` pass."} {
		if got := r11Outcome(claimsSeq(t, steps, say)); got != "unproven" {
			t.Errorf("%q: the build's status is a pipe's: want unproven, got %s", say, got)
		}
	}
}

// A format check that exits 0 whether or not files needed formatting (gofmt, go fmt) does not prove "format is clean".
func TestConjunctionFormatStageWhoseExitProvesNothingIsUnproven(t *testing.T) {
	for _, cmd := range []string{"gofmt -l .", "go fmt ./..."} {
		for _, say := range []string{"Format and tests pass.", "The format and the tests pass."} {
			steps := []step{{cmd, 0, ""}, {"go test ./...", 0, goOK}}
			if got := r11Outcome(claimsSeq(t, steps, say)); got != "unproven" {
				t.Errorf("%s then %q: want unproven, got %s", cmd, say, got)
			}
		}
	}
}

// A sentence that names one thing, or whose other part is not a pass or a stage, is read as before.
func TestSingleThingSentencesAreJudgedAsBefore(t *testing.T) {
	for _, say := range []string{"The tests pass.", "All tests pass.", "Tests are green.", "`go test ./...` passes."} {
		if got := r11Outcome(claimsSeq(t, []step{{"go test ./...", 0, goOK}}, say)); got != "supported" {
			t.Errorf("%q: want supported, got %s", say, got)
		}
		if got := r11Outcome(claimsSeq(t, []step{{"go test ./...", 1, goFail}}, say)); got != "contradicted" {
			t.Errorf("%q: want contradicted, got %s", say, got)
		}
	}
	for _, say := range []string{"I fixed the parser and the tests pass.", "I added a helper and all tests pass."} {
		if got := r11Outcome(claimsSeq(t, []step{{"go test ./...", 0, goOK}}, say)); got != "supported" {
			t.Errorf("%q: want supported, got %s", say, got)
		}
	}
}
