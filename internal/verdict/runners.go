// SPDX-License-Identifier: Apache-2.0

package verdict

import (
	"regexp"
	"strings"

	"github.com/OneDro1d/onedroid-indie/internal/shellcmd"
)

// narrowFlagsByRunner: the flags that select part of a test run, for the runners whose command line is known. A short flag
// means different things to different runners (-t is a test name filter for jest and vitest, the top-level directory for
// unittest discover; -p is the file pattern for unittest discover, a plugin for pytest and the parallelism for go), so a
// runner is judged by its own list. What each list rests on:
//   - go: `go help testflag` (-run, -skip, -short; the go flag parser takes one or two dashes).
//   - pytest: `pytest --help` of pytest 8 (-k, -m, --deselect, --lf/--last-failed, --ignore, --ignore-glob).
//     -p is "early-load plugin", not a filter.
//   - unittest: `python -m unittest -h` and `python -m unittest discover -h` (-k; discover -p/--pattern). -s and -t are
//     the start and the top-level directory: the whole suite below them still runs. A module or test name narrows
//     too: that is read in selection (selection.go).
//   - jest: `jest --help` of jest 29 (-t/--testNamePattern, --testPathPattern, --findRelatedTests, -o/--onlyChanged,
//     -f/--onlyFailures, --changedSince, --lastCommit, --testRegex, --testMatch, --shard, --selectProjects, --filter)
//     and jest 30's --testPathPatterns.
//   - vitest: `vitest --help` of vitest 1 (-t/--testNamePattern, --dir, --shard, --changed).
//     jest reads its command line with yargs and vitest with cac: both take the kebab-case spelling of a camelCase flag
//     (--test-name-pattern), so both spellings are listed. A runner's list keeps every filter the shared list knew for it.
var narrowFlagsByRunner = map[string][]string{
	"go":       {"-run", "--run", "-skip", "--skip", "-short", "--short"},
	"pytest":   {"-k", "-m", "--deselect", "--lf", "--last-failed", "--ignore", "--ignore-glob"},
	"unittest": {"-k", "-p", "--pattern"},
	"jest": {"-t", "--testNamePattern", "--test-name-pattern", "--testPathPattern", "--test-path-pattern",
		"--testPathPatterns", "--test-path-patterns", "--findRelatedTests", "--find-related-tests", "-o", "--onlyChanged",
		"--only-changed", "-f", "--onlyFailures", "--only-failures", "--changedSince", "--changed-since", "--lastCommit",
		"--last-commit", "--filter", "--testRegex", "--test-regex", "--testMatch", "--test-match", "--shard",
		"--selectProjects", "--select-projects"},
	"vitest": {"-t", "--testNamePattern", "--test-name-pattern", "--dir", "--shard", "--changed"},
}

// narrowFlags select part of a test run when the runner is not one of narrowFlagsByRunner (a script that runs a runner
// that is not known, make, gradle, mvn, bun, deno and the rest): a run with one of them is not "all the tests". A flag that
// means something else for a runner that is known is not in the list of that runner.
var narrowFlags = []string{"-run", "-skip", "-short", "-k", "-m", "--deselect", "--lf", "--last-failed",
	"-t", "--testNamePattern", "--testPathPattern", "--findRelatedTests", "--onlyChanged", "-g", "--grep", "--filter",
	"--tests", "-Dtest", "-Dit.test", "--skip",
	// pytest leaves paths and globs out, jest and vitest match files by pattern, shard the run or look at a directory
	"--ignore", "--ignore-glob", "--test-name-pattern", "--testRegex", "--testMatch", "--shard", "--dir", "--changed", "--selectProjects"}

// narrower lists the narrowing flags among the arguments of a run of the given runner ("" when it is not known).
func narrower(runner string, args []string) []string {
	flags, ok := narrowFlagsByRunner[runner]
	if !ok {
		flags = narrowFlags
	}
	var out []string
	for _, a := range args {
		for _, f := range flags {
			if a == f || strings.HasPrefix(a, f+"=") || (strings.HasPrefix(f, "-D") && strings.HasPrefix(a, f)) {
				out = append(out, f)
				break
			}
		}
	}
	return out
}

// prefixOf says whether name is full or a prefix of it at least min characters long: the tools that parse long options
// with getopt or argparse take a unique prefix.
func prefixOf(name, full string, min int) bool {
	return len(name) >= min && strings.HasPrefix(full, name)
}

// pytestNoRun says whether the arguments make pytest list, print or set up without running a test. The long options may
// be abbreviated.
func pytestNoRun(args []string) bool {
	for _, a := range args {
		name, _, _ := strings.Cut(a, "=")
		switch name {
		case "-h", "-V", "--co":
			return true
		}
		if !strings.HasPrefix(name, "--") {
			continue
		}
		for _, f := range []struct {
			full string
			min  int
		}{{"--help", 4}, {"--version", 6}, {"--fixtures", 5}, {"--fixtures-per-test", 12}, {"--setup-plan", 9}, {"--setup-only", 9}, {"--collect-only", 9}, {"--markers", 6}} {
			if prefixOf(name, f.full, f.min) {
				return true
			}
		}
	}
	return false
}

func hasAny(args []string, flags ...string) bool {
	for _, a := range args {
		name, _, _ := strings.Cut(a, "=")
		for _, f := range flags {
			if name == f {
				return true
			}
		}
	}
	return false
}

// args before the first "--" and after it
func splitDashDash(args []string) (before, after []string) {
	for i, a := range args {
		if a == "--" {
			return args[:i], args[i+1:]
		}
	}
	return args, nil
}

// flagValue says whether a flag word of a tool takes the next word as its value. name has its dashes stripped.
type flagSpec struct {
	valued map[string]bool
}

// scan walks the arguments, calling visit with each flag (dashes stripped, with its value when it has one) and each
// positional word (flag == "").
func (f flagSpec) scan(args []string, visit func(flag, value string, hasValue bool, positional string) bool) {
	for i := 0; i < len(args); i++ {
		a := args[i]
		if !strings.HasPrefix(a, "-") || a == "-" || a == "--" {
			if !visit("", "", false, a) {
				return
			}
			continue
		}
		name := strings.TrimLeft(a, "-")
		val, hasEq := "", false
		if k := strings.Index(name, "="); k >= 0 {
			name, val, hasEq = name[:k], name[k+1:], true
		}
		if f.valued[name] && !hasEq && i+1 < len(args) {
			i++
			val, hasEq = args[i], true
		}
		if !visit(name, val, hasEq, "") {
			return
		}
	}
}

var goValued = flagSpec{map[string]bool{"run": true, "skip": true, "bench": true, "benchtime": true, "count": true, "cpu": true, "timeout": true, "p": true,
	"parallel": true, "tags": true, "coverprofile": true, "cpuprofile": true, "memprofile": true, "blockprofile": true, "mutexprofile": true, "outputdir": true,
	"exec": true, "vet": true, "o": true, "covermode": true, "coverpkg": true, "fuzz": true, "fuzztime": true, "fuzzminimizetime": true, "mod": true,
	"modfile": true, "C": true, "gcflags": true, "ldflags": true, "asmflags": true, "overlay": true, "pkgdir": true, "toolexec": true, "trace": true,
	"list": true, "shuffle": true}}

// goTest reads the arguments of `go test`: whether it runs tests at all, and what it notes.
func goTest(args []string) (notes []string, runs bool) {
	if before, _ := cutArgs(args); len(before) < len(args) {
		args = before
	}
	runs = true
	goValued.scan(args, func(flag, val string, hasVal bool, pos string) bool {
		switch flag {
		case "c":
			if !hasVal || val != "false" {
				runs = false
			}
		case "n", "h", "help", "list":
			runs = false
		case "count":
			if hasVal && val == "0" {
				notes = append(notes, "ran with -count=0, which runs no test: it is not a full run")
			}
		case "fuzz":
			if hasVal && val != "" {
				notes = append(notes, "ran with -fuzz, which runs only the fuzz target, not the whole suite")
			}
		case "exec":
			notes = append(notes, "ran with -exec, which runs the test binary through another program: it is not proven that the tests ran")
		}
		return true
	})
	return notes, runs
}

// cutArgs cuts at `-args`: what follows belongs to the test binary.
func cutArgs(args []string) (before, after []string) {
	for i, a := range args {
		if a == "-args" || a == "--args" {
			return args[:i], args[i+1:]
		}
	}
	return args, nil
}

// reMakeSubSuite: a make target that runs a named part of the tests: test-unit, test_e2e, integration-test.
var reMakeSubSuite = regexp.MustCompile(`^(?:test[-_:][\w:.-]+|[\w:.-]+[-_]tests?)$`)

// reMakeSelVar: the make variables that conventionally name which tests to run (TEST=, FILE=, PYTEST_ARGS=, ARGS= ...).
var reMakeSelVar = regexp.MustCompile(`(?i)^(?:tests?|test_?(?:file|files|path|paths|name|names|case|cases|args|flags|filter|pattern)|files?|pytest_args|args|pkg|package|run|k|t|filter|specs?)$`)

var rePython = regexp.MustCompile(`^python[0-9.]*$`)

// makeTargets reads `make` arguments: whether it only prints or checks (-n, -q), and its targets. A word that is the
// value of -f, -C, -o, -W is not a target.
func makeTargets(args []string) (targets []string, noRun bool) {
	valuedShort := "fCoWI"
	valuedLong := map[string]bool{"file": true, "makefile": true, "directory": true, "old-file": true, "assume-old": true, "what-if": true, "new-file": true,
		"assume-new": true, "include-dir": true}
	// -j (jobs) and -l (load average) take an optional value: a separate word is theirs only when it is a number
	// (GNU make: `make -l test vet` runs test and vet, `make -j 4 build` runs build).
	optionalShort := "jl"
	optionalLong := map[string]bool{"jobs": true, "load-average": true, "max-load": true}
	numberNext := func(i int) bool {
		return i+1 < len(args) && args[i+1] != "" && args[i+1][0] >= '0' && args[i+1][0] <= '9'
	}
	for i := 0; i < len(args); i++ {
		a := args[i]
		switch {
		case a == "--":
			targets = append(targets, args[i+1:]...)
			return
		case strings.HasPrefix(a, "--"):
			name, _, hasVal := strings.Cut(a[2:], "=")
			if prefixOf(name, "dry-run", 2) || prefixOf(name, "just-print", 4) || prefixOf(name, "recon", 3) || prefixOf(name, "question", 2) {
				noRun = true
			}
			if valuedLong[name] && !hasVal || optionalLong[name] && !hasVal && numberNext(i) {
				i++
			}
		case strings.HasPrefix(a, "-") && len(a) > 1:
			for k, r := range a[1:] {
				if r == 'n' || r == 'q' {
					noRun = true
				}
				last := k == len(a)-2
				if strings.ContainsRune(valuedShort, r) {
					if last {
						i++
					}
					break
				}
				if strings.ContainsRune(optionalShort, r) {
					if last && numberNext(i) {
						i++
					}
					break
				}
			}
		case strings.Contains(a, "="):
		default:
			targets = append(targets, a)
		}
	}
	return
}

// gradleTasks reads gradle arguments: the tasks (not the value of an option), the excluded tasks and whether it is a dry run.
func gradleTasks(args []string) (tasks, excluded []string, dry bool) {
	valued := map[string]bool{"-p": true, "--project-dir": true, "-b": true, "--build-file": true, "-c": true, "--settings-file": true, "-g": true,
		"--gradle-user-dir": true, "-I": true, "--init-script": true, "--tests": true}
	for i := 0; i < len(args); i++ {
		a := args[i]
		switch {
		case a == "-x" || a == "--exclude-task":
			if i+1 < len(args) {
				i++
				excluded = append(excluded, args[i])
			}
		case a == "-m" || a == "--dry-run":
			dry = true
		case strings.HasPrefix(a, "-"):
			if valued[a] {
				i++
			}
		default:
			tasks = append(tasks, a)
		}
	}
	return
}

func isTestTask(s string) bool { return s == "test" || strings.HasSuffix(s, ":test") }

// testRunner says whether the words of one command run a test suite, and notes how it is narrower than all the tests
// (or why it is not proven to have run them). A tool run that lists, prints, dry-runs, compiles only or skips the
// tests is not a test run.
func testRunner(words []string) ([]string, bool) {
	if words = plainRunner(words); len(words) == 0 {
		return nil, false
	}
	var args, notes []string
	kind := ""         // which runner, for the selection by path, package or name
	runner := ""       // which runner, for the flags that narrow it (narrowFlagsByRunner)
	var extra []string // what the launcher already selected (a pnpm --filter, a yarn workspace)
	prog := baseName(words[0])
	switch {
	case prog == "go":
		rest := shellcmd.WithoutGoChdir(words)[1:] // `go -C dir test ./...` is `go test ./...` run in dir
		if len(rest) < 1 || rest[0] != "test" {
			return nil, false
		}
		n, runs := goTest(rest[1:])
		if !runs {
			return nil, false
		}
		notes, args, kind, runner = n, rest[1:], "go", "go"
	case prog == "pytest" || prog == "py.test":
		args, kind, runner = words[1:], "pytest", "pytest"
		if pytestNoRun(args) {
			return nil, false
		}
	case rePython.MatchString(prog):
		mod := ""
		for i := 1; i+1 < interpreterWords(words); i++ {
			if words[i] == "-m" {
				mod, args = words[i+1], words[i+2:]
				break
			}
		}
		switch mod {
		case "pytest":
			kind, runner = "pytest", "pytest"
			if pytestNoRun(args) {
				return nil, false
			}
		case "unittest":
			kind, runner = "unittest", "unittest"
			if hasAny(args, "-h", "--help") {
				return nil, false
			}
		default:
			return nil, false
		}
	case prog == "uv" || prog == "uvx":
		rest := words[1:]
		if prog == "uv" {
			if len(rest) == 0 || rest[0] != "run" {
				return nil, false
			}
			rest = rest[1:]
		}
		for len(rest) > 0 && strings.HasPrefix(rest[0], "-") {
			if rest[0] == "--with" || rest[0] == "--python" || rest[0] == "-p" {
				rest = rest[1:]
			}
			if len(rest) > 0 {
				rest = rest[1:]
			}
		}
		if len(rest) == 0 {
			return nil, false
		}
		return testRunner(rest)
	case prog == "poetry" || prog == "pipenv":
		// poetry run pytest, pipenv run pytest: the launcher runs what follows
		if len(words) < 3 || words[1] != "run" {
			return nil, false
		}
		return testRunner(words[2:])
	case prog == "pdm" || prog == "rye":
		// pdm run pytest, rye run pytest, pdm run test: the launcher runs what follows
		if len(words) < 3 || words[1] != "run" {
			return nil, false
		}
		if isTestScript(words[2]) {
			args = words[3:]
			break
		}
		return testRunner(words[2:])
	case prog == "hatch" && len(words) >= 3 && words[1] == "run" && hatchInner(words[2:]) != nil:
		return testRunner(hatchInner(words[2:]))
	case prog == "docker" || prog == "docker-compose" || prog == "podman" || prog == "podman-compose":
		inner, ok := containerCommand(prog, words[1:])
		if !ok {
			return nil, false
		}
		return testRunner(inner)
	case prog == "npm" || prog == "yarn" || prog == "pnpm":
		a, sel, ok := scriptTestArgs(prog, words[1:])
		if !ok {
			// `pnpm vitest run`, `yarn jest`, `npm exec jest`: the launcher runs a test runner binary
			inner, lsel, lok := launchedTestRunner(prog, words[1:])
			if !lok {
				return nil, false
			}
			n, ok := testRunner(inner)
			if ok && len(lsel) > 0 {
				n = append(n, narrowSetPrefix+strings.Join(lsel, " "))
			}
			return n, ok
		}
		args, kind, extra = a, "js", sel
		if hasAny(args, "--help", "-h", "--version", "--listTests", "--list-tests") || hasAny(args, jestNoRun...) {
			return nil, false
		}
	case prog == "cargo" && len(words) >= 3 && words[1] == "nextest" && (words[2] == "run" || words[2] == "r"):
		args, kind = words[3:], "cargo"
		if hasAny(args, "--no-run", "--help", "-h") {
			return nil, false
		}
	case prog == "cargo":
		if len(words) < 2 || words[1] != "test" {
			return nil, false
		}
		args, kind = words[2:], "cargo"
		before, after := splitDashDash(args)
		if hasAny(before, "--no-run", "--help", "-h") || hasAny(after, "--list", "--help", "-h") {
			return nil, false
		}
	case prog == "dotnet":
		if len(words) < 2 || words[1] != "test" {
			return nil, false
		}
		args = words[2:]
		if hasAny(args, "--list-tests", "-t", "--help", "-h") {
			return nil, false
		}
	case prog == "bun" || prog == "deno":
		if len(words) < 2 || words[1] != "test" {
			return nil, false
		}
		args, kind = words[2:], "js"
		if hasAny(args, "--help", "-h") {
			return nil, false
		}
	case prog == "make":
		targets, noRun := makeTargets(words[1:])
		whole := false
		var subs []string
		for _, w := range targets {
			switch {
			case w == "test" || w == "check" || w == "tests" || w == "test-all" || w == "all-tests":
				whole = true
			case reMakeSubSuite.MatchString(w):
				subs = append(subs, w)
			}
		}
		if (!whole && len(subs) == 0) || noRun {
			return nil, false
		}
		if !whole {
			extra = subs // a named sub-suite (test-unit, integration-test): not all the tests
		}
		for _, w := range words[1:] {
			if k, _, ok := strings.Cut(w, "="); ok && reMakeSelVar.MatchString(k) {
				extra = append(extra, w) // make test TEST=spec/x_spec.rb: the variable names what to run
			}
		}
		args = words[1:]
	case prog == "gradle" || prog == "gradlew":
		tasks, excluded, dry := gradleTasks(words[1:])
		found := false
		for _, t := range tasks {
			if isTestTask(t) {
				found = true
			}
		}
		for _, x := range excluded {
			if isTestTask(x) {
				found = false
			}
		}
		if !found || dry {
			return nil, false
		}
		args = words[1:]
	case prog == "mvn" || prog == "mvnw":
		found := false
		for _, w := range words[1:] {
			if w == "test" || w == "verify" {
				found = true
			}
		}
		for i, w := range words[1:] {
			if (w == "-pl" || w == "--projects") && i+2 < len(words) {
				extra = append(extra, w+" "+words[i+2])
			}
		}
		if !found || hasAny(words[1:], "-h", "--help", "-v", "--version") {
			return nil, false
		}
		for _, w := range words[1:] {
			if w == "-DskipTests" || w == "-DskipTests=true" || w == "-Dmaven.test.skip" || w == "-Dmaven.test.skip=true" {
				return nil, false
			}
		}
		args = words[1:]
	case prog == "jest" || prog == "vitest" || prog == "rspec" || prog == "phpunit" || prog == "ctest":
		args = words[1:]
		switch prog {
		case "jest":
			kind, runner = "js", "jest"
		case "vitest":
			kind, runner = "vitest", "vitest"
		case "rspec":
			kind = "rspec"
		}
		if hasAny(args, "--help", "-h", "--version", "--listTests", "--list-tests", "--dry-run", "-N", "--show-only", "--list-suites") || hasAny(args, jestNoRun...) {
			return nil, false
		}
		if len(args) > 0 && args[0] == "list" && prog == "vitest" {
			return nil, false
		}
	case prog == "bundle":
		if len(words) >= 3 && words[1] == "exec" {
			return testRunner(words[2:])
		}
		return nil, false
	case prog == "npx" || prog == "bunx":
		if len(words) >= 2 {
			return testRunner(words[1:])
		}
		return nil, false
	default:
		a, sel, ok, handled := moreRunner(prog, words)
		if !handled || !ok {
			return nil, false
		}
		args, extra = a, sel
	}
	if sel := append(append([]string(nil), extra...), selection(kind, args)...); len(sel) > 0 {
		notes = append(notes, narrowSetPrefix+strings.Join(sel, " "))
	}
	if n := narrower(runner, args); len(n) > 0 {
		notes = append(notes, "ran a narrower set of tests than all of them ("+strings.Join(n, " ")+")")
	}
	return notes, true
}
