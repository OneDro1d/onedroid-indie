// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A stranger's first run: `onedroid show` said "verdict: 2 claim(s)" and `onedroid claims` said 3 for the same turn.
// They count different things: the verdict counts sentences of the message text the kit can check itself (tests pass,
// commands run, commits), the claims line counts the rows of the claims block. The two numbers are not made equal;
// show now says what each one counts.

const countsBlock = `{"id":"C-001","text":"hello.txt holds hi","kind":"process","evidence":[{"file":"hello.txt","line":1}]}
{"id":"C-002","text":"bye.txt holds bye","kind":"process","evidence":[{"file":"bye.txt","line":1}]}
{"id":"C-003","text":"a.txt holds a","kind":"process","evidence":[{"file":"a.txt","line":1}]}`

func countsSetup(t *testing.T) {
	t.Helper()
	t.Setenv("VALOR_HOME", filepath.Join(t.TempDir(), "valor"))
	t.Setenv("VALOR_CHECKPOINT", "off")
	tr := filepath.Join(t.TempDir(), "t.jsonl")
	os.WriteFile(tr, []byte("{}\n"), 0o600)
	cliHook(t, "SessionStart", map[string]any{"source": "startup"})
	cliHook(t, "Stop", map[string]any{"transcript_path": tr,
		"last_assistant_message": "I ran `make build` and it printed nothing. The tests pass.\n```onedroid-claims\n" + countsBlock + "\n```"})
}

func showOut(t *testing.T) string {
	t.Helper()
	var out, errb bytes.Buffer
	if code := run([]string{"show", "aaaaaaaa"}, nil, &out, &errb); code != 0 {
		t.Fatalf("show: %d %s", code, errb.String())
	}
	return out.String()
}

func TestShowSaysWhatTheVerdictCountsIsNotTheClaimsBlock(t *testing.T) {
	countsSetup(t)
	out := showOut(t)
	if !strings.Contains(claimsText(t), "3 row(s)") {
		t.Fatalf("claims:\n%s", claimsText(t))
	}
	// the verdict number names what it counts: sentences of the message text, not the block rows
	if !strings.Contains(out, "verdict: 2 prose claim(s)") {
		t.Errorf("the verdict tally does not say it counts prose claims:\n%s", out)
	}
	// the block's number says it counts block rows
	if !strings.Contains(out, "claims: 3 (3 valid) in the claims block") {
		t.Errorf("the claims tally does not say it counts the block:\n%s", out)
	}
	// and show explains the difference once
	if !strings.Contains(out, "different things") {
		t.Errorf("show does not explain why the two numbers differ:\n%s", out)
	}
}

func TestShowExplainsNothingWhenThereIsNoBlock(t *testing.T) {
	t.Setenv("VALOR_HOME", filepath.Join(t.TempDir(), "valor"))
	t.Setenv("VALOR_CHECKPOINT", "off")
	tr := filepath.Join(t.TempDir(), "t.jsonl")
	os.WriteFile(tr, []byte("{}\n"), 0o600)
	cliHook(t, "SessionStart", map[string]any{"source": "startup"})
	cliHook(t, "Stop", map[string]any{"transcript_path": tr, "last_assistant_message": "Here is the plan."})
	if out := showOut(t); strings.Contains(out, "different things") {
		t.Errorf("an explanation with nothing to explain:\n%s", out)
	}
}
