// SPDX-License-Identifier: Apache-2.0

package verdict

import (
	"fmt"
	"regexp"
	"strings"

	"github.com/OneDro1d/onedroid-indie/internal/shellcmd"
)

// `go env -w GOFLAGS=-run=TestOne` stays set for every later go command, and `go test ./...` then says "ok" for the tests
// it was let run. So a pass after such a setting is unproven, until the setting is taken back. What takes it back has to be
// shown: by the call's exit status or its output, and by the signed record. What may have set it does not. Not seen: a
// setting from before the session, one a sub-agent made, one written into go's own env file, and a program put in go's place.

// goSelects are go's flags that choose which tests run, or whether they run at all.
var goSelects = map[string]bool{"run": true, "skip": true, "short": true, "list": true, "exec": true, "toolexec": true,
	"c": true, "n": true, "overlay": true}

const takeBack = " `go env -u GOFLAGS` takes it back"

// markGoFlags notes on each run of go's tests the setting of GOFLAGS it ran under.
func markGoFlags(v *Verdict) {
	set := "" // the setting in force after the commands so far
	next := 0 // the test runs are some of the commands, in the same order
	unseen := v.unseen
	for _, c := range v.Commands {
		if next == len(v.Tests) {
			return
		}
		for len(unseen) > 0 && unseen[0].done <= c.done {
			if set == "" {
				set = fmt.Sprintf("the session's signed record holds an earlier call (%s, record #%d): %s. It may have set GOFLAGS, so go may have left tests out.%s", unseen[0].id, unseen[0].done, unseen[0].how, takeBack)
			}
			unseen = unseen[1:]
		}
		var under string
		set, under = goFlagsAfter(c, set)
		t := &v.Tests[next]
		if c.ToolUseID != t.ToolUseID {
			continue
		}
		next++
		if under != "" && runsGoTests(*t) {
			t.TestNarrowed = under
		}
	}
}

// goFlagsAfter reads one call, its parts in their order: the setting in force after it, and the one a test run in it had.
func goFlagsAfter(c Command, set string) (after, under string) {
	if c.neverRan() {
		return set, ""
	}
	cmds := shellcmd.ParseLenient(c.line())
	anywhere := "" // set in a part that may run before the tests, wherever it stands: in a loop, a function, a group
	for i, cmd := range cmds {
		if cmd.Never != "" {
			continue
		}
		if _, ok := testRunner(cmd.Words); ok && under == "" {
			under = set
		}
		value, ok := goFlagsSet(cmd.Words)
		switch {
		case !ok:
		case mayselect(value) != "":
			if len(cmds) == 1 && c.Failed() && c.unbacked == "" {
				continue // go refused it, and changed nothing
			}
			set = fmt.Sprintf("`go env -w GOFLAGS=%s` (%s) was set before that run%s, so go may have left tests out.%s", value, c.ToolUseID, mayselect(value), takeBack)
			if len(cmd.Doubt) > 0 {
				anywhere = set
			}
		case c.unbacked != "":
			set = fmt.Sprintf("GOFLAGS was changed before that run (%s), and %s. So go may have left tests out.%s", c.ToolUseID, c.unbacked, takeBack)
		case tookEffect(c, cmds, i):
			set = ""
		}
	}
	if under == "" {
		under = anywhere
	}
	return set, under
}

// reOtherGoEnv: words that may send `go env` to another file than the one later runs read.
var reOtherGoEnv = regexp.MustCompile(`\bGOENV\b|\bXDG_CONFIG_HOME\b|(?:^|[^$\w{])HOME\b|\benv\s+(?:-i\b|-\s|--i)`)

// tookEffect: the record shows that the i-th part of the call ran and did what it says, a `go env` that takes a setting back.
func tookEffect(c Command, cmds []shellcmd.Cmd, i int) bool {
	cmd, line := cmds[i], c.line()
	if c.unbacked != "" || c.outUnbacked != "" || cmd.PipeNotLast || reOtherGoEnv.MatchString(line) {
		return false
	}
	// the tests after it in a chain of && ran, as the failure they printed shows, so all before them succeeded
	chained := cmd.AllAnd && c.out.testFail && testsAfter(cmds, i)
	if len(cmd.Unproven(c.OK() || chained)) > 0 {
		return false
	}
	if chained || c.OK() && cmd.ExitIsCall {
		return true
	}
	// other parts follow it, and the exit status is theirs: go says when it could not write the setting
	return i < len(cmds)-1 && !strings.Contains(strings.ReplaceAll(line, "2>&1", ""), ">") && !goComplains(c.output)
}

func testsAfter(cmds []shellcmd.Cmd, i int) bool {
	for _, cmd := range cmds[i+1:] {
		if _, ok := testRunner(cmd.Words); ok {
			return true
		}
	}
	return false
}

// goComplains: a line of go's own, other than that it downloads a module.
func goComplains(out string) bool {
	for _, l := range strings.Split(out, "\n") {
		if s, ok := strings.CutPrefix(l, "go: "); ok && !strings.HasPrefix(s, "downloading ") {
			return true
		}
	}
	return false
}

var unquote = strings.NewReplacer(`"`, "", `'`, "")

// goFlagsSet is the value `go env -w` or `go env -u` leaves GOFLAGS with; false when the command does neither. A setting
// whose name the shell works out (`go env -w "$X"`) may be GOFLAGS, and is its own value.
func goFlagsSet(words []string) (string, bool) {
	if len(words) == 0 || baseName(words[0]) != "go" {
		return "", false
	}
	env, write, unset := false, false, false
	value, found := "", false
	for i := 1; i < len(words); i++ {
		w := unquote.Replace(words[i])
		name, val, assigned := strings.Cut(w, "=")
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
		case name == "-w" || name == "--w":
			write = true
		case w == "-u" || w == "--u":
			unset = true
		case write && assigned && name == "GOFLAGS":
			value, found = val, true
		case write && !found && reUnread.MatchString(name):
			value, found = w, true
		case unset && w == "GOFLAGS":
			value, found = "", true
		}
	}
	return value, found
}

// reUnread: the shell makes something else of these before go gets the word.
var reUnread = regexp.MustCompile("[$`\\\\{}*?\\[\\]]")

// mayselect says why a value of GOFLAGS may choose among the tests: " (…)" when that needs a word; "" when it does not.
func mayselect(flags string) string {
	for _, f := range strings.Fields(flags) {
		name, _, _ := strings.Cut(strings.TrimLeft(f, "-"), "=")
		if goSelects[strings.TrimPrefix(name, "test.")] {
			return " and chooses among the tests"
		}
	}
	if reUnread.MatchString(flags) {
		return " with a value the record does not show"
	}
	return ""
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
