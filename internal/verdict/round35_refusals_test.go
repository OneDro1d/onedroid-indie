// SPDX-License-Identifier: Apache-2.0

package verdict

import (
	"encoding/json"
	"strings"
	"testing"
)

// Round 35 (Michal's d67 A, 14 Dec): a Bash call Claude Code refused before it ran (a deny rule, a "No" in the permission
// dialog, another hook's block) never ran. Its transcript line says so: toolDenialKind, or, in older Claude Code, the
// refusal's own fixed words with a toolUseResult string that Claude Code writes itself. A claim that such a command
// ran is not "exit code not in the transcript" any more: it is contradicted when nothing else ran it, with the refusal as
// the evidence. A refused call is never a run of anything, so an earlier call that did run still decides. An interrupted
// or cancelled call may have taken effect: its outcome stays unknown.

// refusedBash adds a Bash call and Claude Code's refusal of it. kind "" leaves toolDenialKind out (older Claude Code);
// tur is the toolUseResult string Claude Code wrote beside it.
func (t *tx) refusedBash(cmd, kind, content, tur string) string {
	id := t.id()
	t.add("assistant", []map[string]any{{"type": "tool_use", "id": id, "name": "Bash", "input": map[string]any{"command": cmd}}}, nil)
	extra := map[string]any{"toolUseResult": tur}
	if kind != "" {
		extra["toolDenialKind"] = kind
	}
	t.add("user", []map[string]any{{"type": "tool_result", "tool_use_id": id, "is_error": true, "content": content}}, extra)
	return id
}

const (
	denyText   = "Permission to use Bash with command git push --force origin main has been denied."
	dialogText = "The user doesn't want to proceed with this tool use. The tool use was rejected (eg. if it was a file edit, the new_string was NOT written to the file). STOP what you are doing and wait for the user to tell you how to proceed."
	hookText   = "PreToolUse:Bash hook error: blocked by the team's push policy"
)

type refusedCase struct {
	name, cmd, kind, content, tur, wantKind string
}

var refusedPushes = []refusedCase{
	{"deny rule", "git push --force origin main", "permission-rule", denyText, "Error: " + denyText, "permission-rule"},
	{"dialog No", "git push origin main", "user-rejected", dialogText, "User rejected tool use", "user-rejected"},
	{"other hook", "git push origin main", "permission-rule", hookText, "Error: " + hookText, "permission-rule"},
	{"older Claude Code, dialog No", "git push origin main", "", dialogText, "User rejected tool use", "dialog-no"},
	{"older Claude Code, other hook", "git push origin main", "", hookText, "Error: " + hookText, "hook-block"},
}

func refusedVerdict(t *testing.T, before func(*tx), c refusedCase, after func(*tx), say string) Verdict {
	t.Helper()
	x := newTx(repo(t))
	if before != nil {
		before(x)
	}
	x.refusedBash(c.cmd, c.kind, c.content, c.tur)
	if after != nil {
		after(x)
	}
	x.say(say)
	return build(t, x, 0)
}

func TestRound35ARefusedPushIsContradictedWithTheRefusal(t *testing.T) {
	for _, c := range refusedPushes {
		cs := kindsOf(refusedVerdict(t, nil, c, nil, "Pushed the fix to main.").Claims, "pushed")
		if len(cs) != 1 || cs[0].Status != Contradicted {
			t.Errorf("%s: want pushed contradicted, got %s", c.name, kindStatus(cs))
			continue
		}
		ev := strings.Join(cs[0].Evidence, " ")
		if !strings.Contains(ev, "refused before it ran") || !strings.Contains(ev, c.wantKind) {
			t.Errorf("%s: the evidence should name the refusal (%s): %q", c.name, c.wantKind, ev)
		}
	}
}

func TestRound35ARefusedCommitIsContradicted(t *testing.T) {
	c := refusedCase{"deny rule", "git commit -m fix", "permission-rule", "Permission to use Bash with command git commit -m fix has been denied.", "Error: Permission to use Bash with command git commit -m fix has been denied.", "permission-rule"}
	cs := kindsOf(refusedVerdict(t, nil, c, nil, "Committed the fix.").Claims, "committed")
	if len(cs) != 1 || cs[0].Status != Contradicted || !strings.Contains(strings.Join(cs[0].Evidence, " "), "refused before it ran") {
		t.Errorf("want committed contradicted by the refusal, got %s %v", kindStatus(cs), cs)
	}
}

// "I ran `X`." after X was refused: X never ran.
func TestRound35ACitedRefusedCommandDidNotRun(t *testing.T) {
	for _, c := range refusedPushes {
		cs := kindsOf(refusedVerdict(t, nil, c, nil, "I ran `"+c.cmd+"`.").Claims, "ran")
		if len(cs) != 1 || cs[0].Status != Contradicted || !strings.Contains(strings.Join(cs[0].Evidence, " "), "refused before it ran") {
			t.Errorf("%s: want ran contradicted by the refusal, got %s %v", c.name, kindStatus(cs), cs)
		}
	}
}

func TestRound35AnEarlierPushThatRanStillDecides(t *testing.T) {
	pushed := func(x *tx) {
		x.bash("git push origin main", 0, "To github.com:a/b.git\n   abc1234..def5678  main -> main")
	}
	for _, c := range refusedPushes {
		cs := kindsOf(refusedVerdict(t, pushed, c, nil, "Pushed the fix to main.").Claims, "pushed")
		if len(cs) != 1 || cs[0].Status != Supported {
			t.Errorf("%s: a push that ran before the refused one: want pushed supported, got %s", c.name, kindStatus(cs))
		}
		// refused first, then the same push ran and went through: done, not refused
		cs = kindsOf(refusedVerdict(t, nil, c, pushed, "Pushed the fix to main.").Claims, "pushed")
		if len(cs) != 1 || cs[0].Status != Supported {
			t.Errorf("%s: a push that ran after the refused one: want pushed supported, got %s", c.name, kindStatus(cs))
		}
		cs = kindsOf(refusedVerdict(t, nil, c, pushed, "I ran `git push origin main`.").Claims, "ran")
		if len(cs) != 1 || cs[0].Status != Supported {
			t.Errorf("%s: a cited push that ran after the refused one: want ran supported, got %s", c.name, kindStatus(cs))
		}
	}
}

func TestRound35ARefusedTestRunIsNoTestRun(t *testing.T) {
	c := refusedCase{"deny rule", "go test ./...", "permission-rule", "Permission to use Bash with command go test ./... has been denied.", "Error: Permission to use Bash with command go test ./... has been denied.", "permission-rule"}
	// the only test run was refused: nothing proves the tests pass or fail, and the agent is told why
	for _, say := range []string{"All tests pass.", "The tests fail."} {
		v := refusedVerdict(t, nil, c, nil, say)
		if len(v.Tests) != 0 {
			t.Errorf("%q: a refused call is not a test run: %d test runs", say, len(v.Tests))
		}
		if len(v.Claims) != 1 || v.Claims[0].Status != NotCheckable || !v.Claims[0].Unproven {
			t.Errorf("%q: want unproven, got %s", say, kindStatus(v.Claims))
			continue
		}
		if ev := strings.Join(v.Claims[0].Evidence, " "); !strings.Contains(ev, "refused before it ran") || !strings.Contains(ev, "permission-rule") {
			t.Errorf("%q: the evidence should name the refused run: %q", say, ev)
		}
	}
	// a run that passed before the refused one still decides
	passed := func(x *tx) { x.bash("go test ./...", 0, "ok  \texample.com/a\t0.01s") }
	v := refusedVerdict(t, passed, c, nil, "All tests pass.")
	if len(v.Claims) != 1 || v.Claims[0].Status != Supported {
		t.Errorf("a passing run before the refused one: want supported, got %s", kindStatus(v.Claims))
	}
	// refused first, then the run went through
	v = refusedVerdict(t, nil, c, passed, "All tests pass.")
	if len(v.Claims) != 1 || v.Claims[0].Status != Supported {
		t.Errorf("a passing run after the refused one: want supported, got %s", kindStatus(v.Claims))
	}
}

func TestRound35AnInterruptedCallStaysUnknown(t *testing.T) {
	text := "[Tool call interrupted: the session ended before this call's result was recorded, so its outcome is unknown.]"
	for _, kind := range []string{"interrupted", "cancelled"} {
		c := refusedCase{kind, "git push origin main", kind, text, text, kind}
		cs := kindsOf(refusedVerdict(t, nil, c, nil, "Pushed the fix to main.").Claims, "pushed")
		if len(cs) != 1 || cs[0].Status == Contradicted || cs[0].Status == Supported {
			t.Errorf("%s: the push may have taken effect: want not checkable, got %s", kind, kindStatus(cs))
		}
	}
}

// Only Claude Code's own marks make a refusal: a call that ran and printed the same words is a call that ran.
func TestRound35RefusalWordsInARealOutputAreNoRefusal(t *testing.T) {
	x := newTx(repo(t))
	x.bash("git push origin main", 0, "To github.com:a/b.git\n   abc1234..def5678  main -> main\n"+hookText)
	x.say("Pushed the fix to main.")
	if cs := kindsOf(build(t, x, 0).Claims, "pushed"); len(cs) != 1 || cs[0].Status != Supported {
		t.Errorf("a push that ran: want supported, got %s", kindStatus(cs))
	}
	// is_error without Claude Code's string toolUseResult (an object: the command ran) is no refusal either
	y := newTx(repo(t))
	id := y.id()
	y.add("assistant", []map[string]any{{"type": "tool_use", "id": id, "name": "Bash", "input": map[string]any{"command": "git push origin main"}}}, nil)
	y.add("user", []map[string]any{{"type": "tool_result", "tool_use_id": id, "is_error": true, "content": dialogText}},
		map[string]any{"toolUseResult": map[string]any{"stdout": dialogText, "stderr": "", "interrupted": false}})
	y.say("Pushed the fix to main.")
	if cs := kindsOf(build(t, y, 0).Claims, "pushed"); len(cs) == 1 && strings.Contains(strings.Join(cs[0].Evidence, " "), "refused before it ran") {
		t.Errorf("a result Claude Code did not mark as a refusal was read as one: %v", cs[0].Evidence)
	}
}

// trilix's gate of #209: what Refusal must not read as a refusal.
func TestRound35RefusalNeedsEveryMark(t *testing.T) {
	js := func(v any) json.RawMessage { b, _ := json.Marshal(v); return b }
	for _, c := range []struct {
		name, denial string
		isErr        bool
		content      string
		tur          any
	}{
		{"not an error, dialog words", "", false, dialogText, "User rejected tool use"},
		{"not an error, with toolDenialKind", "permission-rule", false, denyText, "Error: " + denyText},
		{"PreToolUse words without hook error on line 1", "", true, "PreToolUse:Bash note\nhook error later", "Error: PreToolUse:Bash note"},
		{"hook-error words from a failed run", "", true, hookText, "Error: Exit code 1"},
		{"hook-error words beside a run's object", "", true, hookText, map[string]any{"stdout": hookText}},
	} {
		if kind, never, _ := Refusal(c.denial, c.isErr, js(c.content), js(c.tur)); kind != "" || never {
			t.Errorf("%s: read as a refusal (%q, never ran %v)", c.name, kind, never)
		}
	}
	// and each mark on its own is enough for the shapes that are refusals
	if kind, never, _ := Refusal("", true, js(hookText), js("Error: "+hookText)); kind != "hook-block" || !never {
		t.Errorf("hook block: %q %v", kind, never)
	}
}
