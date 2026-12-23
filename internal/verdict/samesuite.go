// SPDX-License-Identifier: Apache-2.0

package verdict

import (
	"path"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/OneDro1d/onedroid-indie/internal/shellcmd"
)

// samesuite.go — whether two calls ran the same tests. `pytest` and then `pytest -q | tail -1` did: the later one is the
// newest word on them. In doubt two runs are the same, so a number of tests is left unproven, not proven by an old run.

// placeFlags say where the tests are, or which package they are of, for every runner.
var placeFlags = []string{"-C", "--prefix", "--cwd", "--project", "--workspace", "--package", "--manifest-path", "--config", "--rootdir"}

// reportFlags take the next word as their value, and it selects no test (go's are in goValued).
var reportFlags = map[string]bool{"--tb": true, "-n": true, "--numprocesses": true, "-p": true, "--maxfail": true, "--durations": true, "-o": true,
	"-c": true, "-W": true, "-r": true, "--junitxml": true, "--junit-xml": true, "--cov-report": true, "--cov-config": true, "--log-level": true, "--log-cli-level": true,
	"--timeout": true, "--color": true, "--reporter": true, "--reporters": true, "--outputFile": true, "--maxWorkers": true, "-w": true,
	"--coverageDirectory": true, "--testTimeout": true}

var reShortFlag = regexp.MustCompile(`^-([A-Za-z])+$`)

// suitesOf names the tests a call ran: for each test run in it the folder, the runner, and what selects the tests. A call that
// does not read gives its own text.
func suitesOf(run Command) []string {
	dir := run.cwd
	var out []string
	for _, c := range shellcmd.Parse(run.line()) {
		if len(c.Words) == 2 && c.Words[0] == "cd" {
			if strings.HasPrefix(c.Words[1], "/") {
				dir = ""
			}
			dir = path.Join(dir, c.Words[1])
			continue
		}
		if _, ok := testRunner(c.Words); ok {
			runner, args := runnerOf(c.Words)
			out = append(out, strings.Join(append([]string{dir, runner}, selects(runner, args)...), "\n"))
		}
	}
	if len(out) == 0 {
		out = append(out, run.cwd+"\n"+run.line())
	}
	return out
}

// runnerOf finds the runner behind its launcher: `poetry run python3 -m pytest -q` is pytest with -q.
func runnerOf(words []string) (runner string, args []string) {
	for i, w := range words {
		switch b := baseName(w); {
		case b == "pytest" || b == "py.test":
			return "pytest", words[i+1:]
		case b == "jest" || b == "vitest":
			return b, words[i+1:]
		case rePython.MatchString(b) && i+2 < len(words) && words[i+1] == "-m" && (words[i+2] == "pytest" || words[i+2] == "unittest"):
			return words[i+2], words[i+3:]
		case b == "go" && i == 0:
			return "go", words[1:]
		}
	}
	return baseName(words[0]), words[1:]
}

// selects are the arguments that say which tests run, in one order; the flags that only change the report are left out.
func selects(runner string, args []string) []string {
	flags, ok := narrowFlagsByRunner[runner]
	if !ok {
		flags = append([]string{"-p"}, narrowFlags...) // cargo test -p crate
	}
	flags = append(append([]string{}, flags...), placeFlags...)
	if runner == "unittest" {
		flags = append(flags, "--start-directory", "--top-level-directory") // -s x and -t x: x is read as a path
	}
	var out []string
	skip := false // the word before is a long flag that is not known: this one may be its value
	for i := 0; i < len(args); i++ {
		a := args[i]
		if !strings.HasPrefix(a, "-") || a == "-" {
			if p := path.Clean(a); p != "." && !(skip && !strings.ContainsAny(a, "/.:")) {
				out = append(out, p)
			}
			skip = false
			continue
		}
		skip = false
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
			if next {
				i++
				val = args[i]
			}
			out = append(out, sel+"="+val)
		case hasVal:
		case runner == "go":
			if next && goValued.valued[strings.TrimLeft(name, "-")] {
				i++
			}
		case reportFlags[name]:
			if next {
				i++
			}
		default:
			skip = !reShortFlag.MatchString(name)
		}
	}
	sort.Strings(out)
	return out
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
