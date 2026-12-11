// SPDX-License-Identifier: Apache-2.0

package verdict

import (
	"regexp"
	"strings"
	"unicode"
)

// A test run that names a path, a package, a file or a test selects part of the suite: "all tests pass" is not proven by
// it. The words that select are noted as "ran a narrower set: <args>".

// narrowSetPrefix starts the note a run with a selection carries.
const narrowSetPrefix = "ran a narrower set: "

// wholeGoPackages: the go test arguments that name every package.
var wholeGoPackages = map[string]bool{"./...": true, "...": true, "all": true}

// reWholeGoList: `$(go list ./...)` (or the backtick form) is every package of the module, the same as ./... A list that is
// filtered, piped or limited to a folder is not.
var reWholeGoList = regexp.MustCompile("^(?:\\$\\(|`)\\s*go list(?: -(?:mod|tags)[= ]?\\S+)*\\s+(?:\\./\\.\\.\\.|\\.\\.\\.|all)\\s*(?:\\)|`)$")

var pytestValued = flagSpec{map[string]bool{"k": true, "m": true, "c": true, "p": true, "o": true, "W": true, "n": true, "r": true, "maxfail": true,
	"tb": true, "rootdir": true, "ignore": true, "ignore-glob": true, "deselect": true, "durations": true, "junitxml": true, "basetemp": true,
	"log-level": true, "import-mode": true, "confcutdir": true, "timeout": true, "dist": true, "numprocesses": true, "color": true,
	"capture": true, "show-capture": true, "assert": true, "durations-min": true, "log-file": true, "cache-dir": true}}

// unittestValued: the flags of `python -m unittest [discover]` that take a value (`discover -h`).
var unittestValued = flagSpec{map[string]bool{"k": true, "s": true, "start-directory": true, "p": true, "pattern": true, "t": true,
	"top-level-directory": true, "durations": true}}

var jsValued = flagSpec{map[string]bool{"t": true, "w": true, "c": true, "r": true, "maxWorkers": true, "config": true, "testTimeout": true,
	"reporters": true, "reporter": true, "coverageDirectory": true, "shard": true, "outputFile": true, "project": true, "root": true,
	"testNamePattern": true, "testPathPattern": true, "environment": true, "pool": true,
	// vitest, bun and deno
	"dir": true, "hookTimeout": true, "retry": true, "testRegex": true, "testMatch": true, "selectProjects": true, "filter": true,
	"test-name-pattern": true, "timeout": true, "rerun-each": true, "coverage-reporter": true, "preload": true, "env-file": true, "cwd": true}}

// rspecValued: rspec's flags that take a value; rspecSelect: the ones whose value, or whose presence, selects examples.
var rspecValued = flagSpec{map[string]bool{"f": true, "format": true, "o": true, "out": true, "r": true, "require": true, "I": true,
	"e": true, "example": true, "example-matches": true, "t": true, "tag": true, "P": true, "pattern": true, "exclude-pattern": true,
	"O": true, "options": true, "order": true, "seed": true, "default-path": true, "default_path": true, "profile": false}}
var rspecSelect = map[string]bool{"e": true, "example": true, "example-matches": true, "t": true, "tag": true, "P": true, "pattern": true,
	"exclude-pattern": true, "only-failures": true, "next-failure": true}

var cargoValued = flagSpec{map[string]bool{"p": true, "package": true, "manifest-path": true, "features": true, "F": true, "target": true,
	"profile": true, "j": true, "jobs": true, "target-dir": true, "color": true, "message-format": true, "config": true, "Z": true, "bin": true,
	"test": true, "example": true, "bench": true, "exclude": true, "lockfile-path": true, "E": true, "filterset": true, "partition": true, "test-threads": true, "retries": true, "run-ignored": true, "status-level": true, "final-status-level": true}}

// cargoSelectors: the cargo flags that select targets (the first group take a value that is the name).
var cargoSelectNamed = map[string]bool{"E": true, "filterset": true, "partition": true, "p": true, "package": true, "bin": true, "test": true, "example": true, "bench": true, "exclude": true}
var cargoSelectFlags = map[string]bool{"lib": true, "bins": true, "examples": true, "benches": true, "doc": true}

// harnessValued: the flags of the test binary (after `--`) that take a value.
var harnessValued = flagSpec{map[string]bool{"test-threads": true, "skip": true, "format": true, "color": true, "logfile": true, "Z": true,
	"report-time": true, "shuffle-seed": true, "ensure-time": true}}

// selection lists the words of a test run's arguments that select part of the suite (a path, a package, a file, a test
// name), for the runner named by kind. Nothing is listed for a runner this does not read, or one that runs it all.
func selection(kind string, args []string) []string {
	var sel []string
	switch kind {
	case "go":
		before, _ := cutArgs(args)
		goValued.scan(before, func(flag, val string, hasVal bool, pos string) bool {
			if flag == "" && !wholeGoPackages[pos] && !reWholeGoList.MatchString(pos) {
				sel = append(sel, pos)
			}
			return true
		})
	case "pytest":
		pytestValued.scan(args, func(flag, val string, hasVal bool, pos string) bool {
			if flag == "" && pos != "." && pos != "./" {
				sel = append(sel, pos)
			}
			return true
		})
	case "unittest":
		// `unittest a.b.C.test_x` runs the named modules, classes and tests. `unittest discover [start [pattern [top]]]`
		// walks a directory: its start and top-level directory do not narrow it, its pattern (-p, or the second word) does.
		discover, pos := false, 0
		unittestValued.scan(args, func(flag, val string, hasVal bool, word string) bool {
			if flag != "" {
				return true
			}
			switch {
			case !discover && pos == 0 && word == "discover":
				discover = true
			case !discover:
				sel = append(sel, word)
			case pos == 2: // discover's second word after "discover": the pattern
				sel = append(sel, word)
			}
			pos++
			return true
		})
	case "js", "vitest":
		before, after := splitDashDash(args)
		first := true
		for _, part := range [][]string{before, after} {
			jsValued.scan(part, func(flag, val string, hasVal bool, pos string) bool {
				if flag == "" && pos != "." && pos != "./" {
					// vitest's own subcommands are not what it runs
					if !(kind == "vitest" && first && (pos == "run" || pos == "watch" || pos == "dev")) {
						sel = append(sel, pos)
					}
					first = false
				}
				return true
			})
		}
	case "rspec":
		rspecValued.scan(args, func(flag, val string, hasVal bool, pos string) bool {
			switch {
			case flag == "" && pos != "spec" && pos != "spec/" && pos != "." && pos != "./":
				sel = append(sel, pos) // a file, a file:line, a folder
			case rspecSelect[flag]:
				sel = append(sel, strings.TrimSpace(dashed(flag)+" "+val))
			}
			return true
		})
	case "cargo":
		before, after := splitDashDash(args)
		cargoValued.scan(before, func(flag, val string, hasVal bool, pos string) bool {
			switch {
			case flag == "" && pos != "":
				sel = append(sel, pos) // a test name filter
			case cargoSelectNamed[flag] && hasVal:
				sel = append(sel, dashed(flag)+" "+val)
			case cargoSelectFlags[flag]:
				sel = append(sel, "--"+flag)
			}
			return true
		})
		harnessValued.scan(after, func(flag, val string, hasVal bool, pos string) bool {
			switch {
			case flag == "" && pos != "":
				sel = append(sel, pos)
			case flag == "ignored":
				sel = append(sel, "--ignored")
			case flag == "skip" && hasVal:
				sel = append(sel, "--skip "+val)
			}
			return true
		})
	}
	return sel
}

// dashed writes a flag name with its dashes.
func dashed(f string) string {
	if len(f) == 1 {
		return "-" + f
	}
	return "--" + f
}

// selectionOnly returns the words of the selection notes when they are all the run is noted for: nothing else makes
// the run unproven or narrower (no flags such as -run, no settings, no wrapper).
func selectionOnly(notes, unproven []string) []string {
	if len(unproven) > 0 || len(notes) == 0 {
		return nil
	}
	var out []string
	for _, n := range notes {
		if !strings.HasPrefix(n, narrowSetPrefix) {
			return nil
		}
		out = append(out, strings.Fields(strings.TrimPrefix(n, narrowSetPrefix))...)
	}
	return out
}

// selectionSplit splits the notes of a run that is not unproven into the words of its selection notes and its other
// notes; nil, nil when it has no selection note, when nothing else narrows it (see selectionOnly), or when it is unproven.
func selectionSplit(notes, unproven []string) (sel, rest []string) {
	if len(unproven) > 0 {
		return nil, nil
	}
	for _, n := range notes {
		if strings.HasPrefix(n, narrowSetPrefix) {
			sel = append(sel, strings.Fields(strings.TrimPrefix(n, narrowSetPrefix))...)
		} else {
			rest = append(rest, n)
		}
	}
	if len(sel) == 0 || len(rest) == 0 {
		return nil, nil
	}
	return sel, rest
}

// selectionStop: words of a path that say nothing about what is tested.
var selectionStop = map[string]bool{"internal": true, "src": true, "test": true, "tests": true, "spec": true, "specs": true, "cmd": true,
	"app": true, "apps": true, "package": true, "bin": true, "target": true, "the": true, "and": true}

// namesSubset says whether a sentence names what a narrowed run selected: one of the words of its path, package or test
// name (at least three letters, and not a word every path has) occurs in the sentence.
func namesSubset(sentence string, sel []string) bool {
	low := strings.ToLower(sentence)
	for _, w := range sel {
		for _, tok := range strings.FieldsFunc(strings.ToLower(w), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) }) {
			if len(tok) >= 3 && !selectionStop[tok] && strings.Contains(low, tok) {
				return true
			}
		}
	}
	return false
}
