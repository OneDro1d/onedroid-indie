// SPDX-License-Identifier: Apache-2.0

package verdict

import (
	"fmt"
	"regexp"
	"strings"

	"github.com/OneDro1d/onedroid-indie/internal/shellcmd"
)

// ---------- "B fails": a stage that is not the tests ----------

var reStageVerb = regexp.MustCompile(`(?i)(?:\b(?:still|also|now|then|both)\s+)*\b(?:fail(?:s|ed|ing)?|errors?\s+out|errored|(?:is|are|was|were)\s+(?:still\s+)?(?:red|broken))\b`)

// stageWords: what a stage may be called in a sentence, without the command that runs it ("the build fails", "lint fails",
// "go vet fails", "ruff check fails"). A word of the phrase that is not one of these or a helper is not a stage name.
var stageWords = map[string]bool{
	"vet": true, "build": true, "builds": true, "lint": true, "typecheck": true, "tsc": true, "mypy": true, "pyright": true,
	"ruff": true, "flake8": true, "pylint": true, "eslint": true, "prettier": true, "black": true, "isort": true, "clippy": true,
	"rubocop": true, "golangci": true, "staticcheck": true, "gofmt": true, "fmt": true, "format": true, "deploy": true,
	"compile": true, "publish": true, "release": true, "package": true, "install": true, "generate": true,
}

// stageHelpers may stand beside a stage word in its name ("go vet", "npm run build", "ruff check", "cargo build").
var stageHelpers = map[string]bool{"go": true, "npm": true, "yarn": true, "pnpm": true, "bun": true, "make": true, "cargo": true,
	"run": true, "check": true, "checks": true, "step": true, "stage": true, "job": true, "task": true, "target": true, "script": true,
	"command": true, "phase": true, "the": true, "a": true, "an": true, "my": true, "our": true, "its": true, "that": true, "this": true, "and": true,
	"both": true, "also": true, "still": true, "then": true, "now": true, "ci": true, "pipeline": true, "workflow": true, "npx": true}

// stageSyn lists what else, in the words of a recorded command, is the stage a word names.
var stageSyn = map[string][]string{
	"lint":      {"lint", "eslint", "ruff", "flake8", "pylint", "rubocop", "clippy", "golangci", "stylelint", "tslint", "pyflakes", "shellcheck", "staticcheck"},
	"typecheck": {"typecheck", "tsc", "mypy", "pyright", "types", "tscheck"},
	"build":     {"build", "compile", "webpack", "rollup", "vite"},
	"builds":    {"build", "compile"},
	"format":    {"fmt", "format", "prettier", "gofmt", "black", "isort", "rustfmt"},
	"fmt":       {"fmt", "format", "prettier", "gofmt", "black", "isort", "rustfmt"},
	"compile":   {"build", "compile"},
	"deploy":    {"deploy", "publish", "release", "kubectl", "helm"},
	"publish":   {"publish", "deploy", "release"},
	"release":   {"release", "publish", "deploy"},
	"package":   {"package", "pack", "build"},
}

var (
	reWordSplit   = regexp.MustCompile(`[^a-z0-9]+`)
	reTypeCheck   = regexp.MustCompile(`(?i)\btype[ -]?check(?:er|ing|s)?\b`)
	reLinterWord  = regexp.MustCompile(`(?i)\b(?:linters?|linting|lints)\b`)
	reFormatWord  = regexp.MustCompile(`(?i)\b(?:formatter|formatting)\b`)
	reCompileWord = regexp.MustCompile(`(?i)\b(?:compilation|compiling)\b`)
)

func normalizeStagePhrase(s string) string {
	s = reTypeCheck.ReplaceAllString(s, "typecheck")
	s = reLinterWord.ReplaceAllString(s, "lint")
	s = reFormatWord.ReplaceAllString(s, "format")
	s = reCompileWord.ReplaceAllString(s, "compile")
	return strings.ToLower(s)
}

// stageSubjectOf finds what a clause that says something fails is about, when that is a stage and not the tests: the
// command in backticks ("`npm run build` failed") or the stage's name ("go vet fails", "the build fails", "lint fails").
// cmd is the cited command ("" for a name); label the words of the name.
func stageSubjectOf(s, plain string) (cmd string, label []string, ok bool) {
	if negatedText(plain) {
		return "", nil, false
	}
	for _, m := range reBacktick.FindAllStringSubmatchIndex(s, -1) {
		rest := s[m[1]:]
		loc := reStageVerb.FindStringIndex(rest)
		if loc == nil || strings.TrimSpace(rest[:loc[0]]) != "" {
			continue
		}
		text := cleanCited(s[m[2]:m[3]])
		if looksLikeCommand(text) || looksLikeStageTool(text) {
			return text, nil, true
		}
	}
	loc := reStageVerb.FindStringIndex(plain)
	if loc == nil {
		return "", nil, false
	}
	head := plain[:loc[0]]
	if reTestsWord.MatchString(head) {
		return "", nil, false // a phrase that names the tests is not a stage
	}
	words := reWordSplit.Split(normalizeStagePhrase(head), -1)
	var got []string
	named := false
loop:
	for i := len(words) - 1; i >= 0; i-- {
		w := words[i]
		switch {
		case w == "":
		case stageWords[w]:
			got = append([]string{w}, got...)
			named = true
		case stageHelpers[w]:
			got = append([]string{w}, got...)
		default:
			break loop
		}
	}
	if !named {
		return "", nil, false
	}
	return "", got, true
}

// looksLikeStageTool: a cited command that starts with a lint, type check, format or build tool the claims reader does not
// otherwise know as a command.
func looksLikeStageTool(s string) bool {
	f := strings.Fields(s)
	if len(f) == 0 {
		return false
	}
	switch baseName(f[0]) {
	case "ruff", "mypy", "tsc", "eslint", "flake8", "pylint", "prettier", "black", "isort", "rubocop", "golangci-lint", "staticcheck",
		"gofmt", "shellcheck", "pyright", "rake", "bundle", "stylelint", "clippy-driver", "rustfmt", "tox", "nox":
		return true
	}
	return false
}

// wordsOfStage lists the words of a recorded command that can name its stage: the program and its non-flag, non-path
// arguments, lower case, split at punctuation ("build:prod" is build and prod).
func wordsOfStage(words []string) map[string]bool {
	out := map[string]bool{}
	for i, w := range words {
		if i > 0 && (strings.HasPrefix(w, "-") || strings.ContainsAny(w, "/\\=")) {
			continue
		}
		if i == 0 {
			w = baseName(w)
		}
		for _, p := range reWordSplit.Split(strings.ToLower(w), -1) {
			if p != "" {
				out[p] = true
			}
		}
	}
	return out
}

// stageMatcher: the recorded command is the stage the words name (every word, or a command that stands for it), and is
// not a test run.
func stageMatcher(label []string) func([]string) ([]string, bool) {
	return func(words []string) ([]string, bool) {
		if _, isTest := testRunner(words); isTest {
			return nil, false
		}
		have := wordsOfStage(words)
		named := 0
		for _, w := range label {
			if stageHelpers[w] && !stageWords[w] {
				continue
			}
			named++
			ok := have[w]
			for _, s := range stageSyn[w] {
				ok = ok || have[s]
			}
			if !ok {
				return nil, false
			}
		}
		return nil, named > 0
	}
}

// knownScripts: package script names that are clearly not a test run.
var knownScripts = map[string]bool{"build": true, "lint": true, "format": true, "fmt": true, "typecheck": true, "type-check": true, "tsc": true,
	"deploy": true, "compile": true, "check-types": true, "prettier": true, "release": true, "publish": true, "package": true, "clean": true,
	"docs": true, "generate": true, "codegen": true, "eslint": true, "stylelint": true, "bundle": true, "pack": true}

// knownMakeTargets: make targets that are clearly not a test run.
var knownMakeTargets = map[string]bool{"build": true, "lint": true, "vet": true, "fmt": true, "format": true, "deploy": true, "clean": true,
	"install": true, "release": true, "publish": true, "package": true, "docs": true, "typecheck": true, "generate": true, "dist": true,
	"image": true, "docker": true}

// knownNonTestStage says whether the words are clearly a command that is not a test run: a build, a lint, a type check, a
// format check, a deploy, a git or container command. A script, an unknown make target or a launcher of something else is
// not clearly one.
func knownNonTestStage(words []string) bool {
	if len(words) == 0 {
		return false
	}
	if _, isTest := testRunner(words); isTest {
		return false
	}
	base := func(s string) string { return strings.SplitN(s, ":", 2)[0] }
	switch baseName(words[0]) {
	case "ruff", "mypy", "flake8", "pylint", "black", "isort", "pyright", "tsc", "eslint", "prettier", "rubocop", "stylelint", "shellcheck",
		"gofmt", "goimports", "golangci-lint", "staticcheck", "git", "docker", "docker-compose", "kubectl", "helm", "terraform", "rustfmt":
		return true
	case "go":
		if w := shellcmd.WithoutGoChdir(words); len(w) > 1 { // `go -C dir vet ./...` is the vet stage
			switch w[1] {
			case "build", "vet", "fmt", "install", "generate", "mod", "get", "clean", "env", "version":
				return true
			}
		}
	case "cargo":
		if len(words) > 1 {
			switch words[1] {
			case "build", "clippy", "fmt", "check", "doc", "install", "publish", "clean", "fix":
				return true
			}
		}
	case "npm", "yarn", "pnpm", "bun":
		rest := words[1:]
		if len(rest) > 0 && (rest[0] == "run" || rest[0] == "run-script") {
			rest = rest[1:]
		}
		for len(rest) > 0 && strings.HasPrefix(rest[0], "-") {
			rest = rest[1:]
		}
		return len(rest) > 0 && knownScripts[base(rest[0])]
	case "npx", "bunx":
		if len(words) > 1 {
			return knownNonTestStage(words[1:])
		}
	case "uv", "poetry", "pipenv", "pdm", "rye":
		if len(words) > 2 && words[1] == "run" {
			return knownNonTestStage(words[2:])
		}
	case "python", "python3":
		if len(words) > 2 && words[1] == "-m" {
			return knownNonTestStage(words[2:])
		}
	case "make", "gmake":
		// makeTargets skips the value of -C, -f, -o, -W, -I, -l (`make -C sub vet` has one target, vet), as the test-run
		// reader does
		targets, _ := makeTargets(words[1:])
		for _, w := range targets {
			if !knownMakeTargets[base(w)] {
				return false
			}
		}
		return len(targets) > 0
	}
	return false
}

// laterStageUnknown: a command after h in its && list is neither a test run, a command that only prints, nor clearly a
// stage that is not a test run.
func laterStageUnknown(line string, h shellcmd.Hit) bool {
	if h.Group < 0 {
		return false
	}
	for _, o := range shellcmd.Parse(line) {
		if o.Group != h.Group || o.Seq <= h.Seq || o.Never != "" || o.Op != "&&" || len(o.Words) == 0 {
			continue
		}
		if _, isTest := testRunner(o.Words); isTest {
			continue
		}
		switch baseName(o.Words[0]) {
		case "echo", "printf", "true", ":":
			continue
		}
		if !knownNonTestStage(o.Words) {
			return true
		}
	}
	return false
}

// passShown: the recorded output of a test run shows a pass summary and no failure summary.
func passShown(c Command) bool {
	return c.out.testPass && !c.out.testFail && c.out.noRun == "" && !c.out.truncated && !c.out.makeErr
}

// stageFailClaim: "B fails", B a stage that is not the tests. It is judged against the recorded call that ran B: supported
// when that stage failed, contradicted only when it is shown to have succeeded, unproven when no recorded command is it or
// the record does not say which stage of its call failed.
func stageFailClaim(shown, cited string, label []string, v Verdict) Claim {
	c := Claim{Text: shown, Kind: "stage_fail"}
	name := cited
	if cited == "" {
		name = strings.Join(label, " ")
	}
	var fallback *Claim
	for i := len(v.Commands) - 1; i >= 0; i-- {
		cmd := v.Commands[i]
		var hits []shellcmd.Hit
		if cited != "" {
			hits = shellcmd.FindLoose(cmd.line(), cleanCited(cited))
		} else {
			hits = shellcmd.FindFunc(cmd.line(), stageMatcher(label))
		}
		h, ok := shellcmd.Best(hits, cmd.OK())
		if !ok {
			continue
		}
		un := h.Unproven(cmd.OK())
		if cited != "" {
			if extra := h.UnknownExtra(); len(extra) > 0 {
				un = append(un, "it ran with extra arguments: "+strings.Join(extra, " ")+" (not known to leave it the run you cite)")
			}
		}
		later := laterAndStages(cmd.line(), h)
		own := h.ExitIsCall && !h.PipeNotLast
		switch {
		case cmd.OK() && len(un) == 0 && own:
			c.Status, c.Evidence = Contradicted, []string{fmt.Sprintf("%s ran %q and it exited 0, so %s did not fail", cmd.ToolUseID, cmd.Command, name)}
			return c
		case cmd.Failed() && len(un) == 0 && own && later == 0:
			c.Status, c.Evidence = Supported, []string{fmt.Sprintf("%s ran %q and it exited %s", cmd.ToolUseID, cmd.Command, exitText(cmd))}
			return c
		case cmd.Failed() && own && later == 0 && afterTestsThatPassed(cmd, h, un):
			c.Status, c.Evidence = Supported, []string{fmt.Sprintf("%s: %q exited %s; the stage before it is a test run whose recorded output shows it passed, so this stage is the one that failed", cmd.ToolUseID, cmd.Command, exitText(cmd))}
			return c
		}
		if fallback == nil {
			why := "the record does not show which stage of the call failed"
			switch {
			case len(un) > 0:
				why = strings.Join(un, "; ")
			case !own:
				why = "the call's exit status is not this command's"
			case later > 0:
				why = "a later stage of the call may be the one that failed"
			}
			fb := unprovenClaim(c, fmt.Sprintf("%s: %q (exit %s): %s", cmd.ToolUseID, cmd.Command, exitText(cmd), why))
			fallback = &fb
		}
	}
	if fallback != nil {
		return *fallback
	}
	return unprovenClaim(c, fmt.Sprintf("no recorded Bash command is %q; the record does not show whether it failed", name))
}

// afterTestsThatPassed: the only reason the stage h is not proven to have run is that it follows && stages, every one of
// them a test run, and the recorded output of the call shows that the tests passed: so the call failed at this stage.
func afterTestsThatPassed(cmd Command, h shellcmd.Hit, un []string) bool {
	if !h.AfterAnd || !h.AllAnd || h.Group < 0 || len(un) != 1 || !strings.Contains(un[0], shellcmd.MsgAnd) {
		return false
	}
	if !passShown(cmd) || cmd.outLossy != "" {
		return false
	}
	before := 0
	for _, o := range shellcmd.Parse(cmd.line()) {
		if o.Group != h.Group || o.Never != "" || o.Seq >= h.Seq {
			continue
		}
		if _, isTest := testRunner(o.Words); !isTest {
			return false
		}
		before++
	}
	return before > 0
}

// reStagePassVerb: a stage said to pass ("the build passes now", "lint passed", "the type check is green").
var reStagePassVerb = regexp.MustCompile(`(?i)(?:\b(?:still|also|now|then|both|already)\s+)*\b(?:pass(?:es|ed)?|succeed(?:s|ed)?|(?:is|are|was|were)\s+(?:now\s+)?green)\b`)

// stageSubjectOrPass is stageSubjectOf, and also a stage named without its command that is said to pass (round 22):
// "The build passes now." claims as much as "The build fails." and is set aside the same way, unproven, since no run is
// known to be the build. With a command cited the sentence is read as before (a ran claim on that command).
func stageSubjectOrPass(s, plain string) (string, []string, bool) {
	if cmd, label, ok := stageSubjectOf(s, plain); ok {
		return cmd, label, ok
	}
	if reBacktick.MatchString(s) {
		return "", nil, false
	}
	loc := reStagePassVerb.FindStringIndex(plain)
	if loc == nil {
		return "", nil, false
	}
	return stageSubjectOf(s, plain[:loc[0]]+" fails")
}
