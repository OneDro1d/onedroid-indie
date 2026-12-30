// SPDX-License-Identifier: Apache-2.0

package checkpoint

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

// The checkpoint is made in a git folder of the kit's own. These tests hold it to what git itself makes of the same
// worktree: each kind of repository, and each setting that decides which files are taken and how.

// held is what the checkpoint holds of a path, as git reads it from the repository; "" when it holds none.
func held(t *testing.T, dir string, cp *Checkpoint, path string) string {
	t.Helper()
	cmd := exec.Command("git", "cat-file", "blob", cp.Ref+":"+path)
	cmd.Dir = dir
	out, err := cmd.Output()
	if err != nil {
		return ""
	}
	return string(out)
}

func TestEveryKindOfRepositoryGetsItsCheckpoint(t *testing.T) {
	for _, r := range []struct {
		name string
		init []string
		set  func(t *testing.T, d string) string // returns the worktree to use
	}{
		{"sha256", []string{"--object-format=sha256"}, nil},
		{"reftable", []string{"--ref-format=reftable"}, nil},
		{"split index", nil, func(t *testing.T, d string) string {
			git(t, d, "update-index", "--split-index")
			write(t, filepath.Join(d, "split.txt"), "in the second part\n")
			git(t, d, "-c", "core.splitIndex=true", "add", "split.txt")
			if m, _ := filepath.Glob(filepath.Join(d, ".git", "sharedindex.*")); len(m) == 0 {
				t.Fatal("the index is not split")
			}
			return d
		}},
		{"sparse index", nil, func(t *testing.T, d string) string {
			git(t, d, "sparse-checkout", "set", "--cone", "--sparse-index", "none")
			return d
		}},
		{"a folder with glob signs", nil, func(t *testing.T, d string) string {
			if runtime.GOOS == "windows" {
				t.Skip("no such names on Windows")
			}
			to := filepath.Join(filepath.Dir(d), "[a]*?")
			must(t, os.Rename(d, to))
			git(t, to, "update-index", "--split-index")
			return to
		}},
	} {
		t.Run(r.name, func(t *testing.T) {
			isolate(t)
			d := filepath.Join(t.TempDir(), "r")
			must(t, os.Mkdir(d, 0o755))
			cmd := exec.Command("git", append([]string{"init", "-q"}, r.init...)...)
			cmd.Dir = d
			if out, err := cmd.CombinedOutput(); err != nil {
				t.Skipf("this git cannot make one: %s", out)
			}
			write(t, filepath.Join(d, "a.txt"), "one\n")
			write(t, filepath.Join(d, "dir", "b.txt"), "b\n")
			git(t, d, "add", "-A")
			git(t, d, "commit", "-qm", "one")
			if r.set != nil {
				d = r.set(t, d)
			}
			write(t, filepath.Join(d, "a.txt"), "two\n")
			write(t, filepath.Join(d, "new.txt"), "new\n")
			for n := 0; n < 2; n++ {
				cp, err := Take(kitHome, d, sess, time.Now(), Default)
				if err != nil && r.name == "reftable" && runtime.GOOS == "windows" {
					t.Skip(err) // no right to make links
				}
				must(t, err)
				if cp.N != n {
					t.Errorf("number %d, want %d", cp.N, n)
				}
				for p, want := range map[string]string{"a.txt": "two\n", "new.txt": "new\n", "dir/b.txt": "b\n"} {
					if got := held(t, d, cp, p); got != want {
						t.Errorf("%s: %q, want %q", p, got, want)
					}
				}
				if parent := git(t, d, "rev-parse", cp.Ref+"^"); parent != git(t, d, "rev-parse", "HEAD") {
					t.Errorf("the parent is %s, not HEAD", parent)
				}
				write(t, filepath.Join(d, "a.txt"), "three\n")
				if _, err := Restore(kitHome, cp, filepath.Join(d, "a.txt"), time.Now()); err != nil {
					t.Error(err)
				}
				if got := read(t, filepath.Join(d, "a.txt")); got != "two\n" {
					t.Errorf("restored %q", got)
				}
			}
			git(t, d, "fsck", "--no-dangling")
		})
	}
}

// A partial clone's index names objects that are not here. They are neither fetched nor a reason for no checkpoint.
func TestAPartialCloneGetsItsCheckpoint(t *testing.T) {
	src := repo(t)
	git(t, src, "config", "uploadpack.allowFilter", "true")
	d := filepath.Join(t.TempDir(), "partial")
	git(t, src, "clone", "-q", "--filter=blob:none", "--no-checkout", "file:///"+strings.TrimPrefix(filepath.ToSlash(src), "/"), d)
	git(t, d, "sparse-checkout", "set", "--no-cone", "/a.txt") // b.txt, beside it, is not here
	git(t, d, "checkout", "-q")
	lacks := func() bool {
		return strings.Contains(git(t, d, "rev-list", "--objects", "--all", "--missing=print"), "?"+git(t, d, "rev-parse", "HEAD:b.txt"))
	}
	if !lacks() {
		t.Skip("this git fetched every object")
	}
	write(t, filepath.Join(d, "a.txt"), "two\n")
	cp := take(t, d, Default)
	if got := held(t, d, cp, "a.txt"); got != "two\n" {
		t.Errorf("a.txt: %q", got)
	}
	if !lacks() {
		t.Error("the checkpoint fetched the missing object")
	}
	if !strings.Contains(git(t, d, "ls-tree", "--name-only", cp.Ref), "b.txt") {
		t.Error("the checkpoint does not name the file that is not here")
	}
}

// What the person's and the repository's settings say of a file still holds: what is ignored is not taken, and a taken
// file's content and mode are what `git add` makes of them.
func TestTheSettingsForFilesStillHold(t *testing.T) {
	for _, r := range []struct {
		name string
		set  func(t *testing.T, d string)
	}{
		{"ignored by the person's setting", func(t *testing.T, d string) {
			write(t, filepath.Join(os.Getenv("HOME"), "my ignores"), "secret.txt\n")
			git(t, d, "config", "--global", "core.excludesFile", "~/my ignores")
		}},
		{"ignored by the person's default file", func(t *testing.T, d string) {
			write(t, filepath.Join(os.Getenv("XDG_CONFIG_HOME"), "git", "ignore"), "secret.txt\n")
		}},
		{"ignored by a settings file the person names", func(t *testing.T, d string) {
			write(t, filepath.Join(d, "..", "ignores"), "secret.txt\n")
			t.Setenv("GIT_CONFIG_GLOBAL", filepath.Join(d, "..", "gitconfig"))
			git(t, d, "config", "--global", "core.excludesFile", filepath.ToSlash(filepath.Join(d, "..", "ignores")))
		}},
		{"ignored in the repository's folder", func(t *testing.T, d string) {
			write(t, filepath.Join(d, ".git", "info", "exclude"), "secret.txt\n")
		}},
		{"line ends", func(t *testing.T, d string) {
			os.Remove(filepath.Join(d, "secret.txt"))
			git(t, d, "config", "core.autocrlf", "input")
		}},
		{"line ends by attributes in the repository's folder", func(t *testing.T, d string) {
			os.Remove(filepath.Join(d, "secret.txt"))
			write(t, filepath.Join(d, ".git", "info", "attributes"), "*.txt text\n")
		}},
		{"no modes, a setting without a value beside it", func(t *testing.T, d string) {
			os.Remove(filepath.Join(d, "secret.txt"))
			git(t, d, "config", "core.fileMode", "false")
			c := filepath.Join(d, ".git", "config")
			write(t, c, read(t, c)+"[core]\n\tignoreCase\n")
			must(t, os.Chmod(filepath.Join(d, "a.txt"), 0o755))
		}},
	} {
		t.Run(r.name, func(t *testing.T) {
			isolate(t)
			d := filepath.Join(t.TempDir(), "r")
			must(t, os.Mkdir(d, 0o755))
			git(t, d, "init", "-q")
			write(t, filepath.Join(d, "a.txt"), "one\n")
			git(t, d, "add", "-A")
			git(t, d, "commit", "-qm", "one")
			write(t, filepath.Join(d, "a.txt"), "two\r\nlines\r\n")
			write(t, filepath.Join(d, "secret.txt"), "not to be kept\n")
			r.set(t, d)
			cp := take(t, d, Default)
			if held(t, d, cp, "secret.txt") != "" {
				t.Error("an ignored file was taken")
			}
			git(t, d, "add", "-A") // the control: the same files as git takes them
			if got, want := git(t, d, "ls-tree", "-r", cp.Ref), git(t, d, "ls-tree", "-r", git(t, d, "write-tree")); got != want {
				t.Errorf("the checkpoint holds\n%s\ngit makes\n%s", got, want)
			}
		})
	}
}

// A file changed in the same tick as the index was written, to the same length, looks unchanged but for the index's own date.
func TestAChangeInTheTickOfTheIndexIsTaken(t *testing.T) {
	d := repo(t)
	git(t, d, "config", "core.trustctime", "false")
	git(t, d, "config", "core.checkStat", "minimal")
	a, index := filepath.Join(d, "a.txt"), filepath.Join(d, ".git", "index")
	tick := time.Now().Add(-time.Hour).Truncate(time.Second)
	write(t, a, "a first!\n")
	must(t, os.Chtimes(a, tick, tick))
	git(t, d, "add", "a.txt")
	must(t, os.Chtimes(index, tick, tick))
	write(t, a, "a second\n")
	must(t, os.Chtimes(a, tick, tick))
	if got := held(t, d, take(t, d, Default), "a.txt"); got != "a second\n" {
		t.Errorf("the checkpoint holds %q", got)
	}
}

// The folder for temporary files can lie in the worktree. The kit's own git folder is made there then, and is not taken.
func TestTheKitsOwnFolderIsNotTakenAndNotLeft(t *testing.T) {
	d := repo(t)
	tmp := filepath.Join(d, "tmp")
	must(t, os.Mkdir(tmp, 0o755))
	for _, v := range []string{"TMPDIR", "TMP", "TEMP"} {
		t.Setenv(v, tmp)
	}
	write(t, filepath.Join(tmp, "work.txt"), "work\n")
	cp := take(t, d, Default)
	files := git(t, d, "ls-tree", "-r", "--name-only", cp.Ref)
	if strings.Contains(files, "valor-git-") || !strings.Contains(files, "tmp/work.txt") {
		t.Errorf("the checkpoint holds\n%s", files)
	}
	if _, err := Restore(kitHome, cp, filepath.Join(d, "a.txt"), time.Now()); err != nil {
		t.Error(err)
	}
	if es, _ := os.ReadDir(tmp); len(es) != 1 {
		t.Errorf("left in the folder for temporary files: %v", es)
	}
}
