// SPDX-License-Identifier: Apache-2.0

package cli

// midturn_test.go — a message that arrives while the agent works (a background command that ended, a message the person
// sent meanwhile) also comes as UserPromptSubmit, with the prompt_id of the turn it arrives in. A new turn has a new one,
// after a turn the person stopped too (measured with Claude Code 2.1.285 and 2.1.358).

import (
	"bytes"
	"strings"
	"testing"

	"github.com/OneDro1d/onedroid-indie/internal/recorder"
)

const (
	turnA = "aaaaaaaa-0000-4000-8000-000000000001"
	turnB = "aaaaaaaa-0000-4000-8000-000000000002"
)

func promptOf(t *testing.T, id, text string) {
	t.Helper()
	in := map[string]any{"prompt": text}
	if id != "" {
		in["prompt_id"] = id
	}
	cliHook(t, "UserPromptSubmit", in)
}

// callOf is one Bash call of the session that ran.
func callOf(t *testing.T, tp, id, cmd string) {
	t.Helper()
	in := map[string]any{"command": cmd}
	cliHook(t, "PreToolUse", map[string]any{"tool_name": "Bash", "tool_use_id": id, "tool_input": in, "transcript_path": tp})
	cliHook(t, "PostToolUse", map[string]any{"tool_name": "Bash", "tool_use_id": id, "tool_input": in,
		"tool_response": map[string]any{"stdout": "ok", "stderr": ""}})
}

// submitOf hands over one claim as the agent does: the call is recorded, then the command receives the rows.
func submitOf(t *testing.T, tp, id, row string) {
	t.Helper()
	cliHook(t, "PreToolUse", map[string]any{"tool_name": "Bash", "tool_use_id": id, "transcript_path": tp,
		"tool_input": map[string]any{"command": "onedroid claims submit <<'EOF'\n" + row + "\nEOF"}})
	var out, errb bytes.Buffer
	if code := run([]string{"claims", "submit"}, strings.NewReader(row+"\n"), &out, &errb); code != 0 {
		t.Fatalf("claims submit: %d %s %s", code, out.String(), errb.String())
	}
}

const defined = `{"id":"C-001","text":"Reverse is defined","kind":"rule","evidence":[{"file":"reverse.go","line":4}]}`

func TestAMessageInTheMiddleOfATurnKeepsItsClaims(t *testing.T) {
	for _, c := range []struct {
		name, first, then string
		kept              bool
	}{
		{"a message in the middle", turnA, turnA, true},
		{"a new turn, the last one was stopped", turnA, turnB, false},
		{"no ids: an older Claude Code", "", "", false},
		{"an id only now", "", turnA, false},
		{"no id any more", turnA, "", false},
	} {
		t.Run(c.name, func(t *testing.T) {
			dir, tp := auditSession(t, nil)
			promptOf(t, c.first, "do it")
			submitOf(t, tp, "toolu_m1", defined)
			promptOf(t, c.then, "<task-notification>")
			promptOf(t, c.then, "<task-notification>")
			a := stopWith(t, dir, tp, "It is written.")
			if got := strings.Contains(a["systemMessage"], "C-001"); got != c.kept {
				t.Fatalf("the submitted claim is in the audit: %v, want %v: %v", got, c.kept, a)
			}
		})
	}
}

// What the turn did before the message still counts, for the ask of both kinds.
func TestAMessageInTheMiddleOfATurnKeepsItsWork(t *testing.T) {
	for _, c := range []struct {
		name, cmd, then string
		on, asked       bool
	}{
		{"a change, then a message", "echo x > made.txt", turnA, true, true},
		{"a change, then a new turn", "echo x > made.txt", turnB, true, false},
		{"a pull request, then a message", "gh pr create --title t --body b", turnA, false, true},
		{"a pull request, then a new turn", "gh pr create --title t --body b", turnB, false, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			dir, tp := auditSession(t, nil)
			if c.on {
				if code, _, errs := initRun(t, "claims", "ask", "on"); code != 0 {
					t.Fatalf("claims ask on: %d %s", code, errs)
				}
			}
			promptOf(t, turnA, "do it")
			callOf(t, tp, "toolu_m2", c.cmd)
			promptOf(t, c.then, "<task-notification>")
			a := stopWith(t, dir, tp, "Here it is.")
			if got := a["decision"] == "block"; got != c.asked {
				t.Fatalf("asked for claims: %v, want %v: %v", got, c.asked, a)
			}
		})
	}
}

// "At most twice per prompt" holds when messages arrive between the send-backs; a new turn starts the count again.
func TestAMessageInTheMiddleOfATurnGivesNoMoreSendBacks(t *testing.T) {
	dir, tp := auditSession(t, nil)
	msg := block(`{"id":"C-001","text":"x","kind":"rule","evidence":[{"file":"nope.go","line":1}]}`)
	promptOf(t, turnA, "do it")
	for i, want := range []string{"check 1 of 2", "check 2 of 2", ""} {
		a := stopWith(t, dir, tp, msg)
		if (a["decision"] == "block") != (want != "") || !strings.Contains(a["reason"], want) {
			t.Fatalf("turn end %d: want %q, got %v", i+1, want, a)
		}
		promptOf(t, turnA, "<task-notification>")
	}
	promptOf(t, turnB, "again")
	if a := stopWith(t, dir, tp, msg); !strings.Contains(a["reason"], "check 1 of 2") {
		t.Fatalf("a new turn: want the first send-back, got %v", a)
	}
}

// The ask for claims counts as one send-back, also when a message arrives after it.
func TestTheAskCountsAfterAMessageInTheMiddle(t *testing.T) {
	dir, tp := auditSession(t, nil)
	if code, _, errs := initRun(t, "claims", "ask", "on"); code != 0 {
		t.Fatalf("claims ask on: %d %s", code, errs)
	}
	promptOf(t, turnA, "do it")
	callOf(t, tp, "toolu_m3", "echo x > made.txt")
	if a := stopWith(t, dir, tp, "Done."); a["decision"] != "block" {
		t.Fatalf("want the ask, got %v", a)
	}
	promptOf(t, turnA, "<task-notification>")
	msg := block(`{"id":"C-001","text":"x","kind":"rule","evidence":[{"file":"nope.go","line":1}]}`)
	if a := stopWith(t, dir, tp, msg); !strings.Contains(a["reason"], "check 2 of 2") {
		t.Fatalf("after the ask and a message: want the second and last send-back, got %v", a)
	}
}

// An id that is no plain id is left out; the prompt is still recorded.
func TestAnOddPromptIDIsLeftOut(t *testing.T) {
	auditSession(t, nil)
	for _, id := range []string{strings.Repeat("a", 300), "a\x00b", "two words", "[REDACTED]", "../x"} {
		promptOf(t, id, "odd id")
	}
	promptOf(t, turnA, "plain id")
	n := 0
	es, err := recorder.SessionEntries(store(), "aaaaaaaa-1111-2222-3333-444444444444")
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range es {
		if strings.HasPrefix(e.Summary, "prompt: odd id") {
			n++
			if e.PromptID != "" {
				t.Errorf("kept the id %q", e.PromptID)
			}
		}
		if strings.HasPrefix(e.Summary, "prompt: plain id") && e.PromptID != turnA {
			t.Errorf("the plain id is not in the record: %q", e.PromptID)
		}
	}
	if n != 5 {
		t.Errorf("%d of 5 prompts recorded", n)
	}
}
