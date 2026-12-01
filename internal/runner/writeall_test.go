// SPDX-License-Identifier: Apache-2.0

package runner

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// A setup path is a relative, slash-separated path inside the throwaway repository. Anything
// else is refused before a byte is written (a review of #21: an absolute path landed
// inside the repo as ws/<path> instead of being refused, and "..x" was refused as if it escaped).
func TestWriteAllRefusesPathsOutsideTheRepo(t *testing.T) {
	bad := []string{
		"/etc/passwd-x",
		"/abs/dir/file",
		"../escape",
		"a/../../escape",
		"..",
		".",
		"",
		"a/",
		"a//b",
		"./a",
		"a/./b",
		"a/../b",
		`a\b`,
		`..\escape`,
		"C:/x",
		"c:x",
	}
	for _, n := range bad {
		root := t.TempDir()
		err := writeAll(root, map[string]string{n: "x"})
		if err == nil || !strings.Contains(err.Error(), "outside the repository") {
			t.Errorf("writeAll(%q) = %v, want an 'outside the repository' refusal", n, err)
		}
		if ents, _ := os.ReadDir(root); len(ents) != 0 {
			t.Errorf("writeAll(%q) wrote %d entries into the repo before refusing", n, len(ents))
		}
	}
}

func TestWriteAllAcceptsNamesThatOnlyLookLikeDots(t *testing.T) {
	good := map[string]string{
		"..x":             "1",
		"a/..b":           "2",
		"...":             "3",
		".hidden":         "4",
		"dir/sub/f.go":    "5",
		"tests/x_test.sh": "6",
	}
	if runtime.GOOS == "windows" {
		delete(good, "...") // the folder itself there: refused, TestInsideRepoOnWindows
	}
	root := t.TempDir()
	if err := writeAll(root, good); err != nil {
		t.Fatalf("writeAll: %v", err)
	}
	for n, want := range good {
		b, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(n)))
		if err != nil || string(b) != want {
			t.Errorf("%q: got %q, %v; want %q", n, b, err, want)
		}
	}
}

// One bad name refuses the whole set: nothing is written, not even the good names sorted first.
func TestWriteAllRefusesTheWholeSetUpFront(t *testing.T) {
	root := t.TempDir()
	err := writeAll(root, map[string]string{"a.txt": "x", "/zz": "y"})
	if err == nil {
		t.Fatal("writeAll accepted an absolute path")
	}
	if ents, _ := os.ReadDir(root); len(ents) != 0 {
		t.Errorf("wrote %d entries before refusing", len(ents))
	}
}

// On Windows "..." and ".. " name the folder itself or the one above it, and "a. " is "a": refused there, ordinary elsewhere.
func TestInsideRepoOnWindows(t *testing.T) {
	for _, n := range []string{"...", ".. /x", "a/.. /x", "a. ", "a.", "dir./f", "x /f", "a/..."} {
		if insideRepoOn("windows", n) {
			t.Errorf("insideRepoOn(windows, %q) accepts it", n)
		}
		if !insideRepoOn("linux", n) {
			t.Errorf("insideRepoOn(linux, %q) refuses it", n)
		}
	}
	for _, n := range []string{"..x", "a/..b", ".hidden", "dir/sub/f.go", "a.b"} {
		if !insideRepoOn("windows", n) {
			t.Errorf("insideRepoOn(windows, %q) refuses it", n)
		}
	}
}
