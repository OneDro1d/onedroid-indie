// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"path/filepath"
	"strings"
	"testing"
)

// Round 5 (F4, E2): the witness reads evidence for a claims block only from the record entries at or before that block's
// turn end, and a call the kit refused never ran.

const (
	laterStatement   = "ran after the claims block was written"
	refusedStatement = "refused"
	didNotRun        = "did not run"
)

// laterSetup records the calls in ran, the turn end with one claim per cited command, and then the calls in after.
func laterSetup(t *testing.T, ran, cited, after []string) {
	t.Helper()
	chainSetup(t, ran, cited, false)
	for i, c := range after {
		cliHook(t, "PreToolUse", map[string]any{"tool_name": "Bash", "tool_use_id": "toolu_late" + string(rune('a'+i)), "tool_input": map[string]any{"command": c}})
	}
}

func TestACommandThatRanAfterTheBlockIsNotEvidenceForIt(t *testing.T) {
	laterSetup(t, nil, []string{"go test ./..."}, []string{"go test ./..."})
	_, out, _ := witnessRun(t, "", "--dir", t.TempDir())
	sec := claimSection(out, "C-001")
	if !strings.Contains(sec, laterStatement) {
		t.Errorf("the later run is not labelled:\n%s", sec)
	}
	if !strings.Contains(sec, "no tool call in this session's record names it") && !strings.Contains(sec, "no matching record entry") {
		t.Errorf("the later run is shown as a match:\n%s", sec)
	}
}

func TestADecisionOnACommandThatOnlyRanLaterIsWarnedAndNoted(t *testing.T) {
	laterSetup(t, nil, []string{"go test ./..."}, []string{"go test ./..."})
	code, out, errs := decide(t, evidencedRow)
	if code != 0 {
		t.Fatalf("%d %s %s", code, errs, out)
	}
	if !strings.Contains(out, "Warning") || !strings.Contains(out, laterStatement) {
		t.Errorf("no warning that the command ran after the block:\n%s", out)
	}
	if w := witnessFile(t); !strings.Contains(w, laterStatement) || !strings.Contains(w, noMatchStatement) {
		t.Errorf("the signed note does not say so:\n%s", w)
	}
}

func TestAnEarlierRunStaysEvidenceWhenALaterOneExists(t *testing.T) {
	laterSetup(t, []string{"go test ./..."}, []string{"go test ./..."}, []string{"go test ./..."})
	code, out, errs := decide(t, evidencedRow)
	if code != 0 {
		t.Fatalf("%d %s %s", code, errs, out)
	}
	if strings.Contains(out, "Warning") || strings.Contains(witnessFile(t), laterStatement) {
		t.Errorf("an earlier plain match was warned:\n%s", out)
	}
}

// With block --all on, a call that carries a credential is refused: the record keeps it, marked "refused:".
func TestARefusedCallIsNotAMatch(t *testing.T) {
	t.Setenv("VALOR_HOME", filepath.Join(t.TempDir(), "valor"))
	t.Setenv("VALOR_CHECKPOINT", "off")
	t.Setenv("CLAUDE_CONFIG_DIR", t.TempDir())
	t.Setenv("HOME", t.TempDir())
	cliHook(t, "SessionStart", map[string]any{"source": "startup"})
	if code := run([]string{"block", "--all", "on"}, nil, &strings.Builder{}, &strings.Builder{}); code != 0 {
		t.Fatalf("block --all on: %d", code)
	}
	key := "AKIA" + strings.Join([]string{"QX7Z3R9K", "2M4P6T8V"}, "")
	cliHook(t, "PreToolUse", map[string]any{"tool_name": "Bash", "tool_use_id": "toolu_1", "tool_input": map[string]any{"command": "export AWS_ACCESS_KEY_ID=" + key + " && go test ./..."}})
	cliHook(t, "Stop", map[string]any{"last_assistant_message": "Done.\n```onedroid-claims\n" +
		`{"id":"C-001","text":"it passes","kind":"process","evidence":[{"command":"go test ./...","output_sha256":"` + hash64 + `"}]}` + "\n```"})

	_, out, _ := witnessRun(t, "", "--dir", t.TempDir())
	sec := claimSection(out, "C-001")
	if !strings.Contains(sec, refusedStatement) || !strings.Contains(sec, didNotRun) {
		t.Errorf("the refused call is not labelled as refused and not run:\n%s", sec)
	}
}

func TestADecisionOnARefusedCallIsWarnedAndNoted(t *testing.T) {
	t.Setenv("VALOR_HOME", filepath.Join(t.TempDir(), "valor"))
	t.Setenv("VALOR_CHECKPOINT", "off")
	t.Setenv("CLAUDE_CONFIG_DIR", t.TempDir())
	t.Setenv("HOME", t.TempDir())
	cliHook(t, "SessionStart", map[string]any{"source": "startup"})
	run([]string{"block", "--all", "on"}, nil, &strings.Builder{}, &strings.Builder{})
	key := "AKIA" + strings.Join([]string{"QX7Z3R9K", "2M4P6T8V"}, "")
	cliHook(t, "PreToolUse", map[string]any{"tool_name": "Bash", "tool_use_id": "toolu_1", "tool_input": map[string]any{"command": "export AWS_ACCESS_KEY_ID=" + key + " && go test ./..."}})
	cliHook(t, "Stop", map[string]any{"last_assistant_message": "Done.\n```onedroid-claims\n" +
		`{"id":"C-001","text":"it passes","kind":"process","evidence":[{"command":"go test ./...","output_sha256":"` + hash64 + `"}]}` + "\n```"})

	code, out, errs := decide(t, evidencedRow)
	if code != 0 {
		t.Fatalf("%d %s %s", code, errs, out)
	}
	if !strings.Contains(out, "Warning") || !strings.Contains(out, refusedStatement) || !strings.Contains(out, didNotRun) {
		t.Errorf("no warning that the call was refused:\n%s", out)
	}
	if w := witnessFile(t); !strings.Contains(w, refusedStatement) || !strings.Contains(w, didNotRun) {
		t.Errorf("the signed note does not say the call was refused:\n%s", w)
	}
}
