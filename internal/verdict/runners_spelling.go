// SPDX-License-Identifier: Apache-2.0

package verdict

import (
	"regexp"
	"slices"
	"strings"
)

// runners_spelling.go — one spelling for a command that can be written in several ways, before testRunner and readSuite read
// it: `npm run -s test`, `npx --prefix plugin jest`, `cargo +nightly t`, `coverage run -m pytest`. An option that is not
// known here leaves the command as it is, and such a command is not taken for a test run.

var reCoverage = regexp.MustCompile(`^coverage[\d.-]*$`)

// reNodeScript: the program of a test runner under node_modules.
var reNodeScript = regexp.MustCompile(`(?:^|/)node_modules/(?:\.bin/(jest|vitest)|(jest)/bin/jest\.js|(vitest)/vitest\.mjs)$`)

// options: the options of a launcher that change nothing about which tests run. The value says whether the next word is theirs.
type options map[string]bool

// skip returns the index of the first word that is no option, or -1 at an option that is not known or has no value.
func (o options) skip(words []string) int {
	i := 0
	for i < len(words) && strings.HasPrefix(words[i], "-") && words[i] != "--" {
		name, _, hasVal := strings.Cut(words[i], "=")
		valued, known := o[name]
		if !known {
			return -1
		}
		if valued && !hasVal {
			i++
		}
		i++
	}
	if i > len(words) {
		return -1 // the last option has no value
	}
	return i
}

// npx runs the program in the current folder: --prefix says only where to find it.
var npxOptions = options{"--prefix": true, "-p": true, "--package": true, "--loglevel": true, "-y": false, "--yes": false, "--no": false,
	"--no-install": false, "-q": false, "--quiet": false, "-s": false, "--silent": false}

var xvfbOptions = options{"-e": true, "--error-file": true, "-f": true, "--auth-file": true, "-n": true, "--server-num": true, "-p": true,
	"--xauth-protocol": true, "-s": true, "--server-args": true, "-w": true, "--wait": true, "-a": false, "--auto-servernum": false,
	"-l": false, "--listen-tcp": false}

var nodeOptions = options{"--experimental-vm-modules": false, "--no-warnings": false, "--inspect": false, "--inspect-brk": false, "--expose-gc": false}

var cargoOptions = options{"--color": true, "--config": true, "-q": false, "--quiet": false, "-v": false, "-vv": false, "--verbose": false,
	"--locked": false, "--offline": false, "--frozen": false}

var coverageOptions = options{"--concurrency": true, "--context": true, "--data-file": true, "--include": true, "--omit": true,
	"--save-signal": true, "--source": true, "--debug": true, "--rcfile": true, "-a": false, "--append": false, "--branch": false,
	"-L": false, "--pylib": false, "-p": false, "--parallel-mode": false, "--timid": false}

// plainRunner returns the words of the command in its plain spelling. It never writes to words.
func plainRunner(words []string) []string {
	if len(words) < 2 {
		return words
	}
	prog, rest := baseName(words[0]), words[1:]
	switch {
	case scriptRunner[prog]:
		return optionsBeforeRun(prog, words)
	case prog == "npx":
		n := npxOptions.skip(rest)
		if n < 0 {
			return words
		}
		if n < len(rest) && rest[n] == "--" {
			n++
		}
		return slices.Concat(words[:1], rest[n:])
	case prog == "xvfb-run":
		if n := xvfbOptions.skip(rest); n >= 0 {
			return plainRunner(rest[n:])
		}
	case prog == "node":
		if n := nodeOptions.skip(rest); n >= 0 && n < len(rest) {
			if m := reNodeScript.FindStringSubmatch(rest[n]); m != nil {
				return slices.Concat([]string{m[1] + m[2] + m[3]}, rest[n+1:])
			}
		}
	case prog == "cargo":
		if strings.HasPrefix(rest[0], "+") {
			rest = rest[1:] // the toolchain
		}
		n := cargoOptions.skip(rest)
		if n < 0 || n == len(rest) {
			return words
		}
		sub := rest[n]
		if sub == "t" {
			sub = "test"
		}
		return slices.Concat(words[:1], []string{sub}, rest[n+1:])
	case reCoverage.MatchString(prog):
		return coveredModule(words, "python3", rest)
	case rePython.MatchString(prog) && len(rest) > 1 && rest[0] == "-m" && rest[1] == "coverage":
		return coveredModule(words, words[0], rest[2:])
	case rePython.MatchString(prog) && len(rest) > 1 && rest[0] == "-m" && (rest[1] == "tox" || rest[1] == "nox"):
		return rest[1:]
	}
	return words
}

// coveredModule reads the words after coverage: `run [options] -m pytest ...` is `python -m pytest ...`.
func coveredModule(words []string, python string, rest []string) []string {
	if len(rest) == 0 || rest[0] != "run" {
		return words
	}
	rest = rest[1:]
	i := slices.IndexFunc(rest, func(w string) bool { return w == "-m" || w == "--module" })
	if i < 0 || coverageOptions.skip(rest[:i]) != i {
		return words // it runs a file, or an option is not known
	}
	return slices.Concat([]string{python, "-m"}, rest[i+1:])
}

// optionsBeforeRun writes `npm run -s test` as `npm -s run test`: a package manager takes its options in both places.
func optionsBeforeRun(prog string, words []string) []string {
	tail, _ := launcherOptions(prog, words[1:])
	if len(tail) < 2 || tail[0] != "run" && tail[0] != "run-script" || !strings.HasPrefix(tail[1], "-") {
		return words
	}
	run := len(words) - len(tail)
	after := words[run+1:]
	script, _ := launcherOptions(prog, after)
	opts := after[:len(after)-len(script)]
	// with --if-present a missing script is no error, so nothing may have run
	if hasAny(opts, "--help", "-h", "--if-present") {
		return words
	}
	return slices.Concat(words[:1], opts, words[1:run+1], script)
}

// launcherPlace is the folder a launcher runs the program in. npm exec, like npx, runs it in the current one.
func launcherPlace(prog, dir string, opts []string) string {
	if prog != "npm" {
		dir, _ = takePlace(dir, opts)
	}
	return dir
}

// plainForJS: jest and vitest take no value for these two, so the word after one is a path. pytest's --color takes one.
func plainForJS(runner, flag string) bool {
	return (runner == "jest" || runner == "vitest") && (flag == "--color" || flag == "--coverage")
}
