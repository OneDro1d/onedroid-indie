// SPDX-License-Identifier: Apache-2.0

package verdict

import "strings"

// Launchers: commands that run another command (a package manager's script, a container). testRunner reads through them.

// isTestScript: a package.json script that runs the tests: "test" or "test:unit", "test:e2e" ...
func isTestScript(s string) bool { return s == "test" || strings.HasPrefix(s, "test:") }

// pnpmValued: pnpm's options (before the script) that take a value.
var pnpmValued = map[string]bool{"C": true, "dir": true, "workspace-concurrency": true, "reporter": true, "test-pattern": true, "changed-files-ignore-pattern": true}

// npmValued: npm's options (before the command) that take a value: `npm --prefix web test` runs web's test script
// (-C is npm's short form of --prefix). --workspace / -w select a part of a monorepo, and are read as a selection.
var npmValued = map[string]bool{"prefix": true, "C": true, "workspace": true, "w": true, "loglevel": true, "userconfig": true,
	"globalconfig": true, "cache": true, "registry": true, "script-shell": true, "node-options": true}

// yarnValued: yarn's options (before the script) that take a value: `yarn --cwd web test` runs web's test script.
var yarnValued = map[string]bool{"cwd": true, "modules-folder": true, "cache-folder": true, "mutex": true, "network-timeout": true}

// scriptTestArgs reads the words after npm, yarn or pnpm: the arguments that follow the test script, when the command
// runs one (`test`, `run test:unit`, `run-script test`, yarn's and pnpm's `test:unit`), and what the launcher selected:
// pnpm's --filter and yarn's workspace name a part of a monorepo (pnpm -r runs them all).
func scriptTestArgs(prog string, rest []string) (args, sel []string, ok bool) {
	rest, sel = launcherOptions(prog, rest)
	if len(rest) == 0 {
		return nil, nil, false
	}
	switch {
	case rest[0] == "test" || (prog == "npm" && (rest[0] == "t" || rest[0] == "tst")):
		return rest[1:], sel, true
	case prog != "npm" && isTestScript(rest[0]):
		return rest[1:], sel, true
	case (rest[0] == "run" || rest[0] == "run-script") && len(rest) >= 2 && isTestScript(rest[1]):
		return rest[2:], sel, true
	}
	return nil, nil, false
}

// launchedTestRunner reads `pnpm vitest run`, `pnpm exec jest`, `yarn jest`, `npm exec jest`, `npm exec -- vitest run`: the
// launcher runs a test runner binary. It returns the words of the runner and what the launcher selected (a pnpm --filter,
// a yarn workspace).
func launchedTestRunner(prog string, rest []string) (inner, sel []string, ok bool) {
	rest, sel = launcherOptions(prog, rest)
	if len(rest) == 0 {
		return nil, nil, false
	}
	switch {
	case rest[0] == "exec" || rest[0] == "x" && prog == "npm":
		rest = rest[1:]
		if len(rest) > 0 && rest[0] == "--" {
			rest = rest[1:]
		}
	case (rest[0] == "run" || rest[0] == "run-script") && prog != "npm":
		rest = rest[1:]
	case prog == "npm":
		return nil, nil, false
	}
	if len(rest) == 0 {
		return nil, nil, false
	}
	switch baseName(rest[0]) {
	case "jest", "vitest", "mocha", "pytest", "py.test":
		return rest, sel, true
	}
	return nil, nil, false
}

// launcherOptions takes pnpm's, npm's and yarn's options (and yarn's workspace words) off the front of the words after the
// launcher, and returns what they select.
func launcherOptions(prog string, rest []string) (out, sel []string) {
	if prog == "npm" || prog == "yarn" {
		valued := npmValued
		if prog == "yarn" {
			valued = yarnValued
		}
		i := 0
		for i < len(rest) && strings.HasPrefix(rest[i], "-") && rest[i] != "--" {
			name, val, hasVal := strings.Cut(rest[i], "=")
			name = strings.TrimLeft(name, "-")
			switch name {
			case "help", "h", "usage", "?", "version", "v":
				return nil, nil // `npm --help test` prints help: nothing runs
			}
			if valued[name] && !hasVal && i+1 < len(rest) {
				i++
				val = rest[i]
			}
			if prog == "npm" && (name == "workspace" || name == "w") {
				sel = append(sel, "--workspace "+val)
			}
			i++
		}
		rest = rest[min(i, len(rest)):]
	}
	if prog == "pnpm" {
		i := 0
		for i < len(rest) && strings.HasPrefix(rest[i], "-") && rest[i] != "--" {
			name, val, hasVal := strings.Cut(rest[i], "=")
			name = strings.TrimLeft(name, "-")
			switch {
			case name == "filter" || name == "F":
				if !hasVal && i+1 < len(rest) {
					i++
					val = rest[i]
				}
				sel = append(sel, "--filter "+val)
			case pnpmValued[name] && !hasVal:
				i++
			}
			i++
		}
		rest = rest[min(i, len(rest)):]
	}
	if prog == "yarn" && len(rest) >= 3 && rest[0] == "workspace" {
		sel = append(sel, "workspace "+rest[1])
		rest = rest[2:]
	}
	return rest, sel
}

// containerValued: the flags of `docker run`, `docker exec` and `docker compose run|exec` that take a value.
var containerValued = map[string]bool{"-e": true, "--env": true, "-w": true, "--workdir": true, "-u": true, "--user": true, "-v": true,
	"--volume": true, "-p": true, "--publish": true, "--name": true, "--network": true, "--env-file": true, "-l": true, "--label": true,
	"-h": true, "--hostname": true, "--add-host": true, "--cap-add": true, "--cap-drop": true, "--platform": true, "--mount": true,
	"-m": true, "--memory": true, "--cpus": true, "--detach-keys": true, "--pull": true}

// composeValued: the flags of `docker compose` itself (before its subcommand) that take a value.
var composeValued = map[string]bool{"-f": true, "--file": true, "-p": true, "--project-name": true, "--profile": true, "--env-file": true,
	"--project-directory": true, "--ansi": true, "--parallel": true}

// containerCommand reads `docker run|exec ... <container|image> CMD`, `docker compose [flags] run|exec ... <service> CMD`,
// docker-compose likewise, and podman: it returns CMD. A command that changes what runs (--entrypoint) is not read.
func containerCommand(prog string, args []string) ([]string, bool) {
	i := 0
	if prog == "docker" || prog == "podman" {
		if i < len(args) && args[i] == "compose" {
			i++
		}
	}
	skipFlags := func(valued map[string]bool) bool {
		for i < len(args) && strings.HasPrefix(args[i], "-") && args[i] != "--" {
			name, _, hasVal := strings.Cut(args[i], "=")
			if name == "--entrypoint" {
				return false
			}
			if valued[name] && !hasVal {
				i++
			}
			i++
		}
		return true
	}
	if i > 0 || prog == "docker-compose" || prog == "podman-compose" {
		if !skipFlags(composeValued) { // flags of compose itself
			return nil, false
		}
	}
	if i >= len(args) || (args[i] != "run" && args[i] != "exec") {
		return nil, false
	}
	i++
	if !skipFlags(containerValued) {
		return nil, false
	}
	if i < len(args) && args[i] == "--" {
		i++
	}
	i++ // the container, service or image
	if i >= len(args) {
		return nil, false
	}
	return args[i:], true
}
