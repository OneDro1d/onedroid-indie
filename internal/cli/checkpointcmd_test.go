// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/OneDro1d/onedroid-indie/internal/recorder"
)

// The whole path a user takes: Claude Code starts a session in a repository (the hook takes the
// checkpoint), the agent's shell clobbers an untracked file, the user lists the checkpoints and
// restores the file by the start of the session id.
func TestCheckpointsAndRestoreCommands(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	home := filepath.Join(t.TempDir(), "valor")
	t.Setenv("VALOR_HOME", home)
	d := t.TempDir()
	if out, err := exec.Command("git", "-C", d, "init", "-q", "-b", "main").CombinedOutput(); err != nil {
		t.Fatalf("%v %s", err, out)
	}
	notes := filepath.Join(d, "notes.md")
	os.WriteFile(notes, []byte("my untracked notes\n"), 0o644)

	b, _ := json.Marshal(map[string]any{"session_id": "abcdef01-2222-3333-4444-555555555555",
		"hook_event_name": "SessionStart", "source": "startup", "cwd": d})
	recorder.Hook(recorder.Store{Dir: home}, "SessionStart", bytes.NewReader(b), time.Now())

	os.WriteFile(notes, []byte("overwritten by the agent's shell\n"), 0o644)

	var out, errb bytes.Buffer
	if code := run([]string{"checkpoints"}, nil, &out, &errb); code != 0 {
		t.Fatalf("checkpoints: %d %s", code, errb.String())
	}
	if !strings.Contains(out.String(), "abcdef01-2222-3333-4444-555555555555") || !strings.Contains(out.String(), "New content kept by these checkpoints: 19 B") {
		t.Fatalf("checkpoints output:\n%s", out.String())
	}

	out.Reset()
	if code := run([]string{"restore", "abcdef01", notes}, nil, &out, &errb); code != 0 {
		t.Fatalf("restore: %d %s", code, errb.String())
	}
	if got, _ := os.ReadFile(notes); string(got) != "my untracked notes\n" {
		t.Fatalf("notes = %q", got)
	}
	if !strings.Contains(out.String(), "restored") || !strings.Contains(out.String(), ".valor-bak-") {
		t.Fatalf("restore output:\n%s", out.String())
	}

	errb.Reset()
	if code := run([]string{"restore", "ffff", notes}, nil, &out, &errb); code != 1 || !strings.Contains(errb.String(), "no checkpoint") {
		t.Fatalf("unknown session: %d %s", code, errb.String())
	}
	if code := run([]string{"restore", "abcdef01"}, nil, &out, &errb); code != 2 {
		t.Fatalf("missing path: %d", code)
	}
}
