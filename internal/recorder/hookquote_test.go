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
		t.Skip("the Windows form: TestHookCommandOnWindows")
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

// On Windows the command runs in Git Bash, which takes the backslashes of an unquoted path away: the path has none, it is still
// known as the kit's, and the shell gets it as one word. Where nothing needs quotes there are none, for PowerShell.
func TestHookCommandOnWindows(t *testing.T) {
	for _, c := range []struct{ bin, want, back string }{
		{`C:\Tools\onedroid.exe`, `C:/Tools/onedroid.exe hook claude Stop`, `C:/Tools/onedroid.exe`},
		{`C:\Users\RUNNER~1\Temp\x_1.2-b\onedroid.exe`, `C:/Users/RUNNER~1/Temp/x_1.2-b/onedroid.exe hook claude Stop`, `C:/Users/RUNNER~1/Temp/x_1.2-b/onedroid.exe`},
		{`C:\Program Files\onedroid.exe`, `'C:/Program Files/onedroid.exe' hook claude Stop`, `C:/Program Files/onedroid.exe`},
		{`C:\it's\$HOME\onedroid.exe`, `'C:/it'\''s/$HOME/onedroid.exe' hook claude Stop`, `C:/it's/$HOME/onedroid.exe`},
		{`C:\a;b&c(d)\onedroid.exe`, `'C:/a;b&c(d)/onedroid.exe' hook claude Stop`, `C:/a;b&c(d)/onedroid.exe`},
		{`\\server\share\onedroid.exe`, `//server/share/onedroid.exe hook claude Stop`, `//server/share/onedroid.exe`},
	} {
		got := hookCommandOn("windows", c.bin, "Stop")
		if got != c.want {
			t.Errorf("hookCommandOn(%q) = %s, want %s", c.bin, got, c.want)
		}
		if !reOurs.MatchString(got) {
			t.Errorf("not recognised as the kit's hook: %s", got)
		}
		if b := hookBinary(got, "Stop"); b != c.back {
			t.Errorf("hookBinary(%s) = %q, want %q", got, b, c.back)
		}
		sh, err := exec.LookPath("sh")
		if err != nil {
			continue
		}
		// what the shell makes of it: the words, one a line
		out, err := exec.Command(sh, "-c", `printf '%s\n' `+got).Output()
		if want := c.back + "\nhook\nclaude\nStop\n"; err != nil || string(out) != want {
			t.Errorf("the shell reads %s as %q (%v), want %q", got, out, err, want)
		}
	}
}
