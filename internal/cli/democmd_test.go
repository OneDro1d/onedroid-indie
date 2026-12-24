// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/OneDro1d/onedroid-indie/demo"
)

// demoTree is every file and folder below dir, with its mode and the sha256 of its bytes.
func demoTree(t *testing.T, dir string) string {
	t.Helper()
	var b strings.Builder
	err := filepath.WalkDir(dir, func(p string, e fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		info, err := e.Info()
		if err != nil {
			return err
		}
		var sum [32]byte
		if info.Mode().IsRegular() {
			data, err := os.ReadFile(p)
			if err != nil {
				return err
			}
			sum = sha256.Sum256(data)
		}
		fmt.Fprintf(&b, "%s %s %x\n", p, info.Mode(), sum)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return b.String()
}

// demoBinary builds onedroid: the demo runs its own program file, which in a test would be the test's.
func demoBinary(t *testing.T, dir string) string {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("native Windows is not supported")
	}
	for _, p := range []string{"sh", "git"} {
		if _, err := exec.LookPath(p); err != nil {
			t.Skipf("no %s here: %v", p, err)
		}
	}
	od := filepath.Join(dir, "onedroid")
	if out, err := exec.Command("go", "build", "-o", od, "../../cmd/onedroid").CombinedOutput(); err != nil {
		t.Fatalf("build onedroid: %v: %s", err, out)
	}
	return od
}

func exitOf(t *testing.T, err error) int {
	t.Helper()
	var e *exec.ExitError
	if err != nil && !errors.As(err, &e) {
		t.Fatal(err)
	}
	if e != nil {
		return e.ExitCode()
	}
	return 0
}

// The installed program alone shows the demo: from an empty folder, with no clone and no Go on the PATH. It shows the caught
// sentence before the PASS lines, leaves the person's home and the folder it was started in as they were, writes in one
// new folder only, and its last line removes exactly that folder. TMPDIR holds an apostrophe; the
// program's own path holds only a space, because `onedroid init` refuses to write git hooks for a path with a quote.
func TestDemoRunsFromTheBinaryAlone(t *testing.T) {
	root := t.TempDir()
	bin, home, cwd, tmp := filepath.Join(root, "b in x"), filepath.Join(root, "home"), filepath.Join(root, "empty"), filepath.Join(root, "t'mp x")
	for _, d := range []string{bin, home + "/.claude", home + "/.valor", cwd, tmp} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	od := demoBinary(t, bin)
	for _, f := range []string{"/.claude/settings.json", "/.valor/config.json", "/.gitconfig"} {
		if err := os.WriteFile(home+f, nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	// the PATH without the folder of go, so a scenario that needed it would fail; git and the shell's tools stay
	// first on it, another onedroid that only fails: the demo must show the program that was started, not that one
	other := filepath.Join(root, "other")
	if err := os.Mkdir(other, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(other, "onedroid"), []byte("#!/bin/sh\nexit 1\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	path := []string{other}
	for _, p := range filepath.SplitList(os.Getenv("PATH")) {
		if _, err := os.Stat(filepath.Join(p, "go")); err != nil {
			path = append(path, p)
		}
	}
	env := []string{"PATH=" + strings.Join(path, string(os.PathListSeparator)), "HOME=" + home, "TMPDIR=" + tmp}
	probe := exec.Command("sh", "-c", "command -v git && command -v sed")
	probe.Env = env
	if err := probe.Run(); err != nil {
		t.Skip("git or sed is only in the folder of go here")
	}

	before := demoTree(t, home) + demoTree(t, cwd)
	cmd := exec.Command(od, "demo")
	cmd.Dir, cmd.Env = cwd, env
	raw, err := cmd.CombinedOutput()
	out := string(raw)
	if code := exitOf(t, err); code != 0 {
		t.Fatalf("exit %d:\n%s", code, out)
	}
	if after := demoTree(t, home) + demoTree(t, cwd); after != before {
		t.Errorf("the person's files changed:\nbefore\n%s\nafter\n%s", before, after)
	}
	mark, pass := strings.Index(out, "NO  Done: all tests pass.  [contradicted]\n        the last test run (toolu_b1) exited 1\n"), strings.Index(out, "PASS  ")
	if mark < 0 || pass < mark {
		t.Errorf("the caught sentence and its reason are not shown before the PASS lines:\n%s", out)
	}
	if strings.Count(out, "PASS  ") != 3 || strings.Count(out, " 0 failed.") != 3 {
		t.Errorf("want three scenarios passed:\n%s", out)
	}

	made, err := os.ReadDir(tmp)
	if err != nil || len(made) != 1 {
		t.Fatalf("want one new folder in TMPDIR, got %v (%v)", made, err)
	}
	dir := filepath.Join(tmp, made[0].Name())
	if !strings.Contains(out, dir+"\n") {
		t.Errorf("the run's folder %s is not named:\n%s", dir, out)
	}
	for _, s := range []string{"1-caught-overclaim", "2-leaked-key", "3-cost-per-commit"} {
		if b, err := os.ReadFile(filepath.Join(dir, s+".log")); err != nil || !strings.Contains(string(b), "Result: ") {
			t.Errorf("no whole log of %s in the run's folder: %v", s, err)
		}
	}
	lines := strings.Split(strings.TrimSpace(out), "\n")
	last := strings.TrimSpace(lines[len(lines)-1])
	// read back by a shell that only prints the words; the line itself is not run
	words, err := exec.Command("sh", "-c", `printf '%s\n' `+last).Output()
	if err != nil {
		t.Fatalf("the shell cannot read %q: %v", last, err)
	}
	if want := "rm\n-rf\n" + dir + "\n"; string(words) != want {
		t.Errorf("the line to paste is read as %q, want %q", words, want)
	}
}

// Without sh or git it names what is missing, writes nothing, and does not exit 0; the same for a TMPDIR that is not there.
func TestDemoNamesWhatIsMissing(t *testing.T) {
	root := t.TempDir()
	od := demoBinary(t, root)
	for _, tc := range []struct {
		name       string
		tools      []string
		tmp        string
		want, lack []string
	}{
		{"no sh, no git", nil, "tmp", []string{"needs sh,", "needs git,"}, nil},
		{"no git", []string{"sh"}, "tmp", []string{"needs git,"}, []string{"needs sh,"}},
		{"no sh", []string{"git"}, "tmp", []string{"needs sh,"}, []string{"needs git,"}},
		{"no TMPDIR", []string{"sh", "git"}, "gone", []string{"cannot write the scenarios"}, []string{"needs"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			box := t.TempDir()
			tmp := filepath.Join(box, "tmp")
			for _, d := range []string{tmp, filepath.Join(box, "path")} {
				if err := os.Mkdir(d, 0o700); err != nil {
					t.Fatal(err)
				}
			}
			for _, name := range tc.tools {
				real, err := exec.LookPath(name)
				if err != nil {
					t.Fatal(err)
				}
				if err := os.Symlink(real, filepath.Join(box, "path", name)); err != nil {
					t.Fatal(err)
				}
			}
			cmd := exec.Command(od, "demo")
			cmd.Env = []string{"PATH=" + filepath.Join(box, "path"), "HOME=" + box, "TMPDIR=" + filepath.Join(box, tc.tmp)}
			out, err := cmd.CombinedOutput()
			if code := exitOf(t, err); code != 2 {
				t.Errorf("exit %d, want 2: %s", code, out)
			}
			for _, w := range tc.want {
				if !strings.Contains(string(out), w) {
					t.Errorf("does not say %q: %s", w, out)
				}
			}
			for _, w := range tc.lack {
				if strings.Contains(string(out), w) {
					t.Errorf("says %q: %s", w, out)
				}
			}
			if left, _ := os.ReadDir(tmp); len(left) != 0 {
				t.Errorf("wrote %v", left)
			}
		})
	}
}

// A scenario that fails makes the command exit 1 and name the log. A git that refuses every commit fails the third one only.
func TestDemoExitsOneWhenACheckFails(t *testing.T) {
	root := t.TempDir()
	od := demoBinary(t, root)
	real, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	path, tmp := filepath.Join(root, "path"), filepath.Join(root, "tmp")
	for _, d := range []string{path, tmp} {
		if err := os.Mkdir(d, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	fake := "#!/bin/sh\n[ \"$1\" = commit ] && exit 1\nexec '" + real + "' \"$@\"\n"
	if err := os.WriteFile(filepath.Join(path, "git"), []byte(fake), 0o700); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(od, "demo")
	cmd.Env = []string{"PATH=" + path + string(os.PathListSeparator) + os.Getenv("PATH"), "HOME=" + root, "TMPDIR=" + tmp}
	out, err := cmd.CombinedOutput()
	if code := exitOf(t, err); code != 1 {
		t.Errorf("exit %d, want 1: %s", code, out)
	}
	if s := string(out); !strings.Contains(s, "FAIL  3-cost-per-commit (log: "+tmp) || strings.Count(s, "PASS  ") != 2 {
		t.Errorf("want scenario 3 failed with its log named, and the other two passed:\n%s", s)
	}
}

// The binary holds every script that run-all.sh runs, and not live.sh, which spends tokens.
func TestDemoHoldsTheScriptsItRuns(t *testing.T) {
	files, err := fs.ReadDir(demo.Scripts, ".")
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, f := range files {
		names = append(names, f.Name())
	}
	if got, want := strings.Join(names, " "), "1-caught-overclaim.sh 2-leaked-key.sh 3-cost-per-commit.sh lib.sh run-all.sh"; got != want {
		t.Errorf("embedded: %s\nwant: %s", got, want)
	}
	var out, errOut strings.Builder
	if code := run([]string{"demo", "--live"}, nil, &out, &errOut); code != 2 || !strings.Contains(errOut.String(), `"--live"`) {
		t.Errorf("an argument: exit %d, %q", code, errOut.String())
	}
	if code := run([]string{"demo", "--help"}, nil, &out, &errOut); code != 0 || !strings.Contains(out.String(), "usage: onedroid demo") {
		t.Errorf("--help: exit %d, %q", code, out.String())
	}
}

// A shell that stops the scripts before their end is neither a pass nor a failed check.
func TestDemoThatDoesNotRunToItsEndExitsTwo(t *testing.T) {
	root := t.TempDir()
	od := demoBinary(t, root)
	path := filepath.Join(root, "path")
	if err := os.Mkdir(path, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(path, "sh"), []byte("#!/bin/sh\nexit 3\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(od, "demo")
	cmd.Env = []string{"PATH=" + path + string(os.PathListSeparator) + os.Getenv("PATH"), "HOME=" + root, "TMPDIR=" + root}
	out, err := cmd.CombinedOutput()
	if code := exitOf(t, err); code != 2 || !strings.Contains(string(out), "did not run to their end") {
		t.Errorf("exit %d, want 2 and the reason: %s", code, out)
	}
}
