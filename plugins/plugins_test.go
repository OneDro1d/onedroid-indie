// SPDX-License-Identifier: Apache-2.0

package plugins

import (
	"bytes"
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"testing/fstest"
)

func TestTreeHoldsTheRunPath(t *testing.T) {
	tree := Tree()
	for _, name := range []string{
		".claude-plugin/plugin.json", "hooks/hooks.json", "skills/run/SKILL.md",
		"agents/lister.md", "agents/ranker.md", "agents/splitter.md", "agents/prover.md", "agents/disprover.md", "agents/holdout.md",
		"agents/breaker.md", "agents/reviser.md",
		"toolkit/plugin_launch.py", "toolkit/cli.py", "toolkit/pyz_main.py", "toolkit/build_pyz.py",
		"prompts/prove.md", "prompts/disprove.md", "prompts/preamble.md", "schemas/answer.schema.json",
		"toolkit/prompts/prove.md",
	} {
		if _, err := fs.Stat(tree, name); err != nil {
			t.Errorf("the embedded plugin lacks %s: %v", name, err)
		}
	}
	// What build_pyz packs must all be there: the launcher builds the one-file tool from them.
	if err := fs.WalkDir(tree, ".", func(p string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() && strings.Contains(p, "/tests/") {
			t.Errorf("a test file is embedded: %s", p)
		}
		return err
	}); err != nil {
		t.Fatal(err)
	}
	var manifest struct {
		Name   string `json:"name"`
		Author struct {
			Name string `json:"name"`
		} `json:"author"`
		Repository string `json:"repository"`
	}
	b, err := fs.ReadFile(tree, ".claude-plugin/plugin.json")
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(b, &manifest); err != nil {
		t.Fatal(err)
	}
	if manifest.Name != Name || manifest.Author.Name != "OneDroid" || manifest.Repository != "https://github.com/OneDro1d/onedroid-indie" {
		t.Errorf("plugin.json = %+v", manifest)
	}
}

func TestInstallWritesTheTreeAndTheStampLast(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "argus-claims-1.2.3")
	written, err := Install(dir, "1.2.3")
	if err != nil || !written {
		t.Fatalf("Install = %v, %v", written, err)
	}
	err = fs.WalkDir(Tree(), ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		info, serr := os.Stat(filepath.Join(dir, filepath.FromSlash(p)))
		if serr != nil {
			t.Errorf("%s: %v", p, serr)
			return nil
		}
		if runtime.GOOS != "windows" {
			want := os.FileMode(0o644)
			if d.IsDir() {
				want = 0o755
			}
			if info.Mode().Perm() != want {
				t.Errorf("%s has mode %v, want %v", p, info.Mode().Perm(), want)
			}
		}
		if !d.IsDir() {
			got, _ := os.ReadFile(filepath.Join(dir, filepath.FromSlash(p)))
			want, _ := fs.ReadFile(Tree(), p)
			if !bytes.Equal(got, want) {
				t.Errorf("%s differs from the embedded copy", p)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	stamp, err := os.ReadFile(filepath.Join(dir, StampName))
	if err != nil || !strings.HasPrefix(string(stamp), "onedroid 1.2.3\nsha256 ") {
		t.Fatalf("stamp = %q, %v", stamp, err)
	}
}

func TestSameVersionIsNotWrittenTwice(t *testing.T) {
	dir := t.TempDir()
	if w, err := Install(dir, "v1"); err != nil || !w {
		t.Fatalf("first Install = %v, %v", w, err)
	}
	marker := filepath.Join(dir, "toolkit", "cli.py")
	if err := os.WriteFile(marker, []byte("changed by hand"), 0o644); err != nil {
		t.Fatal(err)
	}
	if w, err := Install(dir, "v1"); err != nil || w {
		t.Fatalf("second Install = %v, %v; want it to leave the folder alone", w, err)
	}
	if b, _ := os.ReadFile(marker); string(b) != "changed by hand" {
		t.Error("a folder that holds this version was rewritten")
	}
	// another version, with the stamp in place, is written again
	if w, err := Install(dir, "v2"); err != nil || !w {
		t.Fatalf("Install of v2 = %v, %v", w, err)
	}
	if b, _ := os.ReadFile(marker); string(b) == "changed by hand" {
		t.Error("a new version was not written")
	}
}

func TestAHalfWrittenFolderIsWrittenAgain(t *testing.T) {
	dir := t.TempDir()
	if _, err := Install(dir, "v1"); err != nil {
		t.Fatal(err)
	}
	// a run that stopped before the stamp: no stamp, one file missing
	if err := os.Remove(filepath.Join(dir, StampName)); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(dir, "hooks", "hooks.json")); err != nil {
		t.Fatal(err)
	}
	if w, err := Install(dir, "v1"); err != nil || !w {
		t.Fatalf("Install = %v, %v", w, err)
	}
	if _, err := os.Stat(filepath.Join(dir, "hooks", "hooks.json")); err != nil {
		t.Error(err)
	}
}

func TestAStampFromAnotherTreeDoesNotCount(t *testing.T) {
	a := fstest.MapFS{"x.txt": {Data: []byte("one")}}
	b := fstest.MapFS{"x.txt": {Data: []byte("two")}}
	dir := t.TempDir()
	if w, err := Extract(a, dir, "same"); err != nil || !w {
		t.Fatalf("Extract a = %v, %v", w, err)
	}
	if w, err := Extract(b, dir, "same"); err != nil || !w {
		t.Fatalf("Extract b = %v, %v; the same version text with other bytes must be written", w, err)
	}
	if got, _ := os.ReadFile(filepath.Join(dir, "x.txt")); string(got) != "two" {
		t.Errorf("x.txt = %q", got)
	}
}

func TestSafeJoinRefusesWhatLeavesTheFolder(t *testing.T) {
	root := filepath.Join(t.TempDir(), "plugin")
	for _, bad := range []string{"", ".", "../x", "a/../../x", "/etc/passwd", `..\x`, `a\b`, "a/./b", "a//b", "x\x00y"} {
		if got, err := safeJoin(root, bad); err == nil {
			t.Errorf("safeJoin(%q) = %q, want an error", bad, got)
		}
	}
	if got, err := safeJoin(root, "a/b.txt"); err != nil || got != filepath.Join(root, "a", "b.txt") {
		t.Errorf("safeJoin(a/b.txt) = %q, %v", got, err)
	}
}

func TestASymlinkInTheWayIsRefused(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symbolic links need privileges on Windows")
	}
	outside := t.TempDir()
	dir := t.TempDir()
	if err := os.Symlink(outside, filepath.Join(dir, "agents")); err != nil {
		t.Fatal(err)
	}
	if _, err := Install(dir, "v1"); err == nil {
		t.Fatal("Install wrote through a linked folder")
	}
	if entries, _ := os.ReadDir(outside); len(entries) != 0 {
		t.Errorf("something was written outside the folder: %v", entries)
	}
	if _, err := os.Stat(filepath.Join(dir, StampName)); err == nil {
		t.Error("a stamp was written after a refusal")
	}

	// a file that is a link: replaced by a regular file, never written through
	dir2 := t.TempDir()
	target := filepath.Join(outside, "victim")
	if err := os.WriteFile(target, []byte("keep"), 0o644); err != nil {
		t.Fatal(err)
	}
	fsys := fstest.MapFS{"f.txt": {Data: []byte("new")}}
	if err := os.Symlink(target, filepath.Join(dir2, "f.txt")); err != nil {
		t.Fatal(err)
	}
	if _, err := Extract(fsys, dir2, "v1"); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(target); string(b) != "keep" {
		t.Errorf("a linked file was written through: %q", b)
	}
	if b, _ := os.ReadFile(filepath.Join(dir2, "f.txt")); string(b) != "new" {
		t.Errorf("f.txt = %q", b)
	}
}

func TestAFileWhereAFolderGoesIsRefused(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "agents"), []byte("a file"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Install(dir, "v1"); err == nil {
		t.Fatal("Install replaced a file with a folder")
	}
}

func TestNoFolderIsAnError(t *testing.T) {
	if _, err := Install("  ", "v1"); err == nil {
		t.Fatal("Install with no folder succeeded")
	}
}
