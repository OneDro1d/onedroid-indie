// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const lossSession = "abcdef01-2222-3333-4444-555555555555"

// lossHome is a record directory whose session files are planted with links to a file outside it.
func lossHome(t *testing.T) (home, outside string) {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	t.Setenv("CLAUDE_CONFIG_DIR", t.TempDir())
	home = filepath.Join(t.TempDir(), "valor")
	t.Setenv("VALOR_HOME", home)
	if err := os.MkdirAll(filepath.Join(home, "sessions"), 0o700); err != nil {
		t.Fatal(err)
	}
	outside = filepath.Join(t.TempDir(), "outside")
	if err := os.WriteFile(outside, []byte("untouched\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	return home, outside
}

func link(t *testing.T, target, path string) {
	t.Helper()
	if err := os.Symlink(target, path); err != nil {
		t.Skipf("no symlinks here: %v", err)
	}
}

func hookInput(event string) *bytes.Reader {
	b, _ := json.Marshal(map[string]any{"session_id": lossSession, "hook_event_name": event, "tool_name": "Bash",
		"tool_use_id": "toolu_1", "tool_input": map[string]any{"command": "ls"}, "tool_response": map[string]any{"stdout": "x"}})
	return bytes.NewReader(b)
}

func assertUntouched(t *testing.T, outside string) {
	t.Helper()
	if b, _ := os.ReadFile(outside); string(b) != "untouched\n" {
		t.Fatalf("the file behind the link was written: %q", b)
	}
}

// A link planted at the session's .lock stopped the hook from recording anything and from saying so. Now the hook
// answers on stderr, still exits 0 and prints nothing a refusal would be (it never blocks the session).
func TestHookSaysSoWhenALockIsALink(t *testing.T) {
	home, outside := lossHome(t)
	link(t, outside, filepath.Join(home, "sessions", lossSession+".lock"))
	for _, event := range []string{"PostToolUse", "PreToolUse"} {
		var out, errb bytes.Buffer
		if code := run([]string{"hook", "claude", event}, hookInput(event), &out, &errb); code != 0 {
			t.Fatalf("%s: the hook must exit 0, got %d", event, code)
		}
		if out.Len() != 0 {
			t.Errorf("%s: the hook printed on stdout: %q", event, out.String())
		}
		if !strings.Contains(errb.String(), "onedroid doctor") || !strings.Contains(errb.String(), event) {
			t.Errorf("%s: stderr does not say the event was not recorded: %q", event, errb.String())
		}
	}
	assertUntouched(t, outside)
}

// The same when the session's .jsonl and errors.log are both links: nothing can be recorded or logged.
func TestHookSaysSoWhenTheRecordAndErrorsLogAreLinks(t *testing.T) {
	home, outside := lossHome(t)
	link(t, outside, filepath.Join(home, "sessions", lossSession+".jsonl"))
	link(t, outside, filepath.Join(home, "errors.log"))
	var out, errb bytes.Buffer
	if code := run([]string{"hook", "claude", "PostToolUse"}, hookInput("PostToolUse"), &out, &errb); code != 0 {
		t.Fatalf("the hook must exit 0, got %d", code)
	}
	if !strings.Contains(errb.String(), "onedroid doctor") {
		t.Errorf("stderr says nothing: %q", errb.String())
	}
	assertUntouched(t, outside)
}

// A hook that records fine stays silent.
func TestHookIsSilentWhenItRecords(t *testing.T) {
	lossHome(t)
	var out, errb bytes.Buffer
	if code := run([]string{"hook", "claude", "PostToolUse"}, hookInput("PostToolUse"), &out, &errb); code != 0 || out.Len() != 0 || errb.Len() != 0 {
		t.Fatalf("code %d, stdout %q, stderr %q", code, out.String(), errb.String())
	}
}

// doctor names a link in the store and exits 1, even when errors.log is itself the link.
func TestDoctorReportsALinkInTheStore(t *testing.T) {
	home, outside := lossHome(t)
	link(t, outside, filepath.Join(home, "sessions", lossSession+".lock"))
	link(t, outside, filepath.Join(home, "errors.log"))
	var out, errb bytes.Buffer
	code := run([]string{"doctor"}, nil, &out, &errb)
	if code != 1 {
		t.Fatalf("doctor exit %d, want 1\n%s", code, out.String())
	}
	for _, want := range []string{lossSession + ".lock", "errors.log", "not a regular file"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("doctor does not name %q:\n%s", want, out.String())
		}
	}
	assertUntouched(t, outside)
}
