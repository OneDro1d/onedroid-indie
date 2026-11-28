// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The gate on PR #102 (B3): the part of a command after the record's 200-character cut is read from Claude Code's
// transcript, which is not signed. The transcript is used only when its command starts with the text the signed record
// kept; the command that was matched is shown; and a decision that rests on it says so in the signed witness part.

const transcriptStatement = "Claude Code's transcript"

// writeTranscript replaces the transcript chainSetup wrote with one holding command for tool_use toolu_1.
func writeTranscript(t *testing.T, command string) {
	t.Helper()
	b, _ := json.Marshal(map[string]any{"type": "assistant", "message": map[string]any{"role": "assistant", "content": []map[string]any{
		{"type": "tool_use", "id": "toolu_1", "name": "Bash", "input": map[string]any{"command": command}}}}})
	p := filepath.Join(os.Getenv("CLAUDE_CONFIG_DIR"), "projects", "p", chainSession+".jsonl")
	if err := os.WriteFile(p, append(b, '\n'), 0o600); err != nil {
		t.Fatal(err)
	}
}

func decide(t *testing.T, row string, extra ...string) (int, string, string) {
	t.Helper()
	dec := filepath.Join(t.TempDir(), "d.jsonl")
	os.WriteFile(dec, []byte(row+"\n"), 0o600)
	args := append([]string{"--dir", t.TempDir(), "--name", "alice", "--decisions", dec}, extra...)
	return witnessRun(t, "", args...)
}

func witnessFile(t *testing.T) string {
	t.Helper()
	files, _ := filepath.Glob(filepath.Join(os.Getenv("VALOR_HOME"), "witness", "*", "alice.jsonl"))
	if len(files) != 1 {
		t.Fatalf("witness files %v", files)
	}
	b, _ := os.ReadFile(files[0])
	return string(b)
}

const evidencedRow = `{"id":"C-001","verdict":"EVIDENCED","confidence":"high","on":{"proofs":[0],"counter":[]},"note":"it ran"}`

func TestTranscriptThatDoesNotStartLikeTheRecordIsNotUsed(t *testing.T) {
	chainSetup(t, []string{longChain()}, []string{"GOOS=darwin go vet ./..."}, true)
	// an edited transcript: same tool_use id, another command that does hold the cited part
	writeTranscript(t, "echo edited && GOOS=darwin go vet ./...")
	_, out, _ := witnessRun(t, "", "--dir", t.TempDir())
	sec := claimSection(out, "C-001")
	if !strings.Contains(sec, "the transcript does not match the signed record for record #1") {
		t.Errorf("no mismatch statement:\n%s", sec)
	}
	if !strings.Contains(sec, "no tool call in this session's record names it") || strings.Contains(sec, "record #1: Bash") {
		t.Errorf("an edited transcript was used:\n%s", sec)
	}
}

func TestTranscriptCommandThatWasMatchedIsShown(t *testing.T) {
	chainSetup(t, []string{longChain()}, []string{"GOOS=darwin go vet ./..."}, true)
	_, out, _ := witnessRun(t, "", "--dir", t.TempDir())
	sec := claimSection(out, "C-001")
	if !strings.Contains(sec, "transcript command: ") || !strings.Contains(sec, "&& GOOS=darwin go vet ./...") {
		t.Errorf("the matched transcript command is not shown:\n%s", sec)
	}
	if !strings.Contains(sec, "not the signed record") {
		t.Errorf("no statement that the transcript is not the signed record:\n%s", sec)
	}
}

func TestDecisionOnATranscriptMatchSaysSoInTheSignedPart(t *testing.T) {
	chainSetup(t, []string{longChain()}, []string{"GOOS=darwin go vet ./..."}, true)
	code, out, errs := decide(t, evidencedRow)
	if code != 0 {
		t.Fatalf("%d %s %s", code, errs, out)
	}
	w := witnessFile(t)
	if !strings.Contains(w, `"verdict":"EVIDENCED"`) {
		t.Fatalf("not EVIDENCED:\n%s", w)
	}
	if !strings.Contains(w, transcriptStatement) || !strings.Contains(w, "not the signed record") {
		t.Errorf("EVIDENCED on a transcript-only match, with no statement in the witness file:\n%s", w)
	}
	if strings.Contains(w, "the session record's rows") {
		t.Errorf("the default method claims the session record's rows for a transcript match:\n%s", w)
	}
	if !strings.Contains(out, "transcript") {
		t.Errorf("the command output does not say a decision rests on the transcript:\n%s", out)
	}
}

func TestDecisionWithACustomMethodStillSaysSo(t *testing.T) {
	chainSetup(t, []string{longChain()}, []string{"GOOS=darwin go vet ./..."}, true)
	if code, out, errs := decide(t, evidencedRow, "--method", "read it myself"); code != 0 {
		t.Fatalf("%d %s %s", code, errs, out)
	}
	if w := witnessFile(t); !strings.Contains(w, transcriptStatement) || !strings.Contains(w, "not the signed record") {
		t.Errorf("a custom method hid the transcript statement:\n%s", w)
	}
}

func TestDecisionOnARecordMatchHasNoTranscriptStatement(t *testing.T) {
	chainSetup(t, []string{"go test ./... && go vet ./..."}, []string{"go vet ./..."}, true)
	if code, out, errs := decide(t, evidencedRow); code != 0 {
		t.Fatalf("%d %s %s", code, errs, out)
	}
	w := witnessFile(t)
	if strings.Contains(w, transcriptStatement) {
		t.Errorf("a record match carries a transcript statement:\n%s", w)
	}
	if !strings.Contains(w, "the session record's rows") {
		t.Errorf("the default method changed for a record-only witness:\n%s", w)
	}
}

// A decision that does not rest on the transcript match (no evidence pointer cited) gets no statement.
func TestDecisionNotCitingTheTranscriptMatchGetsNoStatement(t *testing.T) {
	chainSetup(t, []string{longChain()}, []string{"GOOS=darwin go vet ./..."}, true)
	row := `{"id":"C-001","verdict":"NO EVIDENCE PUBLISHED","confidence":"high","on":{"proofs":[],"counter":[]},"note":"not re-run"}`
	if code, out, errs := decide(t, row); code != 0 {
		t.Fatalf("%d %s %s", code, errs, out)
	}
	if w := witnessFile(t); strings.Contains(w, transcriptStatement) {
		t.Errorf("%s", w)
	}
}

// The interactive path (no --decisions) states it too.
func TestAskedDecisionOnATranscriptMatchSaysSo(t *testing.T) {
	chainSetup(t, []string{longChain()}, []string{"GOOS=darwin go vet ./..."}, true)
	code, out, errs := witnessRun(t, "e\n\nh\nit ran\n", "--dir", t.TempDir(), "--name", "alice")
	if code != 0 {
		t.Fatalf("%d %s %s", code, errs, out)
	}
	if w := witnessFile(t); !strings.Contains(w, transcriptStatement) {
		t.Errorf("%s", w)
	}
}
