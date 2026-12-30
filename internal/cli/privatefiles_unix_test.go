// SPDX-License-Identifier: Apache-2.0

//go:build unix

package cli

import (
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/OneDro1d/onedroid-indie/internal/checkpoint"
)

// A private file from the hook at the session's start to `onedroid restore`, and to the purge that deletes what was kept.
func TestAPrivateFileFromTheHookToThePurge(t *testing.T) {
	home := textHome(t)
	t.Setenv("VALOR_CHECKPOINT", "")
	t.Setenv("HOME", t.TempDir())
	t.Setenv("CLAUDE_CONFIG_DIR", t.TempDir())
	t.Setenv("GIT_CONFIG_GLOBAL", filepath.Join(t.TempDir(), "gitconfig"))
	d := t.TempDir()
	if out, err := exec.Command("git", "init", "-q", d).CombinedOutput(); err != nil {
		t.Fatalf("%v %s", err, out)
	}
	key := filepath.Join(d, "service.key")
	if err := os.WriteFile(key, []byte("synthetic content"), 0o600); err != nil {
		t.Fatal(err)
	}
	cliHook(t, "SessionStart", map[string]any{"source": "startup", "cwd": d})
	held, err := exec.Command("git", "-C", d, "cat-file", "--batch-all-objects", "--batch").CombinedOutput()
	if err != nil || len(held) == 0 || strings.Contains(string(held), "synthetic content") {
		t.Fatalf("the repository holds: %v %s", err, held)
	}
	os.Remove(key)
	if code, out, errs := cliRun(t, "restore", cliSession, key); code != 0 || !strings.Contains(out, "restored  ") {
		t.Fatalf("restore: %d %s%s", code, out, errs)
	}
	b, _ := os.ReadFile(key)
	if fi, err := os.Stat(key); err != nil || fi.Mode().Perm() != 0o600 || string(b) != "synthetic content" {
		t.Fatalf("it came back as %v %q %v", fi, b, err)
	}
	kept := filepath.Join(home, checkpoint.PrivateDir)
	if _, err := os.Stat(kept); err != nil {
		t.Fatal(err)
	}
	if code, out, errs := cliRun(t, "uninstall", "--claude", "--purge", "--yes"); code != 0 {
		t.Fatalf("purge: %d %s%s", code, out, errs)
	}
	if _, err := os.Stat(kept); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("the purge left %s: %v", kept, err)
	}
}
