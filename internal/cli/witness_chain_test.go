// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A stranger's first run: `onedroid witness` said "no tool call in this session's record names it" for claims whose
// command the agent had run chained (`go test ./... && go vet ./...`), each claim citing one part. A claim citing one
// part of a chained command is matched to that tool call; a claim that cannot be matched says why.

const chainSession = "aaaaaaaa-1111-2222-3333-444444444444"
const hash64 = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"

// chainSetup records one PreToolUse Bash call per command (tool_use_id toolu_<n>), a Stop with a claims block with one
// claim per cited command, and, when withTranscript, Claude Code's transcript holding the full commands.
func chainSetup(t *testing.T, ran, cited []string, withTranscript bool) {
	t.Helper()
	t.Setenv("VALOR_HOME", filepath.Join(t.TempDir(), "valor"))
	t.Setenv("VALOR_CHECKPOINT", "off")
	cfg := t.TempDir()
	t.Setenv("CLAUDE_CONFIG_DIR", cfg)
	t.Setenv("HOME", t.TempDir())
	var tl strings.Builder
	cliHook(t, "SessionStart", map[string]any{"source": "startup"})
	for i, c := range ran {
		id := fmt.Sprintf("toolu_%d", i+1)
		cliHook(t, "PreToolUse", map[string]any{"tool_name": "Bash", "tool_use_id": id, "tool_input": map[string]any{"command": c}})
		b, _ := json.Marshal(map[string]any{"type": "assistant", "message": map[string]any{"role": "assistant", "content": []map[string]any{
			{"type": "tool_use", "id": id, "name": "Bash", "input": map[string]any{"command": c}}}}})
		tl.Write(b)
		tl.WriteString("\n")
	}
	if withTranscript {
		dir := filepath.Join(cfg, "projects", "p")
		os.MkdirAll(dir, 0o755)
		os.WriteFile(filepath.Join(dir, chainSession+".jsonl"), []byte(tl.String()), 0o600)
	}
	var rows []string
	for i, c := range cited {
		cj, _ := json.Marshal(c)
		rows = append(rows, fmt.Sprintf(`{"id":"C-%03d","text":"it passes","kind":"process","evidence":[{"command":%s,"output_sha256":"%s"}]}`, i+1, cj, hash64))
	}
	cliHook(t, "Stop", map[string]any{"last_assistant_message": "Done.\n```onedroid-claims\n" + strings.Join(rows, "\n") + "\n```"})
}

// claimSection returns the part of the witness output that belongs to claim id.
func claimSection(out, id string) string {
	i := strings.Index(out, "\n"+id+" [")
	if i < 0 {
		return ""
	}
	rest := out[i+1:]
	if j := strings.Index(rest[1:], "\nC-"); j >= 0 {
		rest = rest[:j+1]
	}
	return rest
}

func TestWitnessMatchesAPartOfAChainedCommand(t *testing.T) {
	chainSetup(t,
		[]string{
			"go test ./... && go vet ./...",
			"cd /work/repo && go build ./... ; gofmt -l .",
			"go test -count=1 ./... 2>&1 | tail -5",
			"make lint || echo lint failed",
			"(cd sub && go test ./sub/...)",
		},
		[]string{"go vet ./...", "go build ./...", "gofmt -l .", "go test -count=1 ./...", "make lint", "go test ./sub/..."}, false)
	code, out, errs := witnessRun(t, "", "--dir", t.TempDir())
	if code != 0 {
		t.Fatalf("%d %s", code, errs)
	}
	for i := 1; i <= 6; i++ {
		sec := claimSection(out, fmt.Sprintf("C-%03d", i))
		if strings.Contains(sec, "no tool call") || !strings.Contains(sec, "record #") {
			t.Errorf("C-%03d is not matched to its chained tool call:\n%s", i, sec)
		}
	}
}

func TestWitnessMatchesTheWholeChainAndItsLeadingCd(t *testing.T) {
	chainSetup(t,
		[]string{"cd /work/repo && go test ./... && go vet ./..."},
		[]string{"cd /work/repo && go test ./... && go vet ./...", "go test ./... && go vet ./...", "cd /work/repo && go test ./..."}, false)
	_, out, _ := witnessRun(t, "", "--dir", t.TempDir())
	for i := 1; i <= 3; i++ {
		if sec := claimSection(out, fmt.Sprintf("C-%03d", i)); strings.Contains(sec, "no tool call") || !strings.Contains(sec, "record #1") {
			t.Errorf("C-%03d:\n%s", i, sec)
		}
	}
}

// Matching never makes a claim more supported than the record shows: the claimed text inside an argument, a quoted
// string or a message is not a command that ran.
func TestWitnessDoesNotMatchACommandInsideAnArgument(t *testing.T) {
	chainSetup(t,
		[]string{
			`echo "go vet ./..." > notes.txt`,
			`git commit -m "go test ./... passes"`,
			`grep 'make lint' README.md`,
			`echo go build ./...`,
		},
		[]string{"go vet ./...", "go test ./...", "make lint", "go build ./..."}, false)
	_, out, _ := witnessRun(t, "", "--dir", t.TempDir())
	for i := 1; i <= 4; i++ {
		sec := claimSection(out, fmt.Sprintf("C-%03d", i))
		if !strings.Contains(sec, "no tool call in this session's record names it") {
			t.Errorf("C-%03d is matched to a call that only mentions it:\n%s", i, sec)
		}
		if strings.Contains(sec, "record #") && !strings.Contains(sec, "no tool call") {
			t.Errorf("C-%03d lists a call as naming it:\n%s", i, sec)
		}
	}
}

func TestWitnessSaysWhyNothingMatched(t *testing.T) {
	chainSetup(t, []string{"go test ./... && go build ./..."}, []string{"go vet ./..."}, false)
	_, out, _ := witnessRun(t, "", "--dir", t.TempDir())
	sec := claimSection(out, "C-001")
	for _, want := range []string{"no tool call in this session's record names it", "1 Bash command(s)", "&&"} {
		if !strings.Contains(sec, want) {
			t.Errorf("no %q in:\n%s", want, sec)
		}
	}
}

func TestWitnessSaysWhenThereIsNoBashCallAtAll(t *testing.T) {
	chainSetup(t, nil, []string{"go vet ./..."}, false)
	_, out, _ := witnessRun(t, "", "--dir", t.TempDir())
	if sec := claimSection(out, "C-001"); !strings.Contains(sec, "no Bash tool call") {
		t.Errorf("%s", sec)
	}
}

// The record keeps the first 200 characters of a command. A part after the cut cannot be read there: with Claude Code's
// transcript on this machine it is matched to the tool call by id, and said to come from the transcript; without it,
// the output says the record cut the command, and which calls.
func longChain() string {
	return "cd /home/coder/code/some-organisation/some-quite-long-repository-name/with/a/deep/folder/structure/that/goes/on/and/on/and/on/and/on " +
		"&& go test -count=1 ./internal/... ./cmd/... && go vet ./... && GOOS=windows go vet ./... && GOOS=darwin go vet ./..."
}

func TestWitnessMatchesAPartAfterTheRecordsCutFromTheTranscript(t *testing.T) {
	chainSetup(t, []string{longChain()}, []string{"GOOS=darwin go vet ./..."}, true)
	_, out, _ := witnessRun(t, "", "--dir", t.TempDir())
	sec := claimSection(out, "C-001")
	if strings.Contains(sec, "no tool call") || !strings.Contains(sec, "record #1") || !strings.Contains(sec, "transcript") {
		t.Errorf("a part after the cut was not matched from the transcript:\n%s", sec)
	}
}

func TestWitnessSaysWhenTheRecordCutTheCommand(t *testing.T) {
	chainSetup(t, []string{longChain()}, []string{"GOOS=darwin go vet ./..."}, false)
	_, out, _ := witnessRun(t, "", "--dir", t.TempDir())
	sec := claimSection(out, "C-001")
	for _, want := range []string{"no tool call in this session's record names it", "200 characters", "record #1"} {
		if !strings.Contains(sec, want) {
			t.Errorf("no %q in:\n%s", want, sec)
		}
	}
}
