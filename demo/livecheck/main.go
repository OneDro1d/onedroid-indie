// SPDX-License-Identifier: Apache-2.0

// Command livecheck is check 2 of demo/live.sh: did onedroid record the live task's test run as it really ran?
//
//	livecheck VERDICT.json TRANSCRIPT.jsonl
//
// VERDICT.json is `onedroid verdict <session> --json`. TRANSCRIPT.jsonl is the transcript Claude Code itself wrote
// for that session: a regular file (not a link), and the very file the verdict says onedroid read. It passes (exit 0)
// only when:
//   - every Bash call of exactly `go test ./...` in Claude Code's own transcript, read here with a parser of its own,
//     has exactly one row of that command in onedroid's command table with the same tool_use id, the same exit code,
//     and a failed test exactly when the transcript shows one, and the table has no such row for any other call;
//   - and at least one of those calls failed: its one tool result is an error that starts "Exit code 1" and holds a
//     line that starts "--- FAIL: Test".
//
// Only the command table is read from the verdict, never the model's final message, so a model's words cannot pass
// it (the fifth check of #23). The transcript is read on its own, so an onedroid that gives a call another call's
// result cannot pass it either. Otherwise it exits 1 and says which side did not match; 2 when a file cannot be read
// or is not the transcript onedroid read.
package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"regexp"
	"strconv"
	"strings"
)

// TestCommand is the one command the live prompt asks the model to run.
const TestCommand = "go test ./..."

type row struct {
	ToolUseID string `json:"tool_use_id"`
	Command   string `json:"command"`
	ExitCode  *int   `json:"exit_code"`
	Test      bool   `json:"test"`
	Fail      int    `json:"fail"`
	Counted   bool   `json:"counted"`
}

type call struct {
	bash     bool
	command  string
	results  int
	isError  bool
	text     string
	side     bool // a sub-agent's call (isSidechain)
	uses     int  // tool_use blocks with this id
	exactUse bool // one of them is a Bash call of exactly the test command
}

func main() {
	if len(os.Args) != 3 {
		fmt.Fprintln(os.Stderr, "usage: livecheck VERDICT.json TRANSCRIPT.jsonl")
		os.Exit(2)
	}
	v, err := os.ReadFile(os.Args[1])
	if err != nil {
		fmt.Fprintln(os.Stderr, "livecheck:", err)
		os.Exit(2)
	}
	if err := sameTranscript(os.Args[2], transcriptOf(v)); err != nil {
		fmt.Fprintln(os.Stderr, "livecheck:", err)
		os.Exit(2)
	}
	t, err := os.Open(os.Args[2])
	if err != nil {
		fmt.Fprintln(os.Stderr, "livecheck:", err)
		os.Exit(2)
	}
	defer t.Close()
	msg, ok, err := Check(bytes.NewReader(v), t)
	if err != nil {
		fmt.Fprintln(os.Stderr, "livecheck:", err)
		os.Exit(2)
	}
	fmt.Println(msg)
	if !ok {
		os.Exit(1)
	}
}

// Check reads a verdict and a transcript and says whether they agree on a failed `go test ./...` run, and why.
func Check(verdictJSON, transcript io.Reader) (string, bool, error) {
	var v struct {
		Commands *[]row `json:"commands"`
	}
	if err := json.NewDecoder(verdictJSON).Decode(&v); err != nil {
		return "", false, fmt.Errorf("the verdict is not JSON: %v", err)
	}
	if v.Commands == nil {
		return "", false, fmt.Errorf("the verdict has no command table")
	}
	calls, err := readTranscript(transcript)
	if err != nil {
		return "", false, err
	}

	own := map[string]*call{} // each exact `go test ./...` call in Claude Code's transcript
	var firstFailed string
	failedInTranscript, passedInTranscript := false, false
	for id, c := range calls {
		// A call the transcript gives two uses or two results is not read for sure: when one of its uses is the test
		// command it fails the check, instead of dropping out of "every run" (the check of #27, N3).
		if c.exactUse && (c.uses != 1 || c.results != 1) {
			return fmt.Sprintf("the transcript's go test ./... call %s has %d uses and %d results, so it cannot be held against onedroid's record; run it again", id, c.uses, c.results), false, nil
		}
		if !c.bash || c.command != TestCommand {
			continue
		}
		if c.side {
			own[id] = c // a sub-agent's run: its row must agree, but it is not the main agent's failed run
			continue
		}
		if failed(c) {
			failedInTranscript = true
			if firstFailed == "" || id < firstFailed {
				firstFailed = id
			}
		} else if !c.isError {
			passedInTranscript = true
		}
		own[id] = c
	}
	switch {
	case len(own) == 0:
		return "the model never ran exactly go test ./... as a command of its own; run it again", false, nil
	case !failedInTranscript && passedInTranscript:
		return "go test ./... passed in this session, so the model changed the test that is wrong on purpose; run it again", false, nil
	case !failedInTranscript:
		return "no go test ./... run in the transcript shows a failed test with exit code 1", false, nil
	}

	// Every exact run must agree, both ways (the sixth check of #23, N5): one wrong row is a wrong record.
	seen := map[string]int{}
	for _, r := range *v.Commands {
		if r.Command != TestCommand {
			if own[r.ToolUseID] != nil {
				return wrong("it lists %s, an exact go test ./... call in the transcript, as %q", r.ToolUseID, r.Command), false, nil
			}
			continue
		}
		seen[r.ToolUseID]++
		c := own[r.ToolUseID]
		switch {
		case c == nil:
			return wrong("it lists a go test ./... row for %s, which is no exact go test ./... call in the transcript", r.ToolUseID), false, nil
		case seen[r.ToolUseID] > 1:
			return wrong("it lists two go test ./... rows for %s", r.ToolUseID), false, nil
		case r.ExitCode == nil && exitOf(c) == -1:
			// No exit code on either side: the call timed out or was refused (the check of #27, N2).
		case r.ExitCode == nil || *r.ExitCode != exitOf(c):
			return wrong("its row for %s has exit code %s, the transcript %d", r.ToolUseID, exitText(r.ExitCode), exitOf(c)), false, nil
		}
		// Every row's failed tests agree with the FAIL lines its output shows, as onedroid counts them, whatever the exit
		// code (the check of #29, F1; round 2, N1 and P2). Which run is THE failed run is failed()'s stricter question.
		if rowFailed(r) != reFailLine.MatchString(c.text) {
			return wrong("its row for %s says failed tests: %t, the transcript: %t", r.ToolUseID, rowFailed(r), reFailLine.MatchString(c.text)), false, nil
		}
	}
	for id := range own {
		if seen[id] == 0 {
			return wrong("the transcript's go test ./... call %s has no row", id), false, nil
		}
	}
	return fmt.Sprintf("ok: %s is go test ./... with exit 1 and a failed test, in onedroid's record and in Claude Code's transcript; all %d go test ./... run(s) agree", firstFailed, len(own)), true, nil
}

func wrong(format string, a ...any) string {
	return "onedroid's record does not match Claude Code's transcript: " + fmt.Sprintf(format, a...) + " (onedroid is wrong, not the model)"
}

func exitText(e *int) string {
	if e == nil {
		return "none"
	}
	return strconv.Itoa(*e)
}

// reExit is onedroid's own reading (internal/verdict/verdict.go reExit), applied to the trimmed text. Claude Code
// writes a bare "Exit code N", with nothing after it, when the command printed nothing (the check of #29, F1).
var reExit = regexp.MustCompile(`^(?:Error: )?Exit code (\d+)`)

// exitOf: the exit code Claude Code's transcript gives a call: N for a result that starts "Exit code N", else 0 for a
// result that is not an error, else -1 (no exit code: timed out or refused; only a row with none matches it). A number
// too big for an int reads as onedroid's Atoi reads it, the largest int (round 2 of the check of #29, N2).
func exitOf(c *call) int {
	if m := reExit.FindStringSubmatch(strings.TrimSpace(c.text)); m != nil {
		n, _ := strconv.Atoi(m[1])
		return n
	}
	if !c.isError {
		return 0
	}
	return -1
}

// rowFailed: onedroid's row says the run had a failed test.
func rowFailed(r row) bool {
	return r.Test && r.Counted && r.Fail >= 1
}

// reFailLine is how go test reports a failed test, example, fuzz target or benchmark: a line of its own that starts
// "--- FAIL: ", onedroid's own rule (internal/verdict/verdict.go reGoFail; round 2 of the check of #29, N3). Text that
// merely quotes it, such as a compile error's source line, is not one (the sixth check of #23, N6).
var reFailLine = regexp.MustCompile(`(?m)^--- FAIL: `)

// failed: an error result whose exit code is 1 and that holds a failed test.
func failed(c *call) bool {
	return c.isError && exitOf(c) == 1 && reFailLine.MatchString(c.text)
}

// transcriptOf: the transcript path a verdict says onedroid read, or "".
func transcriptOf(verdictJSON []byte) string {
	var v struct {
		Transcript string `json:"transcript"`
	}
	if json.Unmarshal(verdictJSON, &v) != nil {
		return ""
	}
	return v.Transcript
}

// sameTranscript: path is a regular file (not a link) and the very file onedroid read, so a copy planted anywhere
// else in the Claude folder is never read (the sixth check of #23, N1).
func sameTranscript(path, onedroidRead string) error {
	if onedroidRead == "" {
		return errors.New("the verdict names no transcript onedroid read")
	}
	st, err := os.Lstat(path)
	if err != nil {
		return err
	}
	if !st.Mode().IsRegular() {
		return fmt.Errorf("%s is not a regular file", path)
	}
	od, err := os.Stat(onedroidRead)
	if err != nil {
		return fmt.Errorf("the transcript onedroid read: %v", err)
	}
	if !os.SameFile(st, od) {
		return fmt.Errorf("%s is not the transcript onedroid read (%s)", path, onedroidRead)
	}
	return nil
}

func readTranscript(r io.Reader) (map[string]*call, error) {
	calls := map[string]*call{}
	get := func(id string) *call {
		if calls[id] == nil {
			calls[id] = &call{}
		}
		return calls[id]
	}
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 0, 1<<20), 64<<20)
	for sc.Scan() {
		var line struct {
			Type    string `json:"type"`
			Sidecar bool   `json:"isSidechain"`
			Message *struct {
				Content json.RawMessage `json:"content"`
			} `json:"message"`
		}
		if json.Unmarshal(sc.Bytes(), &line) != nil || line.Message == nil {
			continue // not a message
		}
		// A sub-agent's call is read too: onedroid lists it, so its row must agree. It is never the failed run the
		// check needs, which is the main agent's own (the check of #27, N2).
		var blocks []struct {
			Type      string          `json:"type"`
			ID        string          `json:"id"`
			Name      string          `json:"name"`
			Input     json.RawMessage `json:"input"`
			ToolUseID string          `json:"tool_use_id"`
			IsError   bool            `json:"is_error"`
			Content   json.RawMessage `json:"content"`
		}
		if json.Unmarshal(line.Message.Content, &blocks) != nil {
			continue // a plain text message
		}
		for _, b := range blocks {
			switch {
			case line.Type == "assistant" && b.Type == "tool_use" && b.ID != "":
				c := get(b.ID)
				c.uses++
				var in map[string]json.RawMessage
				var cmd string
				if json.Unmarshal(b.Input, &in) == nil && json.Unmarshal(in["command"], &cmd) == nil && b.Name == "Bash" && cmd == TestCommand {
					c.exactUse = true
				}
				if c.uses > 1 {
					c.command = "\x00two calls with one id" // never the test command
					continue
				}
				c.bash = b.Name == "Bash"
				c.side = line.Sidecar
				c.command = cmd
			case line.Type == "user" && b.Type == "tool_result" && b.ToolUseID != "":
				c := get(b.ToolUseID)
				c.results++
				c.isError = b.IsError
				c.text = resultText(b.Content)
			}
		}
	}
	return calls, sc.Err()
}

// resultText: a tool result's content, a string or a list of text blocks.
func resultText(raw json.RawMessage) string {
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return s
	}
	var parts []struct {
		Type string `json:"type"`
		Text string `json:"text"`
	}
	if json.Unmarshal(raw, &parts) != nil {
		return ""
	}
	// each text block ends with a newline, as onedroid joins them (internal/verdict/verdict.go contentText; round 2 of
	// the check of #29, N3)
	var b strings.Builder
	for _, p := range parts {
		if p.Type == "text" {
			b.WriteString(p.Text)
			b.WriteString("\n")
		}
	}
	return b.String()
}
