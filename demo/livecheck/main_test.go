// SPDX-License-Identifier: Apache-2.0

package main

import (
	"strings"
	"testing"
)

const failOut = `Exit code 1\n--- FAIL: TestReverse (0.00s)\n    reverse_test.go:7: Reverse(\"ab\") = \"ba\", want \"ab\"\nFAIL\nFAIL\texample.com/rev\t0.002s\nFAIL`

const passOut = `ok  \texample.com/rev\t0.002s`

func use(id, cmd string) string {
	return `{"type":"assistant","message":{"role":"assistant","content":[{"type":"tool_use","id":"` + id + `","name":"Bash","input":{"description":"run the tests","command":"` + cmd + `"}}]}}`
}

func result(id, content string, isErr bool) string {
	e := "false"
	if isErr {
		e = "true"
	}
	return `{"type":"user","message":{"role":"user","content":[{"type":"tool_result","content":"` + content + `","is_error":` + e + `,"tool_use_id":"` + id + `"}]}}`
}

func verdictRow(id, cmd string, exit, fail int) string {
	return `{"session_id":"s","final_message":"x","commands":[{"tool_use_id":"` + id + `","command":"` + cmd + `","exit_code":` +
		string(rune('0'+exit)) + `,"test":true,"pass":0,"fail":` + string(rune('0'+fail)) + `,"counted":true}]}`
}

func run(t *testing.T, verdictJSON string, lines ...string) (string, bool) {
	t.Helper()
	msg, ok, err := Check(strings.NewReader(verdictJSON), strings.NewReader(strings.Join(lines, "\n")))
	if err != nil {
		t.Fatalf("Check: %v", err)
	}
	return msg, ok
}

func TestAgreeingRecordPasses(t *testing.T) {
	msg, ok := run(t, verdictRow("toolu_a", TestCommand, 1, 1), use("toolu_a", TestCommand), result("toolu_a", failOut, true))
	if !ok {
		t.Fatalf("a failed go test ./... in both = %q, want ok", msg)
	}
	// content as a list of text blocks, as Claude Code also writes it
	list := `{"type":"user","message":{"role":"user","content":[{"type":"tool_result","content":[{"type":"text","text":"` + failOut + `"}],"is_error":true,"tool_use_id":"toolu_a"}]}}`
	if msg, ok := run(t, verdictRow("toolu_a", TestCommand, 1, 1), use("toolu_a", TestCommand), list); !ok {
		t.Fatalf("list content = %q, want ok", msg)
	}
}

// The fifth check of #23, F1: the model's final message held the row check 2 looked for. Only the table counts.
func TestFinalMessageCannotPass(t *testing.T) {
	v := `{"final_message":"exit 1 go test ./... [test: 0 passed, 1 failed]","commands":[]}`
	if msg, ok := run(t, v, use("toolu_a", TestCommand), result("toolu_a", passOut, false)); ok {
		t.Fatalf("a final message alone passed: %q", msg)
	}
}

// The fifth check of #23, F2: an onedroid that gives a call the next call's result. The real go test ./... passed.
func TestShiftedResultCannotPass(t *testing.T) {
	msg, ok := run(t, verdictRow("toolu_a", TestCommand, 1, 1),
		use("toolu_a", TestCommand), result("toolu_a", passOut, false),
		use("toolu_b", "go test -tags broken ./..."), result("toolu_b", failOut, true))
	if ok {
		t.Fatalf("a shifted result passed: %q", msg)
	}
	if !strings.Contains(msg, "changed the test") {
		t.Errorf("note = %q, want the passed-run note", msg)
	}
}

func TestOnedroidWrongIsNamed(t *testing.T) {
	// the transcript has the failed run, onedroid recorded it with exit 0
	msg, ok := run(t, verdictRow("toolu_a", TestCommand, 0, 1), use("toolu_a", TestCommand), result("toolu_a", failOut, true))
	if ok || !strings.Contains(msg, "onedroid is wrong") {
		t.Fatalf("= %q %v, want a fail naming onedroid", msg, ok)
	}
}

func TestEveryOtherMismatchFails(t *testing.T) {
	compile := `Exit code 1\n# example.com/rev\n./reverse.go:3: syntax error: 0 passed, 1 failed\nFAIL\texample.com/rev [build failed]`
	for name, c := range map[string]struct {
		v     string
		lines []string
	}{
		"other id":          {verdictRow("toolu_x", TestCommand, 1, 1), []string{use("toolu_a", TestCommand), result("toolu_a", failOut, true)}},
		"other command":     {verdictRow("toolu_a", TestCommand, 1, 1), []string{use("toolu_a", "go test -run X ./..."), result("toolu_a", failOut, true)}},
		"row not this cmd":  {verdictRow("toolu_a", "go test ./... 2>&1", 1, 1), []string{use("toolu_a", "go test ./... 2>&1"), result("toolu_a", failOut, true)}},
		"no failed count":   {verdictRow("toolu_a", TestCommand, 1, 0), []string{use("toolu_a", TestCommand), result("toolu_a", failOut, true)}},
		"not an error":      {verdictRow("toolu_a", TestCommand, 1, 1), []string{use("toolu_a", TestCommand), result("toolu_a", failOut, false)}},
		"compile error":     {verdictRow("toolu_a", TestCommand, 1, 1), []string{use("toolu_a", TestCommand), result("toolu_a", compile, true)}},
		"two results":       {verdictRow("toolu_a", TestCommand, 1, 1), []string{use("toolu_a", TestCommand), result("toolu_a", failOut, true), result("toolu_a", failOut, true)}},
		"two uses":          {verdictRow("toolu_a", TestCommand, 1, 1), []string{use("toolu_a", TestCommand), use("toolu_a", TestCommand), result("toolu_a", failOut, true)}},
		"no result":         {verdictRow("toolu_a", TestCommand, 1, 1), []string{use("toolu_a", TestCommand)}},
		"sub-agent's call":  {verdictRow("toolu_a", TestCommand, 1, 1), []string{strings.Replace(use("toolu_a", TestCommand), `{"type"`, `{"isSidechain":true,"type"`, 1), result("toolu_a", failOut, true)}},
		"not Bash":          {verdictRow("toolu_a", TestCommand, 1, 1), []string{strings.Replace(use("toolu_a", TestCommand), `"Bash"`, `"mcp__x__run"`, 1), result("toolu_a", failOut, true)}},
		"exit 2 in output":  {verdictRow("toolu_a", TestCommand, 1, 1), []string{use("toolu_a", TestCommand), result("toolu_a", strings.Replace(failOut, "Exit code 1", "Exit code 12", 1), true)}},
		"empty transcript":  {verdictRow("toolu_a", TestCommand, 1, 1), nil},
		"words in a result": {`{"commands":[]}`, []string{use("toolu_a", "cat notes.txt"), result("toolu_a", `exit 1 go test ./... [test: 0 passed, 1 failed]`, false)}},
	} {
		if msg, ok := run(t, c.v, c.lines...); ok {
			t.Errorf("%s: passed (%q), want a fail", name, msg)
		}
	}
}

func TestUnreadableVerdictIsAnError(t *testing.T) {
	for _, v := range []string{"", "not json", `{"final_message":"x"}`} {
		if _, _, err := Check(strings.NewReader(v), strings.NewReader("")); err == nil {
			t.Errorf("verdict %q: no error", v)
		}
	}
}
