// SPDX-License-Identifier: Apache-2.0

package verdict

import (
	"path"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/OneDro1d/onedroid-indie/internal/shellcmd"
)

// samesuite.go — whether two calls ran the same tests. `pytest` and then `pytest -q | tail -1` did: the later one is the
// newest word on them. Two runs are of other tests only when they clearly are: another runner, or the same one with another
// folder, path, package, script or name. In doubt they are the same, so a number of tests is left unproven, not proven by
// an old run.

// suite is what one test run in a call ran.
type suite struct {
	runner string   // the runner behind its launcher; npm, yarn and pnpm are one, because they run the same script
	names  []string // what selects tests by name: a script, a package, -k
	where  []string // the folder, or the paths below it
	vague  bool     // the place cannot be read: cd "$X", or a folder left again
}

func sameSuite(a, b suite) bool {
	if a.runner == "" || b.runner == "" {
		return true
	}
	if a.runner != b.runner || !slices.Equal(a.names, b.names) {
		return false
	}
	return a.vague || b.vague || slices.Equal(a.where, b.where) || path.IsAbs(a.where[0]) != path.IsAbs(b.where[0])
}

// scriptRunner: the package managers that run the test script of the same package.json.
var scriptRunner = map[string]bool{"npm": true, "yarn": true, "pnpm": true}

// launchers run the runner named after them.
var launchers = map[string]bool{"uv": true, "uvx": true, "poetry": true, "pipenv": true, "pdm": true, "rye": true, "hatch": true, "docker": true,
	"docker-compose": true, "podman": true, "podman-compose": true, "bundle": true, "npx": true, "bunx": true, "npm": true, "yarn": true, "pnpm": true}

// sameRunner: two names of one program.
var sameRunner = map[string]string{"py.test": "pytest", "gradlew": "gradle", "mvnw": "mvn", "bazelisk": "bazel"}

// placeFlags name the folder the tests are in.
var placeFlags = map[string]bool{"-C": true, "--prefix": true, "--cwd": true, "--dir": true, "--directory": true, "--project-dir": true, "--root": true, "--rootDir": true}

// projectFlags select a package or a project, for every runner.
var projectFlags = []string{"--project", "--workspace", "--package", "--filter", "--config"}

// reportFlags take the next word as their value, and it selects no test (go's are in goValued).
var reportFlags = map[string]bool{"--tb": true, "-n": true, "--numprocesses": true, "-p": true, "--maxfail": true, "--durations": true, "-o": true,
	"-c": true, "-W": true, "-r": true, "--junitxml": true, "--junit-xml": true, "--cov-report": true, "--cov-config": true, "--log-level": true, "--log-cli-level": true,
	"--timeout": true, "--reporter": true, "--outputFile": true, "--cov": true, "--basetemp": true, "--log-file": true,
	"--log-file-level": true, "--html": true, "--capture": true, "--import-mode": true, "--confcutdir": true, "--cacheDirectory": true, "--coverage.reportsDirectory": true, "--maxWorkers": true, "-w": true,
	"--coverageDirectory": true, "--testTimeout": true, "--rootdir": true}

// plainFlags take no value and select no test; so do the flags that start with --no-.
var plainFlags = map[string]bool{"--verbose": true, "--quiet": true, "--exitfirst": true, "--showlocals": true, "--strict-markers": true,
	"--strict-config": true, "--cov-append": true, "--cov-branch": true, "--cache-clear": true, "--full-trace": true, "--disable-warnings": true,
	"--setup-show": true, "--self-contained-html": true, "--failed-first": true, "--new-first": true, "--runInBand": true, "--ci": true,
	"--forceExit": true, "--detectOpenHandles": true, "--passWithNoTests": true, "--run": true}

// unknownPlace stands for a path when a word may be a path or the value of a flag that is not known (unread is true for it).
const unknownPlace = "$"

// bareFlags select tests and take no value: the word after one is a path.
var bareFlags = map[string]bool{"-short": true, "--short": true, "--lf": true, "--last-failed": true, "-o": true, "--onlyChanged": true, "--only-changed": true,
	"-f": true, "--onlyFailures": true, "--only-failures": true, "--lastCommit": true, "--last-commit": true}

var reShortFlag = regexp.MustCompile(`^-([A-Za-z])+$`)

// unread: a word whose value the shell or the user's home decides.
func unread(w string) bool {
	return strings.ContainsAny(w, "$`*") || strings.HasPrefix(w, "~") || w == "-"
}

// suitesOf reads each test run in a call. A call that does not read is one that may have run any test.
func suitesOf(run Command) []suite {
	dir, vague, moved := run.cwd, false, false
	var out []suite
	for _, c := range shellcmd.Parse(run.line()) {
		if len(c.Words) > 0 && (c.Words[0] == "cd" || c.Words[0] == "pushd" || c.Words[0] == "popd") {
			moved = true
			if to := c.Words[len(c.Words)-1]; c.Words[0] == "popd" || len(c.Words) == 1 || unread(to) {
				vague = true
			} else {
				dir = under(dir, to)
			}
			continue
		}
		if _, ok := testRunner(c.Words); ok {
			s := readSuite(dir, c.Words)
			s.vague = s.vague || vague || moved && strings.Contains(run.line(), "(") // (cd a && pytest): the folder is left again
			out = append(out, s)
		}
	}
	if len(out) == 0 {
		out = append(out, suite{})
	}
	return out
}

func under(dir, p string) string {
	if path.IsAbs(p) {
		return path.Clean(p)
	}
	return path.Join(dir, p)
}

// readSuite reads the words of one test run: past the launcher, then by what the runner's arguments mean.
func readSuite(dir string, words []string) suite {
	words, s := plainRunner(words), suite{}
	prog := baseName(words[0])
	var sel []string
	script := false
	if scriptRunner[prog] {
		_, sel, script = scriptTestArgs(prog, words[1:])
		if !script {
			_, sel, _ = launchedTestRunner(prog, words[1:])
		}
	}
	for _, x := range sel {
		s.names = append(s.names, projectName(x))
	}
	if launchers[prog] && !script {
		for i := 1; i < len(words); i++ {
			if b := baseName(words[i]); rePython.MatchString(b) || b == "pytest" || b == "py.test" || b == "jest" || b == "vitest" || b == "mocha" || b == "rspec" || reCoverage.MatchString(b) {
				if _, ok := testRunner(words[i:]); ok {
					dir, words = launcherPlace(prog, dir, words[1:i]), plainRunner(words[i:])
					prog = baseName(words[0])
					break
				}
			}
		}
	}
	args := words[1:]
	if !rePython.MatchString(prog) { // python's own flags name no folder
		dir, args = takePlace(dir, args)
	}
	if n := sameRunner[prog]; n != "" {
		prog = n
	}
	s.runner = prog
	var names, paths []string
	switch {
	case script:
		s.runner = "a package.json script"
		rest, _ := launcherOptions(prog, args)
		name, rest := afterRun(rest)
		if name == "t" || name == "tst" {
			name = "test"
		}
		names, paths = selects("script", rest)
		names = append(names, name)
	case prog == "pdm" || prog == "rye" || prog == "hatch" || prog == "composer":
		// the script `test`, with or without `run` before it
		name, rest := afterRun(args)
		names, paths = selects("script", rest)
		names = append(names, name)
	case rePython.MatchString(prog):
		i := slices.Index(args, "-m")
		s.runner = args[i+1]
		if s.runner == "unittest" {
			names, paths = unittestSelects(args[i+2:])
		} else {
			names, paths = selects(s.runner, args[i+2:])
		}
	case prog == "vitest":
		if len(args) > 0 && (args[0] == "run" || args[0] == "watch" || args[0] == "dev") {
			args = args[1:]
		}
		names, paths = selects(prog, args)
	case prog == "cargo":
		for i := 0; i < len(args); i++ {
			if f, v, has := strings.Cut(args[i], "="); f == "--manifest-path" && (has || i+1 < len(args)) {
				if !has {
					v = args[i+1]
				}
				dir = under(dir, path.Dir(v))
			}
		}
		// `test`, or `nextest run`
		if args[0] == "nextest" {
			args = args[1:]
		}
		for _, x := range selection("cargo", args[1:]) {
			names = append(names, projectName(x))
		}
	case prog == "rspec":
		for _, x := range selection("rspec", args) { // spec, the default folder, is not in it
			if strings.HasPrefix(x, "-") {
				names = append(names, x)
			} else {
				paths = append(paths, x)
			}
		}
	case prog == "make":
		targets, _ := makeTargets(args)
		for _, t := range targets {
			if strings.Contains(t, "test") || t == "check" {
				names = append(names, t)
			}
		}
		for _, a := range args {
			if k, _, ok := strings.Cut(a, "="); ok && reMakeSelVar.MatchString(k) {
				names = append(names, a)
			}
		}
	case prog == "gradle":
		tasks, _, _ := gradleTasks(args)
		for _, t := range tasks {
			if isTestTask(t) {
				names = append(names, strings.TrimPrefix(t, ":"))
			}
		}
		names = append(names, parseArgs(args, "tests").sel("tests")...)
	case prog == "mvn":
		names = parseArgs(args, "pl", "projects").sel("pl", "projects")
		for _, a := range args {
			if strings.HasPrefix(a, "-Dtest=") || strings.HasPrefix(a, "-Dit.test=") {
				names = append(names, a)
			}
		}
	case prog == "go" || prog == "bun" || prog == "deno" || prog == "dotnet":
		if len(args) > 0 && args[0] == "test" {
			args = args[1:]
		}
		if prog == "go" {
			args, _ = cutArgs(args)
		}
		names, paths = selects(prog, args)
	default:
		if _, sel, _, ok := moreRunner(prog, words); ok {
			names = sel
			break
		}
		names, paths = selects(prog, args)
	}
	s.names = append(s.names, names...)
	for _, p := range paths {
		if unread(p) || prog == "go" && strings.Contains(strings.Split(p, "/")[0], ".") && p[0] != '.' {
			s.vague = true // a package by its import path may be the one a run before named by its folder
		}
		s.where = append(s.where, under(dir, p))
	}
	if len(paths) == 0 {
		s.where = []string{under(dir, ".")}
	}
	sort.Strings(s.names)
	sort.Strings(s.where)
	s.where = slices.Compact(s.where)
	return s
}

// afterRun is the script's name, with or without `run` before it, and the words after it.
func afterRun(words []string) (name string, rest []string) {
	if len(words) > 0 && (words[0] == "run" || words[0] == "run-script") {
		words = words[1:]
	}
	if len(words) == 0 {
		return "", nil
	}
	return words[0], words[1:]
}

// projectName: one spelling for `-w a`, `--workspace a` and yarn's `workspace a`, and for cargo's -p.
func projectName(sel string) string {
	flag, val, _ := strings.Cut(strings.Replace(sel, "=", " ", 1), " ")
	switch flag {
	case "-w", "--workspace", "workspace", "--filter":
		return "workspace " + val
	case "-p", "--package":
		return "package " + val
	}
	return sel
}

// takePlace takes the flags that name the folder out of the arguments, and returns that folder and the rest.
func takePlace(dir string, args []string) (string, []string) {
	var rest []string
	for i := 0; i < len(args); i++ {
		name, val, has := strings.Cut(args[i], "=")
		if !placeFlags[name] {
			rest = append(rest, args[i])
			continue
		}
		if !has && i+1 < len(args) {
			i++
			val = args[i]
		}
		dir = under(dir, val)
	}
	return dir, rest
}

// unittestSelects reads `python -m unittest [discover]`. With no name both walk the folder. A module is the path of its file.
func unittestSelects(args []string) (names, paths []string) {
	var words []string
	discover := false
	pattern := ""
	unittestValued.scan(args, func(flag, val string, hasVal bool, word string) bool {
		switch {
		case flag == "k":
			names = append(names, "-k="+val)
		case flag == "p" || flag == "pattern":
			pattern = val
		case flag == "s" || flag == "start-directory":
			paths = append(paths, val)
		case word == "discover" && len(words) == 0 && !discover:
			discover = true
		case word != "":
			words = append(words, word)
		}
		return true
	})
	if discover {
		// discover [start [pattern [top]]]
		if len(words) > 1 {
			pattern = words[1]
		}
		words = words[:min(1, len(words))]
	}
	if pattern != "" && pattern != "test*.py" {
		names = append(names, "-p="+pattern)
	}
	for i, p := range append(paths, words...) {
		p = strings.TrimSuffix(p, ".py")
		if !strings.Contains(p, "/") && p[:min(1, len(p))] != "." {
			p = strings.ReplaceAll(p, ".", "/")
		}
		if i < len(paths) {
			paths[i] = p
		} else {
			paths = append(paths, p)
		}
	}
	return names, paths
}

// selects are the arguments that say which tests run: the flags that select by name, and the paths. The flags that only
// change the report are left out.
func selects(runner string, args []string) (names, paths []string) {
	flags, ok := narrowFlagsByRunner[runner]
	if !ok {
		flags = narrowFlags
	}
	flags = append(append([]string{}, flags...), projectFlags...)
	if runner == "script" {
		flags = append(flags, "-w") // npm's --workspace; for jest it is --maxWorkers
	}
	unknown := false // a long flag before is not known: the words after it may be its values
	for i := 0; i < len(args); i++ {
		a := args[i]
		if a == "--" {
			unknown = false
			continue
		}
		if !strings.HasPrefix(a, "-") || a == "-" {
			if unknown || a == "true" || a == "false" { // yargs reads `--verbose false` as a flag and its value
				a = unknownPlace
			}
			paths = append(paths, path.Clean(a))
			continue
		}
		unknown = false
		name, val, hasVal := strings.Cut(a, "=")
		sel := ""
		for _, f := range flags {
			if name == f {
				sel = f
			} else if len(f) == 2 && !hasVal && strings.HasPrefix(a, f) && runner != "go" {
				sel, val, hasVal = f, a[2:], true // -kslow
			}
		}
		next := !hasVal && i+1 < len(args) && !strings.HasPrefix(args[i+1], "-")
		switch {
		case sel != "":
			if next && !bareFlags[sel] {
				i++
				val = args[i]
			}
			if runner == "go" {
				sel = "-" + strings.TrimLeft(sel, "-")
			}
			names = append(names, projectName(sel+"="+val))
		case hasVal:
		case runner == "go":
			if next && goValued.valued[strings.TrimLeft(name, "-")] {
				i++
			}
		case reportFlags[name] || name == "--color" && runner == "pytest":
			if next {
				i++
			}
		default:
			unknown = !reShortFlag.MatchString(name) && !plainFlags[name] && !strings.HasPrefix(name, "--no-") && !plainForJS(runner, name)
		}
	}
	return names, paths
}

// unittest's summary: "Ran 16 tests in 0.010s", an empty line, then "OK", "OK (skipped=2, expected failures=1)" or
// "FAILED (failures=1)".
var (
	reUnitRan    = regexp.MustCompile(`(?m)^Ran (\d+) tests? in [^\n]*\n\s*OK(?: \(([^)\n]*)\))?`)
	reUnitFailed = regexp.MustCompile(`(?m)^FAILED \((?:failures|errors|skipped|expected failures|unexpected successes)=`)
	reUnitNotRun = regexp.MustCompile(`(?:skipped|expected failures)=(\d+)`)
)

// showsFailure: the run failed, also when only unittest's own FAILED line says so (`python -m unittest || true`).
func showsFailure(run Command) bool { return runFailed(run) || reUnitFailed.MatchString(run.output) }

// passedOnly are the counts of tests a run's output shows as passed: all of them together, then each summary. Unlike
// passCounts it leaves out what unittest counted and did not pass: the skipped tests and the expected failures.
func passedOnly(run Command) []int {
	var each []int
	for _, m := range reUnitRan.FindAllStringSubmatch(run.output, -1) {
		n, _ := strconv.Atoi(m[1])
		for _, s := range reUnitNotRun.FindAllStringSubmatch(m[2], -1) {
			k, _ := strconv.Atoi(s[1])
			n -= k
		}
		each = append(each, n)
	}
	run.output = reRan.ReplaceAllString(run.output, "")
	if rest := passCounts(run); len(rest) > 0 {
		each = append(each, rest[1:]...)
	}
	if len(each) == 0 {
		return nil
	}
	sum := 0
	for _, k := range each {
		sum += k
	}
	return append([]int{sum}, each...)
}
