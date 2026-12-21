// SPDX-License-Identifier: Apache-2.0

package witnesson

import (
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// On Windows, Claude Code runs a Bash command in Git Bash: `cd /c/r` is C:\r, as submittedFile reads a claims file
// (internal/recorder/claimsubmit.go). Set goos so the Windows reading is tested on every system.
func TestCommandDirsReadsGitBashFoldersOnWindows(t *testing.T) {
	old := goos
	goos = "windows"
	t.Cleanup(func() { goos = old })
	cr := filepath.Clean("C:/r")
	cases := []struct {
		name, cmd, cwd string
		want           []string
	}{
		{"cd /c/x", `cd /c/r && git push`, "", []string{cr}},
		{"git -C /c/x", `git -C /c/r push origin main`, "", []string{cr}},
		{"git -C after a cd", `cd /c/r && git -C s push`, "", []string{filepath.Join(cr, "s")}},
		{"a Git Bash folder of its own stays as written", `cd /tmp && git push`, "", []string{filepath.Clean("/tmp")}},
		{"a backslash path is not read (Bash would eat it)", `cd C:\r && git push`, "", []string{""}},
		// Windows short names (RUNNER~1): Bash expands ~ only at the start of a word
		{"a ~ inside a folder name is literal", `cd /c/Users/RUNNER~1/r && git push`, "", []string{filepath.Clean("C:/Users/RUNNER~1/r")}},
	}
	for _, c := range cases {
		got := CommandDirs(c.cmd, c.cwd)
		if strings.Join(got, "|") != strings.Join(c.want, "|") {
			t.Errorf("%s: CommandDirs(%q, %q) = %q, want %q", c.name, c.cmd, c.cwd, got, c.want)
		}
	}
	// and elsewhere nothing changes: /c/r is a folder named c (only checkable where / starts an absolute path)
	if runtime.GOOS != "windows" {
		goos = "linux"
		if got := CommandDirs(`cd /c/r && git push`, ""); strings.Join(got, "|") != filepath.Clean("/c/r") {
			t.Errorf("linux: %q", got)
		}
	}
}

// A ~ that does not start the folder is part of its name, on every system; only a leading ~ is Bash's home.
func TestCommandDirsKeepsATildeInsideAName(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Unix folders")
	}
	for cmd, want := range map[string]string{
		`cd /a/RUNNER~1/r && git push`: "/a/RUNNER~1/r",
		`git -C /a/b~2 push`:           "/a/b~2",
		`cd ~/r && git push`:           "/w",
		`cd ~ && git push`:             "/w",
	} {
		if got := CommandDirs(cmd, "/w"); strings.Join(got, "|") != want {
			t.Errorf("CommandDirs(%q) = %q, want %q", cmd, got, want)
		}
	}
}
