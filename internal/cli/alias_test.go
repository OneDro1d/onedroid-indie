// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// The valor alias says once that it is now onedroid, but never where a hook or the background sync calls it: git
// and Claude Code hooks must stay silent, and installed hooks may still name valor (a review of #33).
func TestAliasQuiet(t *testing.T) {
	for _, c := range []struct {
		args  []string
		quiet bool
	}{
		{nil, true},
		{[]string{"hook", "claude", "PreToolUse"}, true},
		{[]string{"hook", "post-commit"}, true},
		{[]string{"sync", "--auto"}, true},
		{[]string{"sync"}, false},
		{[]string{"version"}, false},
		{[]string{"init", "--claude"}, false},
	} {
		if got := AliasQuiet(c.args); got != c.quiet {
			t.Errorf("AliasQuiet(%v) = %v", c.args, got)
		}
	}
	if !strings.Contains(AliasNote, "now `onedroid`") || !strings.HasPrefix(AliasNote, "valor: ") {
		t.Errorf("AliasNote = %q", AliasNote)
	}
}

// The real cmd/valor binary: the note on `valor version`, nothing at all from a hook.
func TestAliasBinary(t *testing.T) {
	bin := filepath.Join(t.TempDir(), "valor")
	if runtime.GOOS == "windows" {
		bin += ".exe"
	}
	if out, err := exec.Command("go", "build", "-o", bin, "../../cmd/valor").CombinedOutput(); err != nil {
		t.Fatalf("go build: %v\n%s", err, out)
	}
	t.Setenv("VALOR_HOME", filepath.Join(t.TempDir(), "vh"))
	t.Setenv("CLAUDE_CONFIG_DIR", t.TempDir())
	run := func(stdin string, args ...string) (string, string) {
		cmd := exec.Command(bin, args...)
		cmd.Env = os.Environ()
		cmd.Stdin = strings.NewReader(stdin)
		var o, e bytes.Buffer
		cmd.Stdout, cmd.Stderr = &o, &e
		cmd.Run()
		return o.String(), e.String()
	}
	out, errs := run("", "version")
	if !strings.HasPrefix(out, "onedroid ") || strings.Count(errs, "now `onedroid`") != 1 {
		t.Errorf("valor version: %q / %q", out, errs)
	}
	out, errs = run(`{"session_id":"alias-1","cwd":"/tmp"}`, "hook", "claude", "PreToolUse")
	if out != "" || errs != "" {
		t.Errorf("valor from a hook printed %q / %q", out, errs)
	}
}
