// SPDX-License-Identifier: Apache-2.0

package verdict

import "strings"

// More test runners: monorepo and task runners, other languages' tools, build tools. Each reads the words of one command
// and says whether it runs tests (a listing, a dry run or another task is not), the arguments that follow, and what it
// selects of the suite (a project, a path, a session, a target): a run that selects is not "all the tests".

// parsedArgs holds the positional words of a command's arguments and its flags by name (dashes stripped), each flag with
// the values it was given (an empty string for a flag with none).
type parsedArgs struct {
	pos   []string
	flags map[string][]string
}

func parseArgs(args []string, valued ...string) parsedArgs {
	m := map[string]bool{}
	for _, v := range valued {
		m[v] = true
	}
	p := parsedArgs{flags: map[string][]string{}}
	flagSpec{m}.scan(args, func(flag, val string, hasVal bool, pos string) bool {
		if flag == "" {
			p.pos = append(p.pos, pos)
		} else {
			p.flags[flag] = append(p.flags[flag], val)
		}
		return true
	})
	return p
}

func (p parsedArgs) has(names ...string) bool {
	for _, n := range names {
		if _, ok := p.flags[n]; ok {
			return true
		}
	}
	return false
}

// sel lists "--name value" for each given flag the command has, in the order of names.
func (p parsedArgs) sel(names ...string) []string {
	var out []string
	for _, n := range names {
		for _, v := range p.flags[n] {
			dash := "--"
			if len(n) == 1 {
				dash = "-"
			}
			out = append(out, strings.TrimSpace(dash+n+" "+v))
		}
	}
	return out
}

// moreRunner reads the commands testRunner has no case of its own for. handled says the program is one it knows.
func moreRunner(prog string, w []string) (args, sel []string, ok, handled bool) {
	var f func([]string) ([]string, []string, bool)
	switch prog {
	case "turbo":
		f = turboRun
	case "nx":
		f = nxRun
	case "tox":
		f = toxRun
	case "nox":
		f = noxRun
	case "hatch":
		f = hatchRun
	case "just":
		f = justRun
	case "mix":
		f = mixRun
	case "swift":
		f = swiftRun
	case "flutter", "dart":
		f = flutterRun
	case "php":
		f = phpRun
	case "composer":
		f = composerRun
	case "rake":
		f = rakeRun
	case "rails":
		f = railsRun
	case "bazel", "bazelisk":
		f = bazelRun
	case "sbt":
		f = sbtRun
	default:
		return nil, nil, false, false
	}
	args, sel, ok = f(w)
	return args, sel, ok, true
}

func turboRun(w []string) ([]string, []string, bool) {
	p := parseArgs(w[1:], "filter", "concurrency", "cwd", "env-mode", "output-logs", "log-order", "cache-dir", "token", "team", "api", "login")
	tasks := p.pos
	if len(tasks) > 0 && tasks[0] == "run" {
		tasks = tasks[1:]
	}
	found := false
	for _, t := range tasks {
		found = found || isTestScript(t)
	}
	if !found || p.has("dry", "dry-run", "graph", "help", "h", "version") {
		return nil, nil, false
	}
	return w[1:], p.sel("filter"), true
}

func nxRun(w []string) ([]string, []string, bool) {
	p := parseArgs(w[1:], "t", "target", "targets", "p", "projects", "exclude", "configuration", "c", "parallel", "base", "head", "files", "skip-nx-cache")
	if len(p.pos) == 0 || p.has("help", "h", "version", "graph") {
		return nil, nil, false
	}
	switch p.pos[0] {
	case "test": // nx test <project>
		if len(p.pos) < 2 {
			return w[1:], []string{"the project of the current folder"}, true
		}
		return w[1:], []string{p.pos[1]}, true
	case "run": // nx run <project>:test
		if len(p.pos) >= 2 {
			if parts := strings.Split(p.pos[1], ":"); len(parts) >= 2 && isTestScript(strings.Join(parts[1:], ":")) {
				return w[1:], []string{parts[0]}, true
			}
		}
	case "run-many", "affected":
		for _, k := range []string{"t", "target", "targets"} {
			for _, v := range p.flags[k] {
				for _, t := range strings.Split(v, ",") {
					if isTestScript(t) {
						sel := p.sel("p", "projects", "exclude")
						if p.pos[0] == "affected" {
							sel = append(sel, "the affected projects")
						}
						return w[1:], sel, true
					}
				}
			}
		}
	}
	return nil, nil, false
}

// toxSubcommands: the tox 4 subcommands that do not run the tests.
var toxSubcommands = map[string]bool{"list": true, "l": true, "config": true, "c": true, "devenv": true, "d": true, "exec": true, "e": true,
	"depends": true, "de": true, "quickstart": true, "q": true, "schema": true}

func toxRun(w []string) ([]string, []string, bool) {
	before, after := splitDashDash(w[1:])
	p := parseArgs(before, "e", "env", "f", "factor", "m", "label", "c", "conf", "x", "override", "workdir", "root", "config-file", "j", "p", "parallel", "o")
	if len(p.pos) > 0 && toxSubcommands[p.pos[0]] {
		return nil, nil, false
	}
	if p.has("l", "a", "listenvs", "listenvs-all", "showconfig", "help", "h", "version", "notest", "devenv", "d") {
		return nil, nil, false
	}
	sel := p.sel("e", "env", "f", "factor", "m", "label")
	for _, a := range after {
		if !strings.HasPrefix(a, "-") {
			sel = append(sel, a) // a test selected through the posargs
		}
	}
	return before, sel, true
}

func noxRun(w []string) ([]string, []string, bool) {
	before, after := splitDashDash(w[1:])
	p := parseArgs(before, "f", "noxfile", "s", "session", "sessions", "k", "keywords", "t", "tags", "p", "python", "pythons", "default-venv-backend", "r")
	if p.has("l", "list", "list-sessions", "help", "h", "version", "install-only") {
		return nil, nil, false
	}
	sel := p.sel("s", "session", "sessions", "k", "keywords", "t", "tags", "p", "python", "pythons")
	for _, a := range after {
		if !strings.HasPrefix(a, "-") {
			sel = append(sel, a)
		}
	}
	return before, sel, true
}

func hatchRun(w []string) ([]string, []string, bool) {
	if len(w) < 2 {
		return nil, nil, false
	}
	switch w[1] {
	case "test":
		p := parseArgs(w[2:], "i", "include", "x", "exclude", "py", "python", "randomize", "parallel", "retries", "retry-delay", "e", "env")
		if p.has("help", "h") {
			return nil, nil, false
		}
		return w[2:], p.pos, true
	case "run":
		p := parseArgs(w[2:], "e", "env", "i", "include", "x", "exclude")
		if len(p.pos) == 0 {
			return nil, nil, false
		}
		script := p.pos[0]
		if script == "test" || strings.HasPrefix(script, "test:") || strings.HasSuffix(script, ":test") {
			return w[3:], nil, true
		}
	}
	return nil, nil, false
}

// hatchInner reads `hatch run [-e env] [env:]pytest ...`: the words of a test runner it runs, nil when it runs another thing.
func hatchInner(w []string) []string {
	for len(w) > 0 && strings.HasPrefix(w[0], "-") {
		if w[0] == "-e" || w[0] == "--env" || w[0] == "-i" || w[0] == "--include" || w[0] == "-x" || w[0] == "--exclude" {
			w = w[1:]
		}
		if len(w) > 0 {
			w = w[1:]
		}
	}
	if len(w) == 0 {
		return nil
	}
	first := w[0]
	if i := strings.Index(first, ":"); i > 0 && !strings.Contains(first, "/") {
		first = first[i+1:]
	}
	switch baseName(first) {
	case "pytest", "py.test", "jest", "vitest":
		return append([]string{first}, w[1:]...)
	}
	return nil
}

func justRun(w []string) ([]string, []string, bool) {
	p := parseArgs(w[1:], "f", "justfile", "d", "working-directory", "shell", "shell-arg", "chooser", "color", "dump-format", "unstable")
	if p.has("l", "list", "n", "dry-run", "summary", "s", "show", "evaluate", "choose", "h", "help", "V", "version", "fmt", "init", "dump", "variables", "completions", "groups") {
		return nil, nil, false
	}
	for _, r := range p.pos {
		if r == "test" || strings.HasPrefix(r, "test:") {
			return w[1:], nil, true
		}
	}
	return nil, nil, false
}

func mixRun(w []string) ([]string, []string, bool) {
	if len(w) < 2 || w[1] != "test" {
		return nil, nil, false
	}
	p := parseArgs(w[2:], "only", "exclude", "include", "seed", "max-failures", "formatter", "timeout", "partitions", "max-cases", "slowest", "color", "raise", "repeat-until-failure")
	if p.has("help", "h") {
		return nil, nil, false
	}
	sel := append(append([]string(nil), p.pos...), p.sel("only", "exclude", "include")...)
	for _, f := range []string{"stale", "failed"} {
		if p.has(f) {
			sel = append(sel, "--"+f)
		}
	}
	return w[2:], sel, true
}

func swiftRun(w []string) ([]string, []string, bool) {
	if len(w) < 2 || w[1] != "test" {
		return nil, nil, false
	}
	p := parseArgs(w[2:], "filter", "skip", "specifier", "build-path", "c", "configuration", "package-path", "scratch-path", "num-workers", "xunit-output", "sanitize", "jobs", "j")
	if p.has("list-tests", "l", "help", "h", "show-codecov-path", "version") {
		return nil, nil, false
	}
	return w[2:], nil, true
}

func flutterRun(w []string) ([]string, []string, bool) {
	if len(w) < 2 || w[1] != "test" {
		return nil, nil, false
	}
	p := parseArgs(w[2:], "name", "n", "plain-name", "N", "tags", "t", "exclude-tags", "x", "concurrency", "j", "reporter", "r", "timeout", "coverage-path",
		"platform", "device-id", "d", "flavor", "dart-define", "test-randomize-ordering-seed", "shard-index", "total-shards", "file-reporter", "coverage-package", "run-skipped")
	if p.has("help", "h") {
		return nil, nil, false
	}
	return w[2:], append(append([]string(nil), p.pos...), p.sel("name", "n", "plain-name", "N", "tags", "t", "exclude-tags", "x")...), true
}

func phpRun(w []string) ([]string, []string, bool) {
	if len(w) < 3 || w[1] != "artisan" || w[2] != "test" {
		return nil, nil, false
	}
	p := parseArgs(w[3:], "filter", "group", "testsuite", "exclude-group", "exclude-filter", "processes", "env", "profile", "log-junit", "coverage-html", "min")
	if p.has("help", "h", "list-groups", "list-tests", "list-suites", "version") {
		return nil, nil, false
	}
	return w[3:], append(append([]string(nil), p.pos...), p.sel("group", "testsuite", "exclude-group", "exclude-filter")...), true
}

func composerRun(w []string) ([]string, []string, bool) {
	rest := w[1:]
	if len(rest) > 0 && (rest[0] == "run" || rest[0] == "run-script") {
		rest = rest[1:]
	}
	if len(rest) == 0 || !isTestScript(rest[0]) {
		return nil, nil, false
	}
	return rest[1:], nil, true
}

func rakeRun(w []string) ([]string, []string, bool) {
	p := parseArgs(w[1:], "f", "rakefile", "R", "rakelib", "j", "jobs", "I", "libdir", "r", "require")
	if p.has("T", "tasks", "P", "prereqs", "n", "dry-run", "h", "help", "V", "version", "D", "describe", "W", "where") {
		return nil, nil, false
	}
	found := false
	var sel []string
	for _, t := range p.pos {
		switch {
		case strings.Contains(t, "="): // TEST=file, TESTOPTS=...
			sel = append(sel, t)
		case t == "test" || t == "spec":
			found = true
		case strings.HasPrefix(t, "test:") || strings.HasPrefix(t, "spec:"):
			found = true
			sel = append(sel, t)
		}
	}
	if !found {
		return nil, nil, false
	}
	return w[1:], sel, true
}

func railsRun(w []string) ([]string, []string, bool) {
	if len(w) < 2 || w[1] != "test" {
		return nil, nil, false
	}
	p := parseArgs(w[2:], "n", "name", "e", "environment", "s", "seed", "b", "backtrace")
	if p.has("help", "h") {
		return nil, nil, false
	}
	return w[2:], append(append([]string(nil), p.pos...), p.sel("n", "name")...), true
}

// bazelFilters: the bazel flags that select which tests run.
var bazelFilters = []string{"test_filter", "test_tag_filters", "test_size_filters", "test_timeout_filters", "test_lang_filters"}

func bazelRun(w []string) ([]string, []string, bool) {
	i := 1
	for i < len(w) && strings.HasPrefix(w[i], "-") { // startup options
		i++
	}
	if i >= len(w) || w[i] != "test" {
		return nil, nil, false
	}
	rest := w[i+1:]
	if hasAny(rest, "--help", "-h", "--nobuild") {
		return nil, nil, false
	}
	var sel []string
	for _, a := range rest {
		name, val, hasVal := strings.Cut(a, "=")
		name = strings.TrimLeft(name, "-")
		switch {
		case strings.HasPrefix(a, "-") && !strings.HasPrefix(a, "-//"):
			for _, f := range bazelFilters {
				if name == f && hasVal {
					sel = append(sel, "--"+f+"="+val)
				}
			}
		case a == "//...":
		default:
			sel = append(sel, a) // a target or a package
		}
	}
	return rest, sel, true
}

func sbtRun(w []string) ([]string, []string, bool) {
	found := false
	var sel []string
	for _, a := range w[1:] {
		if strings.HasPrefix(a, "-") {
			continue // an option of the launcher
		}
		cmd := ""
		if f := strings.Fields(a); len(f) > 0 {
			cmd = f[0]
		}
		switch {
		case cmd == "test":
			found = true
		case cmd == "testOnly" || cmd == "testQuick" || cmd == "it:test" || strings.HasSuffix(cmd, "/test") || strings.HasSuffix(cmd, "/testOnly"):
			found = true
			sel = append(sel, a)
		}
	}
	if !found {
		return nil, nil, false
	}
	return w[1:], sel, true
}
