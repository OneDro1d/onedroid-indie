// SPDX-License-Identifier: Apache-2.0

package recorder

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// A binary path with shell metacharacters must reach the shell as one literal word: Claude Code runs
// the hook command through a shell, which would expand $HOME or run a backtick substitution.
func TestHookCommandQuotesEveryShellMetacharacter(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the Windows form is kept as it was")
	}
	paths := []string{
		"/opt/kit/onedroid",
		"/home/a b/onedroid",
		"/tmp/$HOME/`id`/onedroid",
		`/tmp/back\slash/onedroid`,
		"/tmp/x;y&z|w(v)<u>t*s?r/onedroid",
		"/tmp/it's/onedroid",
	}
	for _, p := range paths {
		cmd := hookCommand(p, "Stop")
		if !reOurs.MatchString(cmd) {
			t.Errorf("not recognised as the kit's hook: %s", cmd)
		}
		if got := hookBinary(cmd, "Stop"); got != p {
			t.Errorf("hookBinary(%s) = %q, want %q", cmd, got, p)
		}
		if !strings.HasPrefix(cmd, "'") && p != "" {
			t.Errorf("path not single-quoted: %s", cmd)
		}
	}
}

// Run the command through sh against a real file whose name holds $HOME and a backtick: the shell
// must execute that file, not an expansion of the name.
func TestHookCommandRunsTheLiteralPath(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX sh")
	}
	sh, err := exec.LookPath("sh")
	if err != nil {
		t.Skip("no sh")
	}
	home := t.TempDir()
	dir := filepath.Join(t.TempDir(), "$HOME`touch pwned`;it's")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	bin := filepath.Join(dir, "onedroid")
	if err := os.WriteFile(bin, []byte("#!/bin/sh\necho \"ran $*\"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	c := exec.Command(sh, "-c", hookCommand(bin, "Stop"))
	c.Dir = home
	c.Env = []string{"PATH=" + os.Getenv("PATH"), "HOME=" + home}
	out, err := c.CombinedOutput()
	if err != nil || strings.TrimSpace(string(out)) != "ran hook claude Stop" {
		t.Fatalf("got %q, %v", out, err)
	}
	if _, err := os.Stat(filepath.Join(home, "pwned")); err == nil {
		t.Fatal("the backtick substitution ran")
	}
}
