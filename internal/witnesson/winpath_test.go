// SPDX-License-Identifier: Apache-2.0

package witnesson

import (
	"path/filepath"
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
	}
	for _, c := range cases {
		got := CommandDirs(c.cmd, c.cwd)
		if strings.Join(got, "|") != strings.Join(c.want, "|") {
			t.Errorf("%s: CommandDirs(%q, %q) = %q, want %q", c.name, c.cmd, c.cwd, got, c.want)
		}
	}
	// and elsewhere nothing changes: /c/r is a folder named c
	goos = "linux"
	if got := CommandDirs(`cd /c/r && git push`, ""); strings.Join(got, "|") != filepath.Clean("/c/r") {
		t.Errorf("linux: %q", got)
	}
}
