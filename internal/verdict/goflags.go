// SPDX-License-Identifier: Apache-2.0

package verdict

import (
	"fmt"
	"strings"

	"github.com/OneDro1d/onedroid-indie/internal/shellcmd"
)

// `go env -w GOFLAGS=-run=TestOne` stays set for every later go command, and `go test ./...` then says "ok" for the tests
// it was let run. So a pass after such a setting is unproven, until the setting is taken back. Not seen: a setting from
// before the session, one written into go's own env file, and a program put in go's place.

// goSelects are go's flags that choose which tests run, or whether they run at all.
var goSelects = map[string]bool{"run": true, "skip": true, "short": true, "list": true, "exec": true, "toolexec": true,
	"c": true, "n": true, "overlay": true}

// markGoFlags notes on each run of go's tests the setting of GOFLAGS it ran under.
func markGoFlags(v *Verdict) {
	set := "" // the setting in force after the commands so far
	next := 0
	for i := range v.Tests {
		t := &v.Tests[i]
		under := set
		for ; next < len(v.Commands); next++ {
			c := v.Commands[next]
			var seen string
			set, seen = goFlagsAfter(c, set)
			if c.ToolUseID == t.ToolUseID {
				under = seen
				next++
				break
			}
			under = set
		}
		if under != "" && runsGoTests(*t) {
			t.TestNarrowed = under
		}
	}
}

// goFlagsAfter reads one call: the setting in force after it, and the one a test run in the same call may have had.
func goFlagsAfter(c Command, set string) (after, within string) {
	after, within = set, set
	if c.neverRan() {
		return after, within
	}
	for _, cmd := range shellcmd.ParseLenient(c.line()) {
		if cmd.Never != "" {
			continue
		}
		value, ok := goFlagsSet(cmd.Words)
		switch {
		case !ok:
		case selectsTests(value):
			after = fmt.Sprintf("`go env -w GOFLAGS=%s` (%s) was set before that run, so go may have left tests out. `go env -u GOFLAGS` takes it back", value, c.ToolUseID)
			within = after
		case c.OK() && len(cmd.Unproven(true)) == 0:
			after = ""
		}
	}
	return after, within
}

// goFlagsSet is the value `go env -w` or `go env -u` leaves GOFLAGS with; false when the command does neither.
func goFlagsSet(words []string) (string, bool) {
	if len(words) == 0 || baseName(words[0]) != "go" {
		return "", false
	}
	env, write, unset := false, false, false
	value, found := "", false
	for i := 1; i < len(words); i++ {
		w := bare(words[i])
		switch {
		case !env && w == "-C":
			i++ // its folder
		case !env:
			if strings.HasPrefix(w, "-C") {
				continue
			}
			if env = w == "env"; !env {
				return "", false
			}
		case w == "-w" || w == "--w":
			write = true
		case w == "-u" || w == "--u":
			unset = true
		case write && strings.HasPrefix(w, "GOFLAGS="):
			value, found = strings.TrimPrefix(w, "GOFLAGS="), true
		case unset && w == "GOFLAGS":
			value, found = "", true
		}
	}
	return value, found
}

// selectsTests says whether a value of GOFLAGS holds a flag that chooses among the tests.
func selectsTests(flags string) bool {
	for _, f := range strings.Fields(flags) {
		name, _, _ := strings.Cut(strings.TrimLeft(strings.Trim(f, `'"`), "-"), "=")
		if goSelects[strings.TrimPrefix(name, "test.")] {
			return true
		}
	}
	return false
}

// runsGoTests: the run is of go's own tests, or of a script or a make target, which may run them.
func runsGoTests(t Command) bool {
	other := false
	for _, c := range shellcmd.ParseLenient(t.line()) {
		if _, ok := testRunner(c.Words); !ok {
			continue
		}
		switch baseName(c.Words[runnerAt(c.Words)]) {
		case "pytest", "jest", "vitest", "cargo", "rspec", "phpunit", "python", "python3", "mvn", "gradle", "dotnet":
			other = true
		default:
			return true
		}
	}
	return !other
}

// narrowedBefore holds a proven pass back when a setting from before the run chose among the tests.
func narrowedBefore(c Claim, run Command) Claim {
	if c.Status != Supported || c.Kind != "tests_pass" || run.TestNarrowed == "" {
		return c
	}
	return unprovenClaim(c, fmt.Sprintf(staleReason, run.ToolUseID, run.TestNarrowed))
}
