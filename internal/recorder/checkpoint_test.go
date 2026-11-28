// SPDX-License-Identifier: Apache-2.0

package recorder

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/OneDro1d/onedroid-indie/internal/checkpoint"
)

func gitRepo(t *testing.T) string {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	d := t.TempDir()
	for _, args := range [][]string{{"init", "-q", "-b", "main"}} {
		if out, err := exec.Command("git", append([]string{"-C", d}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
	}
	os.WriteFile(filepath.Join(d, "work.txt"), []byte("uncommitted work\n"), 0o644)
	return d
}

func startIn(t *testing.T, s Store, cwd string) []byte {
	t.Helper()
	b, _ := json.Marshal(map[string]any{"session_id": "11111111-2222-3333-4444-555555555555",
		"hook_event_name": "SessionStart", "source": "startup", "cwd": cwd})
	return Hook(s, "SessionStart", bytes.NewReader(b), time.Now())
}

// A session started in a git worktree gets a checkpoint, named in its session_start entry and
// listed in the store. The hook prints nothing: SessionStart output would land in the model's
// context.
func TestSessionStartTakesCheckpoint(t *testing.T) {
	d := gitRepo(t)
	s := store(t)
	if out := startIn(t, s, d); len(out) != 0 {
		t.Fatalf("SessionStart printed %q", out)
	}
	es := entries(t, s, "1111")
	if len(es) != 1 || !strings.Contains(es[0].Summary, "checkpoint=") || !strings.Contains(es[0].Summary, "files=1") {
		t.Fatalf("entries %+v", es)
	}
	list, err := checkpoint.List(s.Dir)
	if err != nil || len(list) != 1 || list[0].SessionID != "11111111-2222-3333-4444-555555555555" {
		t.Fatalf("checkpoints %+v %v", list, err)
	}
	if !strings.Contains(es[0].Summary, list[0].Commit[:12]) {
		t.Errorf("summary %q does not name commit %s", es[0].Summary, list[0].Commit[:12])
	}
}

func TestSessionStartOutsideRepo(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	s := store(t)
	startIn(t, s, t.TempDir())
	es := entries(t, s, "1111")
	if len(es) != 1 || !strings.Contains(es[0].Summary, "checkpoint=none (not a git worktree)") {
		t.Fatalf("entries %+v", es)
	}
	if list, _ := checkpoint.List(s.Dir); len(list) != 0 {
		t.Fatalf("checkpoints %+v", list)
	}
}

func TestCheckpointOff(t *testing.T) {
	d := gitRepo(t)
	t.Setenv("VALOR_CHECKPOINT", "off")
	s := store(t)
	startIn(t, s, d)
	es := entries(t, s, "1111")
	if len(es) != 1 || !strings.Contains(es[0].Summary, "checkpoint=off") {
		t.Fatalf("entries %+v", es)
	}
	if list, _ := checkpoint.List(s.Dir); len(list) != 0 {
		t.Fatalf("checkpoints %+v", list)
	}
}
