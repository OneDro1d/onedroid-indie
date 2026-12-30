// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const goodCommit = "0123456789abcdef0123456789abcdef01234567"

// checkpointStore is a home of its own whose checkpoints.jsonl holds one line for each commit, numbered from 0.
func checkpointStore(t *testing.T, commits ...string) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("VALOR_HOME", home)
	var b strings.Builder
	for i, c := range commits {
		b.WriteString(`{"session_id":"11111111-2222-3333-4444-555555555555","n":` + string(rune('0'+i)) + `,"commit":"` + c +
			`","worktree":"/no/such/worktree","git_dir":"/no/such/worktree/.git","at":"2026-12-30T00:00:00Z"}` + "\n")
	}
	if err := os.WriteFile(filepath.Join(home, "checkpoints.jsonl"), []byte(b.String()), 0o600); err != nil {
		t.Fatal(err)
	}
}

// A line whose commit is no object id is listed as damaged, and the other lines are still there.
func TestADamagedCheckpointLineIsListed(t *testing.T) {
	for _, bad := range []string{"abc", "0123456789a", "--output=/tmp/x-and-more", strings.ToUpper(goodCommit), goodCommit + "0", "0123456789ab\\u001b[2J"} {
		checkpointStore(t, bad, goodCommit)
		var out, errOut bytes.Buffer
		if rc := checkpointsCmd(nil, &out, &errOut); rc != 0 {
			t.Fatalf("%q: exit %d, %s", bad, rc, errOut.String())
		}
		if s := out.String(); !strings.Contains(s, "(damaged)") || !strings.Contains(s, goodCommit[:12]+" ") {
			t.Errorf("%q: the list does not show both lines:\n%s", bad, s)
		}
	}
}

// The ids that git makes, SHA-1 and SHA-256, are shown by their first 12 characters.
func TestAGoodCheckpointLineIsNotDamaged(t *testing.T) {
	for _, good := range []string{goodCommit, goodCommit + goodCommit[:24]} {
		checkpointStore(t, good)
		var out, errOut bytes.Buffer
		if rc := checkpointsCmd(nil, &out, &errOut); rc != 0 || strings.Contains(out.String(), "damaged") || !strings.Contains(out.String(), good[:12]+" ") {
			t.Errorf("%q: exit %d\n%s%s", good, rc, out.String(), errOut.String())
		}
	}
}

// restore refuses a damaged checkpoint and says which: it does not take a later one for the session's start.
func TestRestoreRefusesADamagedCheckpoint(t *testing.T) {
	for _, args := range [][]string{{"11111111", "a.txt"}, {"11111111", "a.txt", "--at", "0"}} {
		checkpointStore(t, "abc", goodCommit)
		var out, errOut bytes.Buffer
		if rc := restoreCmd(args, &out, &errOut); rc != 1 || out.Len() != 0 || !strings.Contains(errOut.String(), "checkpoint 0 of this session is damaged") {
			t.Errorf("%v: exit %d, out %q, err %q", args, rc, out.String(), errOut.String())
		}
	}
}
