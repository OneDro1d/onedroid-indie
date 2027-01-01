// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"os"
	"path/filepath"
	"strings"
)

// citedfile.go — a row names a file by its path from the repository's top folder, as the skill asks. The agent's shell may
// stand in a folder below it, left there by an earlier cd, so a file that is not found from where it stands is looked for
// from the top folder too.

// citedFrom is the folder that a file pointer is read from, and the path to read there: dir, unless dir has no such file or
// line and the top folder of dir's repository has it.
func citedFrom(dir, p string, line int) (from, path string) {
	if !notThere(fileLine(dir, p, line)) {
		return dir, p
	}
	top := topFolder(dir)
	if top == "" {
		return dir, p
	}
	path = p
	if up := filepath.ToSlash(p); up == ".." || strings.HasPrefix(up, "../") { // meant from dir, and may stay in the repository
		path = filepath.Join(dir, p)
	}
	if got := fileLine(top, path, line); notThere(got) || strings.HasPrefix(got, "not read: ") {
		return dir, p
	}
	return top, path
}

// notThere: this answer of fileLine says that the folder holds no such file or line, or that the path leads out of it.
func notThere(got string) bool {
	return strings.HasPrefix(got, "file not found here: ") || strings.Contains(got, " line(s), no line ") ||
		strings.HasPrefix(got, "not read: ") && strings.Contains(got, " is not a path inside ")
}

// topFolder is the top folder of the repository that dir is below; "" when dir is one itself or is in none. The home folder
// does not count, though some keep it in git: from a folder without a repository of its own, a row could then lead to
// anything in it.
func topFolder(dir string) string {
	abs, err := filepath.Abs(dir)
	if dir == "" || err != nil {
		return ""
	}
	home, _ := os.UserHomeDir()
	for d := abs; ; d = filepath.Dir(d) {
		if _, err := os.Stat(filepath.Join(d, ".git")); err == nil {
			if d == abs || home != "" && d == filepath.Clean(home) {
				return ""
			}
			return d
		}
		if d == filepath.Dir(d) {
			return ""
		}
	}
}

// otherOfThatName says that the repository's top folder has a file by this path too, with another line there, when the row
// was read from dir: "" otherwise.
func otherOfThatName(dir, p string, line int) string {
	top := topFolder(dir)
	if top == "" || filepath.IsAbs(p) {
		return ""
	}
	got := fileLine(top, p, line)
	if notThere(got) || strings.HasPrefix(got, "not read: ") {
		return ""
	}
	if _, here, _ := strings.Cut(fileLine(dir, p, line), ": "); strings.HasSuffix(got, ": "+here) {
		return ""
	}
	return "; the repository's top folder has another " + p
}
