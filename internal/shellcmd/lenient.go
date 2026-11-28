// SPDX-License-Identifier: Apache-2.0

package shellcmd

import "strings"

// The lenient reading is for the verdict's test runs. It treats as plain what the strict reading (the witness) does not:
// a leading VAR=value whose name is no flags, options, filter or path setting, `env VAR=value cmd` with only such
// assignments, and a timeout whose call succeeded (exit 0 shows the command ran to its own exit). The strict reading is
// unchanged.

// flagishSubstrings: a variable whose name holds one of these may change which tests run or how (GOFLAGS, RUSTFLAGS,
// PYTEST_ADDOPTS, NODE_OPTIONS, a *_FILTER, *_PATTERN, *_ARGS, PYTHONPATH ...).
var flagishSubstrings = []string{"FLAGS", "OPTS", "OPTION", "ARGS", "ARGUMENT", "FILTER", "PATTERN", "FOCUS", "ONLY", "SKIP", "GREP", "TAGS", "SELECT", "PLUGIN", "PATH", "EXPERIMENT", "MARKERS"}

// flagishExact: names that select what runs.
var flagishExact = map[string]bool{"TESTS": true, "TEST": true, "RUN": true, "PKG": true, "PACKAGE": true, "PACKAGES": true, "T": true, "K": true}

// flagishVar says whether a variable's name looks like a setting that can change what a test run does.
func flagishVar(name string) bool {
	u := strings.ToUpper(name)
	if flagishExact[u] {
		return true
	}
	for _, s := range flagishSubstrings {
		if strings.Contains(u, s) {
			return true
		}
	}
	return false
}

// lenientWrapper reads a wrapper the lenient reading may treat as transparent. d is the command read through the
// wrapper (a copy of c, with the inner words), inner the words it runs. It reports whether it handled the wrapper.
func lenientWrapper(d *Cmd, c Cmd, name string, inner []string) bool {
	switch name {
	case "timeout":
		// exit 0 from timeout is the command's own exit 0: it ran to completion
		d.Doubt = append([]string(nil), c.Doubt...)
		d.OKDoubt = append(append([]string(nil), c.OKDoubt...), unproven("it runs behind timeout, which may stop it or not run it as cited"))
		d.ExitIsCall = c.ExitIsCall
		return true
	case "env":
		consumed := c.Words[1 : len(c.Words)-len(inner)]
		var settings []string
		for _, w := range consumed {
			if !reAssign.MatchString(w) {
				return false // env -i, -u, -S, -C: it changes the environment the command sees
			}
			n := w[:strings.Index(w, "=")]
			switch {
			case benignVars[n] || strings.HasPrefix(n, "LC_"):
			case pathVars[n]:
				return false
			case flagishVar(n):
				settings = append(settings, n)
			}
		}
		d.Doubt = append([]string(nil), c.Doubt...)
		d.Settings = append(append([]string(nil), c.Settings...), settings...)
		d.ExitIsCall = c.ExitIsCall
		return true
	}
	return false
}

// ParseLenient is Parse with the lenient reading.
func ParseLenient(line string) []Cmd { return parse(line, true) }

// FindFuncLenient is FindFunc with the lenient reading.
func FindFuncLenient(line string, f func(words []string) (notes []string, ok bool)) []Hit {
	return findFunc(line, f, true)
}
