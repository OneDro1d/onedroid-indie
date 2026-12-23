// SPDX-License-Identifier: Apache-2.0

package main

import (
	"crypto/sha256"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// The demo says that your own setup is not touched. A git variable in the shell that starts it (GIT_DIR for a dotfiles
// repository, or what git sets inside a hook) sent its commits, hooks and checkpoints into that repository. This runs the
// three scenarios with such variables set and compares every file of the person's repository and home before and after.
func TestTheDemoLeavesTheRepositoryOfAGitVariableAlone(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("native Windows is not supported")
	}
	sh, err := exec.LookPath("sh")
	if err != nil {
		t.Skipf("no sh here: %v", err)
	}
	if _, err := exec.LookPath("git"); err != nil {
		t.Skipf("no git here: %v", err)
	}
	od := filepath.Join(t.TempDir(), "onedroid")
	if out, err := exec.Command("go", "build", "-o", od, "../../cmd/onedroid").CombinedOutput(); err != nil {
		t.Fatalf("build onedroid: %v: %s", err, out)
	}
	script, err := filepath.Abs("../run-all.sh")
	if err != nil {
		t.Fatal(err)
	}
	for name, vars := range map[string][]string{
		"none":                 nil,
		"GIT_DIR":              {"GIT_DIR=REPO/.git"},
		"GIT_DIR and tree":     {"GIT_DIR=REPO/.git", "GIT_WORK_TREE=REPO"},
		"GIT_INDEX_FILE":       {"GIT_INDEX_FILE=REPO/.git/index"},
		"GIT_COMMON_DIR":       {"GIT_COMMON_DIR=REPO/.git"},
		"GIT_OBJECT_DIRECTORY": {"GIT_OBJECT_DIRECTORY=REPO/.git/objects"},
		"core.hooksPath":       {"GIT_CONFIG_COUNT=1", "GIT_CONFIG_KEY_0=core.hooksPath", "GIT_CONFIG_VALUE_0=REPO/myhooks"},
		"GIT_TEMPLATE_DIR":     {"GIT_TEMPLATE_DIR=REPO/template"}, // not in `git rev-parse --local-env-vars`
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			root := t.TempDir()
			repo, home, tmp := filepath.Join(root, "repo"), filepath.Join(root, "home"), filepath.Join(root, "tmp")
			for _, d := range []string{repo + "/myhooks", repo + "/template/hooks", home, tmp} {
				if err := os.MkdirAll(d, 0o700); err != nil {
					t.Fatal(err)
				}
			}
			write := func(path, text string, mode os.FileMode) {
				if err := os.WriteFile(path, []byte(text), mode); err != nil {
					t.Fatal(err)
				}
			}
			// no background maintenance after the commit below: its lock file could be in the listing before and gone after
			write(home+"/.gitconfig", "[user]\n\tname = P\n\temail = p@example.com\n[maintenance]\n\tauto = false\n", 0o600)
			write(repo+"/a.txt", "one\n", 0o600)
			write(repo+"/template/hooks/pre-commit", "#!/bin/sh\nexit 1\n", 0o700) // the person's own hook refuses every commit
			env := []string{"PATH=" + os.Getenv("PATH"), "HOME=" + home, "TMPDIR=" + tmp, "ONEDROID=" + od}
			for _, args := range [][]string{{"init", "-q"}, {"add", "a.txt"}, {"commit", "-q", "-m", "mine"}} {
				cmd := exec.Command("git", args...)
				cmd.Dir, cmd.Env = repo, env
				if out, err := cmd.CombinedOutput(); err != nil {
					t.Fatalf("git %v: %v: %s", args, err, out)
				}
			}
			write(repo+"/a.txt", "one\nnot committed\n", 0o600)

			before := listing(t, repo) + listing(t, home)
			cmd := exec.Command(sh, script)
			cmd.Dir, cmd.Env = root, append([]string{}, env...)
			for _, v := range vars {
				cmd.Env = append(cmd.Env, strings.ReplaceAll(v, "REPO", repo))
			}
			out, err := cmd.CombinedOutput()
			if err != nil || strings.Count(string(out), "PASS  ") != 3 || strings.Count(string(out), " 0 failed.") != 3 {
				t.Errorf("the three scenarios did not all pass: %v\n%s", err, out)
			}
			if after := listing(t, repo) + listing(t, home); after != before {
				for _, l := range strings.Split(after, "\n") {
					if !strings.Contains(before, l+"\n") {
						t.Errorf("new or changed in the person's files: %s", l)
					}
				}
				for _, l := range strings.Split(before, "\n") {
					if !strings.Contains(after, l+"\n") {
						t.Errorf("gone or changed in the person's files: %s", l)
					}
				}
				t.Error("the person's files are not as they were before")
			}
		})
	}
}

// listing: every file and folder below dir, each file with its mode and the sha256 of its bytes.
func listing(t *testing.T, dir string) string {
	t.Helper()
	var b strings.Builder
	err := filepath.WalkDir(dir, func(p string, e fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if e.IsDir() {
			fmt.Fprintln(&b, p+"/")
			return nil
		}
		data, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		info, err := e.Info()
		if err != nil {
			return err
		}
		fmt.Fprintf(&b, "%s %s %x\n", p, info.Mode(), sha256.Sum256(data))
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return b.String()
}

// demo/live.sh costs tokens, so it is not run here: it has the same loop, before its first git call.
func TestLiveClearsTheGitVariablesBeforeItsFirstGitCall(t *testing.T) {
	read := func(path string) string {
		b, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		return strings.ReplaceAll(string(b), "\r\n", "\n")
	}
	_, rest, ok := strings.Cut(read("../lib.sh"), "\nfor v in $(env | ")
	loop, _, end := strings.Cut(rest, "\ndone\n")
	if !ok || !end {
		t.Fatal("lib.sh has no loop that clears the git variables")
	}
	live := read("../live.sh")
	at, git := strings.Index(live, "\nfor v in $(env | "+loop+"\ndone\n"), strings.Index(live, "\n\tgit ")
	if at < 0 || git < 0 || at > git {
		t.Errorf("live.sh clears the git variables at %d, its first git call is at %d", at, git)
	}
}
