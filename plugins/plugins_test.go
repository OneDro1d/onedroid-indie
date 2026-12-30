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

// A folder that holds this version is left alone, so that a running session's plugin is not rewritten under it.
func TestSameVersionIsNotWrittenTwice(t *testing.T) {
	dir := t.TempDir()
	if w, err := Install(dir, "v1"); err != nil || !w {
		t.Fatalf("first Install = %v, %v", w, err)
	}
	before := map[string]os.FileInfo{}
	each := func(fn func(p string, info os.FileInfo)) {
		filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
			if info, ierr := d.Info(); err == nil && ierr == nil && !d.IsDir() {
				fn(p, info)
			}
			return err
		})
	}
	each(func(p string, info os.FileInfo) { before[p] = info })
	if w, err := Install(dir, "v1"); err != nil || w {
		t.Fatalf("second Install = %v, %v; want it to leave the folder alone", w, err)
	}
	n := 0
	each(func(p string, info os.FileInfo) {
		if n++; !os.SameFile(before[p], info) {
			t.Errorf("%s was written again", p)
		}
	})
	if n != len(before) || n < 20 {
		t.Errorf("%d files, %d before", n, len(before))
	}
	// one file changed: that one is written, no other
	changed := filepath.Join(dir, "toolkit", "cli.py")
	if err := os.WriteFile(changed, []byte("changed by hand"), 0o644); err != nil {
		t.Fatal(err)
	}
	if w, err := Install(dir, "v1"); err != nil || !w {
		t.Fatalf("Install over a changed file = %v, %v", w, err)
	}
	each(func(p string, info os.FileInfo) {
		if os.SameFile(before[p], info) == (p == changed) {
			t.Errorf("%s: written again %v", p, p != changed)
		}
	})
	// another version, with the stamp in place, gets its own stamp
	if w, err := Install(dir, "v2"); err != nil || !w {
		t.Fatalf("Install of v2 = %v, %v", w, err)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, StampName)); !strings.HasPrefix(string(b), "onedroid v2\n") {
		t.Errorf("stamp = %q", b)
	}
}

// sameAsTree fails unless dir holds the embedded files, the stamp, and what allowed names, and nothing else.
func sameAsTree(t *testing.T, label, dir string, allowed ...string) {
	t.Helper()
	want := map[string]bool{StampName: true}
	for _, a := range allowed {
		want[a] = true
	}
	files, _ := listFiles(Tree())
	for _, f := range files {
		want[f] = true
		b, _ := fs.ReadFile(Tree(), f)
		p := filepath.Join(dir, filepath.FromSlash(f))
		info, err := os.Lstat(p)
		if err != nil || !info.Mode().IsRegular() || runtime.GOOS != "windows" && info.Mode().Perm()&0o022 != 0 {
			t.Errorf("%s: %s: %v %v", label, f, info, err)
			continue
		}
		if got, _ := os.ReadFile(p); !bytes.Equal(got, b) {
			t.Errorf("%s: %s is not the embedded file", label, f)
		}
	}
	filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			t.Fatal(err)
		}
		rel, _ := filepath.Rel(dir, p)
		if rel = filepath.ToSlash(rel); d.IsDir() {
			if info, _ := d.Info(); runtime.GOOS != "windows" && info.Mode().Perm()&0o022 != 0 {
				t.Errorf("%s: others may write to the folder %s", label, rel)
			}
			for f := range want {
				if rel == "." || strings.HasPrefix(f, rel+"/") {
					return nil
				}
			}
		}
		if !want[rel] {
			t.Errorf("%s: %s is still there", label, rel)
		}
		return nil
	})
}

// The stamp is right, and the folder does not hold what it says: it is put right, and nothing is written outside it.
func TestAFolderThatDiffersIsPutRight(t *testing.T) {
	outside := t.TempDir()
	victim := filepath.Join(outside, "victim.py")
	for label, change := range map[string]func(p func(string) string) error{
		"a file changed": func(p func(string) string) error {
			b, _ := os.ReadFile(p("toolkit/cli.py"))
			b[0] ^= 1 // of the same size
			return os.WriteFile(p("toolkit/cli.py"), b, 0o644)
		},
		"a file gone": func(p func(string) string) error { return os.Remove(p("hooks/hooks.json")) },
		"a module of the standard library's name": func(p func(string) string) error {
			return os.WriteFile(p("toolkit/json.py"), []byte("print(1)"), 0o644)
		},
		"a folder of bytecode": func(p func(string) string) error {
			os.Mkdir(p("toolkit/__pycache__"), 0o755)
			return os.WriteFile(p("toolkit/__pycache__/cli.cpython-314.pyc"), []byte("x"), 0o644)
		},
		"an agent more":                          func(p func(string) string) error { return os.WriteFile(p("agents/more.md"), []byte("x"), 0o644) },
		"a folder more at the top":               func(p func(string) string) error { return os.MkdirAll(p("commands/x"), 0o755) },
		"a folder named as a file being written": func(p func(string) string) error { return os.Mkdir(p("toolkit/.cli.py.1.tmp"), 0o755) },
		"a link to a file outside":               func(p func(string) string) error { return os.Symlink(victim, p("toolkit/more.py")) },
		"a link to a folder outside":             func(p func(string) string) error { return os.Symlink(outside, p("toolkit/more")) },
		"a file replaced by a link to the same bytes": func(p func(string) string) error {
			b, _ := os.ReadFile(p("toolkit/cli.py"))
			os.WriteFile(filepath.Join(outside, "same"), b, 0o644)
			os.Remove(p("toolkit/cli.py"))
			return os.Symlink(filepath.Join(outside, "same"), p("toolkit/cli.py"))
		},
		"a file others may write":   func(p func(string) string) error { return os.Chmod(p("toolkit/cli.py"), 0o666) },
		"a folder others may write": func(p func(string) string) error { return os.Chmod(p("toolkit"), 0o777) },
	} {
		if runtime.GOOS == "windows" && (strings.Contains(label, "link") || strings.Contains(label, "others may")) {
			continue
		}
		if err := os.WriteFile(victim, []byte("keep"), 0o644); err != nil {
			t.Fatal(err)
		}
		dir := t.TempDir()
		if _, err := Install(dir, "v1"); err != nil {
			t.Fatal(err)
		}
		if err := change(func(rel string) string { return filepath.Join(dir, filepath.FromSlash(rel)) }); err != nil {
			t.Fatalf("%s: %v", label, err)
		}
		if w, err := Install(dir, "v1"); err != nil || !w && label != "a folder others may write" {
			t.Errorf("%s: Install = %v, %v", label, w, err)
		}
		sameAsTree(t, label, dir)
		if b, _ := os.ReadFile(victim); string(b) != "keep" {
			t.Errorf("%s: a file outside the folder was changed: %q", label, b)
		}
	}
}

// Audits that start at once share the folder: what one is writing, another does not remove.
func TestInstallsAtOnceDoNotDisturbEachOther(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "plugin")
	const temp = "toolkit/.cli.py.123.tmp"
	if err := os.MkdirAll(filepath.Join(dir, "toolkit"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, filepath.FromSlash(temp)), []byte("half"), 0o600); err != nil {
		t.Fatal(err)
	}
	errs := make(chan error, 8)
	for i := 0; i < cap(errs); i++ {
		go func() { _, err := Install(dir, "v1"); errs <- err }()
	}
	for i := 0; i < cap(errs); i++ {
		if err := <-errs; err != nil {
			t.Error(err)
		}
	}
	sameAsTree(t, "8 at once", dir, temp)
}

// A start removes the stamp of another version, also the one that another start has just written: that one is done then.
func TestAStampThatAnotherStartRemovesIsNoError(t *testing.T) {
	tree, dir := fstest.MapFS{"x.txt": {Data: []byte("one")}}, t.TempDir()
	stop, gone := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(gone)
		for {
			select {
			case <-stop:
				return
			default:
				os.Remove(filepath.Join(dir, StampName))
			}
		}
	}()
	for i := 0; i < 200 && !t.Failed(); i++ {
		if _, err := Extract(tree, dir, "v1"); err != nil {
			t.Error(err)
		}
	}
	close(stop)
	<-gone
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

// The plugin's folder itself may not be a link: what the binary does not hold is removed there, and behind a link that is
// somebody's own folder. A link above it, such as a moved ~/.valor, is fine.
func TestALinkInPlaceOfTheFolderIsRefused(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symbolic links need privileges on Windows")
	}
	for _, stamped := range []bool{false, true} {
		outside := t.TempDir()
		if stamped {
			if _, err := Install(outside, "v1"); err != nil {
				t.Fatal(err)
			}
		}
		if err := os.WriteFile(filepath.Join(outside, "mine.txt"), []byte("mine"), 0o600); err != nil {
			t.Fatal(err)
		}
		before, _ := os.ReadDir(outside)
		link := filepath.Join(t.TempDir(), "plugin")
		if err := os.Symlink(outside, link); err != nil {
			t.Fatal(err)
		}
		if w, err := Install(link, "v1"); w || err == nil || !strings.Contains(err.Error(), link) {
			t.Errorf("stamped %v: Install = %v, %v; want an error that names the link", stamped, w, err)
		}
		if after, _ := os.ReadDir(outside); len(after) != len(before) {
			t.Errorf("stamped %v: the folder behind the link changed: %v, before %v", stamped, after, before)
		}
	}
	moved := filepath.Join(t.TempDir(), "valor")
	if err := os.Symlink(t.TempDir(), moved); err != nil {
		t.Fatal(err)
	}
	if _, err := Install(filepath.Join(moved, "plugin"), "v1"); err != nil {
		t.Fatal(err)
	}
	sameAsTree(t, "below a link", filepath.Join(moved, "plugin"))
}

// A folder where a file goes is not removed: the error names it and says what to do.
func TestAFolderWhereAFileGoesIsNamed(t *testing.T) {
	for _, name := range []string{"toolkit/cli.py", StampName} {
		dir := t.TempDir()
		p := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Join(p, "x"), 0o755); err != nil {
			t.Fatal(err)
		}
		if _, err := Install(dir, "v1"); err == nil || !strings.Contains(err.Error(), p+" is a folder where a file goes: remove it") {
			t.Errorf("%s: %v", name, err)
		}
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
