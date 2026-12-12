// SPDX-License-Identifier: Apache-2.0

package verdict

import (
	"fmt"
	"regexp"
	"strings"

	"github.com/OneDro1d/onedroid-indie/internal/shellcmd"
)

// ---------- a conjunction of things in a one-outcome sentence ----------
//
// "The build and the tests pass.", "Lint and tests are green.", "`go build ./...` and `go test ./...` pass.", "Tests pass,
// build passes.": ONE outcome (all pass, or all fail) said of more than one thing. Reading only the tests part would
// make the sentence supported while the build, the lint or the vet run failed. So every named thing is read on its own:
//
//	supported:    every named thing has a matching recorded run with that outcome;
//	contradicted: the latest matching run of any named thing has the opposite outcome;
//	unproven:     otherwise (a stage with no identifiable run, a run that does not show its own status, a stage word that is
//	              not in the table below, a thing that is neither the tests, a stage nor a cited command).
//
// A sentence is read this way only when everything in it is a thing or a word of outcome: a sentence with a verb of its
// own ("I fixed the parser and the tests pass") is left to the clause reader.

// stageCanon: the stage a word names, for the stages a recorded command can be matched to (stageOfCommand).
var stageCanon = map[string]string{
	"build": "build", "builds": "build", "compile": "build",
	"lint": "lint", "eslint": "lint", "ruff": "lint", "flake8": "lint", "pylint": "lint", "golangci": "lint", "clippy": "lint",
	"vet":       "vet",
	"typecheck": "typecheck", "tsc": "typecheck", "mypy": "typecheck", "pyright": "typecheck",
	"format": "format", "fmt": "format", "prettier": "format", "black": "format", "gofmt": "format",
}

var (
	conjPassTok = map[string]bool{"pass": true, "passes": true, "passed": true, "passing": true, "green": true, "clean": true, "ok": true,
		"okay": true, "fine": true, "succeed": true, "succeeds": true, "succeeded": true, "success": true, "successful": true, "successfully": true}
	conjFailTok = map[string]bool{"fail": true, "fails": true, "failed": true, "failing": true, "red": true, "broken": true}
	conjFiller  = map[string]bool{"the": true, "a": true, "an": true, "my": true, "our": true, "both": true, "all": true, "now": true, "also": true,
		"again": true, "is": true, "are": true, "does": true, "do": true, "too": true, "so": true, "well": true, "as": true,
		// adverbs before the outcome that leave the list a list ("`npm test` and `go vet` both already passed", round 17);
		// "still", "just", "has" and "have" stay rejects below
		"already": true, "finally": true, "eventually": true, "fully": true, "cleanly": true}
	// words that make the sentence not a plain list of things with an outcome: a verb, a negation, a time, a condition
	conjReject = map[string]bool{"i": true, "we": true, "you": true, "it": true, "they": true, "he": true, "she": true, "this": true, "that": true,
		"these": true, "those": true, "there": true, "who": true, "which": true, "what": true, "not": true, "no": true, "never": true, "but": true,
		"however": true, "although": true, "though": true, "while": true, "yet": true, "except": true, "unless": true, "if": true, "because": true,
		"before": true, "after": true, "was": true, "were": true, "will": true, "would": true, "should": true, "could": true, "can": true,
		"cannot": true, "may": true, "might": true, "have": true, "has": true, "had": true, "been": true, "did": true, "to": true, "then": true,
		"still": true, "only": true, "just": true, "when": true, "once": true, "until": true, "since": true, "or": true, "nor": true, "with": true,
		"without": true, "of": true, "for": true, "from": true, "in": true, "by": true, "than": true, "most": true, "some": true, "few": true}
	// words that stand beside a thing's name without changing what it is ("go vet", "npm run build", "ruff check")
	conjNoise = map[string]bool{"go": true, "npm": true, "yarn": true, "pnpm": true, "bun": true, "npx": true, "make": true, "cargo": true,
		"run": true, "check": true, "checks": true, "step": true, "stage": true, "job": true, "task": true, "target": true, "script": true,
		"command": true, "phase": true, "ci": true, "pipeline": true, "workflow": true, "full": true, "whole": true, "entire": true,
		"existing": true, "unit": true}
	conjTestWord = map[string]bool{"test": true, "tests": true, "suite": true, "suites": true, "spec": true, "specs": true, "pytest": true,
		"jest": true, "vitest": true, "mocha": true}
	reConjSep = regexp.MustCompile(`\s*(?:,|;|&|\+|\band\b|\bthen\b|\bplus\b|\bas well as\b|\bso (?:does|do)\b|\bas (?:does|do)\b)\s*`)
	// rePathArg is a package or path argument written after a bare command ("go build ./...", "go vet ./cmd/api",
	// "go test pkg/..."): it names what the command ran on, not another thing of the list.
	rePathArg   = regexp.MustCompile(`(^|\s)[\w.~-]*(?:/|\.\.\.)[\w./~-]*`)
	reConjChars = regexp.MustCompile(`^[a-z0-9 ,;&+'-]+$`)
	reCmdToken  = regexp.MustCompile(`^cmd\d+$`)
)

// conjThing is one thing a conjunction names.
type conjThing struct {
	kind  string // tests, stage, cited, unknown
	stage string // canonical stage for kind stage; "" when it is a stage word with no command to match
	name  string // what to call it in the evidence
	cited string // the cited command

	stageish bool // an unknown name that calls itself a check, a step or a job
}

// conjunctionParts reads the sentence as a list of things and one outcome. ok is false when it is not such a sentence.
func conjunctionParts(s string) (things []conjThing, pass bool, ok bool) {
	if strings.ContainsAny(s, "\"“”()") {
		return nil, false, false
	}
	var cmds []string
	bad := false
	t := reBacktick.ReplaceAllStringFunc(s, func(m string) string {
		inner := cleanCited(m[1 : len(m)-1])
		if !looksLikeCommand(inner) && !looksLikeStageTool(inner) {
			bad = true
		}
		cmds = append(cmds, inner)
		return fmt.Sprintf(" cmd%d ", len(cmds)-1)
	})
	if bad {
		return nil, false, false
	}
	t = reZeroFail.ReplaceAllString(t, " ")
	t = stripPathArgs(t)
	t = normalizeStagePhrase(t)
	t = strings.TrimRight(strings.TrimSpace(t), ".!")
	if !reConjChars.MatchString(t) {
		return nil, false, false
	}
	sawPass, sawFail := false, false
	for _, seg := range reConjSep.Split(t, -1) {
		var r []string
		for _, w := range strings.Fields(strings.ReplaceAll(seg, "-", " ")) {
			switch {
			case conjPassTok[w]:
				sawPass = true
			case conjFailTok[w]:
				sawFail = true
			case conjFiller[w]:
			default:
				r = append(r, w)
			}
		}
		if len(r) == 0 {
			continue
		}
		th, ok := conjClassify(r, cmds)
		if !ok {
			return nil, false, false
		}
		things = append(things, th)
	}
	if sawPass == sawFail || len(things) < 2 {
		return nil, false, false
	}
	// only tests beside tests ("unit tests and e2e tests pass") is not a conjunction of stages
	// and an unknown name beside the tests only ("the unit and integration tests", "backend and frontend") is a kind of test
	// more often than a stage: it counts only when it says it is a check, a step or a job
	other := 0
	for _, th := range things {
		if th.kind == "stage" || th.kind == "cited" || (th.kind == "unknown" && th.stageish) {
			other++
		}
	}
	if other == 0 {
		return nil, false, false
	}
	return things, sawPass, true
}

// conjClassify says what one item of the list is. ok is false when the words are not a name (a verb, a pronoun ...).
func conjClassify(r []string, cmds []string) (conjThing, bool) {
	for _, w := range r {
		if conjReject[w] || strings.HasSuffix(w, "n't") || w[0] >= '0' && w[0] <= '9' {
			return conjThing{}, false
		}
		if reCmdToken.MatchString(w) {
			if len(r) != 1 {
				return conjThing{}, false
			}
			var n int
			fmt.Sscanf(w, "cmd%d", &n)
			return conjThing{kind: "cited", name: "`" + cmds[n] + "`", cited: cmds[n]}, true
		}
	}
	var core []string
	for _, w := range r {
		if !conjNoise[w] {
			core = append(core, w)
		}
	}
	name := strings.Join(r, " ")
	allTests, stage, allStage, anyCanon, unmatched := len(core) > 0, "", len(core) > 0, false, false
	for _, w := range core {
		if !conjTestWord[w] {
			allTests = false
		}
		c, known := stageCanon[w]
		switch {
		case known && (stage == "" || stage == c):
			stage, anyCanon = c, true
		case known || !stageWords[w]:
			allStage = false
		default:
			unmatched = true
		}
	}
	switch {
	case allTests:
		return conjThing{kind: "tests", name: "the tests"}, true
	case allStage && anyCanon && !unmatched:
		return conjThing{kind: "stage", stage: stage, name: name}, true
	case allStage:
		return conjThing{kind: "stage", name: name}, true // a stage word with no command to match (deploy, publish ...)
	}
	// a name of no known kind: acceptable only as a short noun phrase, never as a clause with a verb of its own
	if len(r) > 3 {
		return conjThing{}, false
	}
	for _, w := range r {
		if strings.HasSuffix(w, "ed") || strings.HasSuffix(w, "ing") {
			return conjThing{}, false
		}
	}
	th := conjThing{kind: "unknown", name: name}
	for _, w := range r {
		switch w {
		case "check", "checks", "step", "stage", "job", "task", "target", "phase", "script", "pipeline", "workflow", "command":
			th.stageish = true
		}
	}
	return th, true
}

// reNotPath is what rePathArg matches but is a count or a word, not a path ("60/60", "n/a").
var reNotPath = regexp.MustCompile(`(?i)^\s*(?:\d+/\d+|n/a)$`)

// stripPathArgs removes the package and path arguments of bare commands, keeping ratios and "n/a".
func stripPathArgs(t string) string {
	return rePathArg.ReplaceAllStringFunc(t, func(m string) string {
		if reNotPath.MatchString(m) {
			return m
		}
		if strings.HasPrefix(m, " ") || strings.HasPrefix(m, "\t") {
			return m[:1] + " "
		}
		return " "
	})
}

// stageWords name a stage beside the tests; reStageWord finds one as a whole word. It is wider than stageCanon: it
// also names stages no recorded command is matched to (packaging, a deploy, migrations), which can only be unproven.
var reStageWord = regexp.MustCompile(`(?i)\b(?:build|builds|compile|compiles|lint|linting|eslint|ruff|flake8|pylint|golangci-lint|clippy|vet|typecheck|type check|tsc|mypy|pyright|format|formatting|fmt|gofmt|prettier|black|mvn package|gradle package|packaging|deploy|deployment|install|migrations?|security scan|scan|bundle|release|publish|docker build)\b`)

// stageBesideTests says whether a one-outcome sentence about the tests also names a stage. The conjunction reader
// did not read it (a lead-in such as "Verified:", a tail such as "on my machine", a stage outside its table), so the
// clause reader would judge the tests alone and miss the stage: the sentence is set aside instead.
func stageBesideTests(s string) bool {
	t := strings.ToLower(reBacktick.ReplaceAllStringFunc(withoutWordQuotes(s), func(m string) string { return " " + m[1:len(m)-1] + " " }))
	if !mentionsTests(t) || !reStageWord.MatchString(t) {
		return false
	}
	pass, fail := false, false
	for _, w := range strings.FieldsFunc(t, func(r rune) bool { return !(r >= 'a' && r <= 'z') }) {
		pass = pass || conjPassTok[w]
		fail = fail || conjFailTok[w]
	}
	return pass != fail
}

// conjunctionClaim judges a one-outcome sentence that names several things. ok is false when the sentence is not one.
func conjunctionClaim(s, shown string, v Verdict) (Claim, bool) {
	things, pass, ok := conjunctionParts(s)
	if !ok {
		return Claim{}, false
	}
	want := "fail"
	kind := "stage_fail"
	if pass {
		want, kind = "pass", "stage_pass"
	}
	hasTests := false
	for _, th := range things {
		if th.kind == "tests" {
			hasTests = true
		}
	}
	if hasTests {
		kind = "tests_" + want
	}
	c := Claim{Text: shown, Kind: kind}
	opposite, allProven := false, true
	var notes []string
	for _, th := range things {
		got, why := conjJudge(th, shown, v)
		switch {
		case got == "?":
			allProven = false
			notes = append(notes, th.name+": unproven: "+why)
		case got != want:
			opposite = true
			notes = append(notes, th.name+": "+why)
		default:
			notes = append(notes, th.name+": "+why)
		}
	}
	switch {
	case opposite:
		c.Status, c.Evidence = Contradicted, notes
	case allProven:
		c.Status, c.Evidence = Supported, notes
	default:
		return unprovenClaim(c, strings.Join(notes, "; ")), true
	}
	return c, true
}

// conjJudge reads the record for one thing: "pass", "fail" or "?" (not proven either way), and why.
func conjJudge(th conjThing, shown string, v Verdict) (string, string) {
	switch th.kind {
	case "tests":
		return conjTests(testsPassClaim(shown, v, ""))
	case "cited":
		if len(shellcmd.FindFunc(th.cited, testRunner)) > 0 {
			return conjTests(citedTestPassClaim(shown, th.cited, v))
		}
		return conjLatestRun(v, func(c Command) []shellcmd.Hit { return shellcmd.FindLoose(c.line(), th.cited) }, true, th.cited)
	case "stage":
		if th.stage == "" {
			return "?", "no recorded command is known to be " + th.name
		}
		return conjLatestRun(v, func(c Command) []shellcmd.Hit { return shellcmd.FindFunc(c.line(), stageRunPred(th.stage)) }, false, th.name)
	}
	return "?", "the sentence names something that is neither the tests, a stage nor a cited command"
}

func conjTests(c Claim) (string, string) {
	why := strings.Join(c.Evidence, " ")
	switch {
	case c.Unproven || c.Status == NotCheckable:
		return "?", why
	case c.Status == Supported:
		return "pass", why
	case c.Status == Contradicted:
		return "fail", why
	}
	return "?", why
}

// conjLatestRun reads the latest recorded call that holds the command; that call alone decides.
func conjLatestRun(v Verdict, find func(Command) []shellcmd.Hit, cited bool, name string) (string, string) {
	for i := len(v.Commands) - 1; i >= 0; i-- {
		cmd := v.Commands[i]
		h, ok := shellcmd.Best(find(cmd), cmd.OK())
		if !ok {
			continue
		}
		un := h.Unproven(cmd.OK())
		un = append(un, h.Notes...)
		if cited {
			if extra := h.UnknownExtra(); len(extra) > 0 {
				un = append(un, "it ran with extra arguments: "+strings.Join(extra, " "))
			}
		}
		where := fmt.Sprintf("%s ran %q (exit %s)", cmd.ToolUseID, cmd.Command, exitText(cmd))
		own := h.ExitIsCall && !h.PipeNotLast
		later := laterAndStages(cmd.line(), h)
		switch {
		case len(un) > 0:
			return "?", where + ": " + strings.Join(un, "; ")
		case !own:
			return "?", where + ": the call's exit status is not this command's"
		case cmd.OK():
			return "pass", where
		case cmd.Failed() && later == 0:
			return "fail", where
		case cmd.Failed():
			return "?", where + ": a later stage of the call may be the one that failed"
		}
		return "?", where + ": its exit code is not in the transcript"
	}
	return "?", "no recorded Bash command is " + name
}

// stageRunPred matches a recorded command that is the given stage (build, lint, vet, typecheck, format).
func stageRunPred(stage string) func([]string) ([]string, bool) {
	return func(words []string) ([]string, bool) {
		if _, isTest := testRunner(words); isTest {
			return nil, false
		}
		got, notes := stageOfCommand(words)
		return notes, got == stage
	}
}

// stageOfCommand names the stage a command is, from this explicit list: build (go build, npm run build, cargo build,
// make build, mvn package, gradle build), lint (npm run lint, eslint, ruff, flake8, pylint, golangci-lint, cargo clippy,
// make lint), vet (go vet, make vet), typecheck (tsc, mypy, pyright, npm run typecheck, make typecheck) and format (gofmt,
// prettier, black, cargo fmt, npm run format, make fmt). Anything else is "". notes say why the exit status of a matching
// command is not enough to show the stage passed.
func stageOfCommand(words []string) (stage string, notes []string) {
	w := unwrapLauncher(words)
	if len(w) == 0 {
		return "", nil
	}
	second := ""
	if len(w) > 1 {
		second = w[1]
	}
	switch baseName(w[0]) {
	case "go":
		switch second {
		case "build":
			return "build", nil
		case "vet":
			return "vet", nil
		case "fmt":
			return "format", []string{"go fmt exits 0 whether or not files needed formatting"}
		}
	case "gofmt":
		return "format", []string{"gofmt exits 0 whether or not files needed formatting"}
	case "cargo":
		switch second {
		case "build":
			return "build", nil
		case "clippy":
			return "lint", nil
		case "fmt":
			return "format", nil
		}
	case "mvn", "gradle", "gradlew":
		if second == "package" || second == "build" {
			return "build", nil
		}
	case "eslint", "flake8", "pylint", "golangci-lint":
		return "lint", nil
	case "ruff":
		if second == "format" {
			return "format", nil
		}
		return "lint", nil
	case "tsc", "mypy", "pyright":
		return "typecheck", nil
	case "prettier", "black":
		return "format", nil
	case "npm", "yarn", "pnpm", "bun":
		rest := w[1:]
		if len(rest) > 0 && (rest[0] == "run" || rest[0] == "run-script") {
			rest = rest[1:]
		}
		for len(rest) > 0 && strings.HasPrefix(rest[0], "-") {
			rest = rest[1:]
		}
		if len(rest) > 0 {
			return stageOfTarget(strings.SplitN(rest[0], ":", 2)[0]), nil
		}
	case "make", "gmake":
		var targets []string
		for _, a := range w[1:] {
			if !strings.HasPrefix(a, "-") && !strings.Contains(a, "=") {
				targets = append(targets, a)
			}
		}
		if len(targets) == 1 {
			return stageOfTarget(targets[0]), nil
		}
	}
	return "", nil
}

// stageOfTarget names the stage of a package script or a make target.
func stageOfTarget(t string) string {
	switch t {
	case "build":
		return "build"
	case "lint":
		return "lint"
	case "vet":
		return "vet"
	case "typecheck", "type-check", "tsc", "check-types":
		return "typecheck"
	case "format", "fmt":
		return "format"
	}
	return ""
}

// unwrapLauncher drops a launcher in front of the program (npx, uv run, poetry run, python -m).
func unwrapLauncher(words []string) []string {
	for len(words) > 1 {
		switch baseName(words[0]) {
		case "npx", "bunx":
			words = words[1:]
			for len(words) > 1 && strings.HasPrefix(words[0], "-") {
				words = words[1:]
			}
		case "uv", "poetry", "pipenv", "pdm", "rye":
			if words[1] != "run" {
				return words
			}
			words = words[2:]
		case "python", "python3":
			if len(words) > 2 && words[1] == "-m" {
				words = words[2:]
			} else {
				return words
			}
		default:
			return words
		}
	}
	return words
}
