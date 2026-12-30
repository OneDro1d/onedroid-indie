// SPDX-License-Identifier: Apache-2.0

package gitx

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func refRepo(t *testing.T, args ...string) (common, sha, other string, git func(...string) string) {
	t.Helper()
	d := t.TempDir()
	git = func(args ...string) string {
		t.Helper()
		c := exec.Command("git", append([]string{"-C", d, "-c", "user.name=T", "-c", "user.email=t@localhost", "-c", "commit.gpgsign=false"}, args...)...)
		b, err := c.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v %s", args, err, b)
		}
		return strings.TrimSpace(string(b))
	}
	git(append([]string{"init", "-q"}, args...)...)
	git("commit", "-q", "--allow-empty", "-m", "one")
	sha = git("rev-parse", "HEAD")
	git("commit", "-q", "--allow-empty", "-m", "two")
	return filepath.Join(d, ".git"), sha, git("rev-parse", "HEAD"), git
}

const oneRef = "refs/valor/checkpoints/s/0"

func TestDropRef(t *testing.T) {
	for name, c := range map[string]struct {
		put   func(sha, other string, git func(...string) string)
		fails string
	}{
		"a file": {func(sha, _ string, git func(...string) string) { git("update-ref", oneRef, sha) }, ""},
		"packed": {func(sha, _ string, git func(...string) string) {
			git("update-ref", oneRef, sha)
			git("pack-refs", "--all")
		}, ""},
		"packed, its folder there": {func(sha, _ string, git func(...string) string) {
			git("update-ref", oneRef, sha)
			git("pack-refs", "--all")
			git("update-ref", "refs/valor/checkpoints/s/1", sha)
		}, ""},
		"packed, and since": {func(sha, other string, git func(...string) string) {
			git("update-ref", oneRef, sha)
			git("pack-refs", "--all")
			git("update-ref", oneRef, other)
		}, "another commit"},
		"another commit": {func(_, other string, git func(...string) string) { git("update-ref", oneRef, other) }, "another commit"},
		"another, packed": {func(_, other string, git func(...string) string) {
			git("update-ref", oneRef, other)
			git("pack-refs", "--all")
		}, "another commit"},
		"not there": {func(string, string, func(...string) string) {}, ""},
	} {
		t.Run(name, func(t *testing.T) {
			common, sha, other, git := refRepo(t)
			git("tag", "-a", "-m", "a tag has a second line when it is packed", "v1", sha)
			git("update-ref", oneRef+"0", sha) // its name begins with the other's
			c.put(sha, other, git)
			before := git("for-each-ref")
			err := DropRef(common, oneRef, sha)
			after := git("for-each-ref")
			if c.fails != "" {
				if err == nil || !strings.Contains(err.Error(), c.fails) || after != before {
					t.Errorf("%v\n%s", err, after)
				}
			} else {
				var want []string
				for _, l := range strings.Split(before, "\n") {
					if !strings.HasSuffix(l, "\t"+oneRef) {
						want = append(want, l)
					}
				}
				if err != nil || after != strings.Join(want, "\n") {
					t.Errorf("%v\n%s\nwant\n%s", err, after, strings.Join(want, "\n"))
				}
			}
			if git("rev-parse", "v1^{commit}") != sha {
				t.Error("the tag leads elsewhere")
			}
			if left, _ := filepath.Glob(filepath.Join(common, "*.lock")); len(left) != 0 {
				t.Errorf("left behind: %v", left)
			}
			if _, err := os.Lstat(filepath.Join(common, filepath.FromSlash(oneRef)) + ".lock"); err == nil {
				t.Error("the ref's lock was left behind")
			}
			git("fsck", "--no-dangling")
		})
	}
}

func TestDropRefRefuses(t *testing.T) {
	common, sha, _, git := refRepo(t)
	for _, name := range []string{"refs/valor/../heads/x", "HEAD", "refs", "refs/x", "refs//x/y", "", "x/refs/heads", "refs/valor/a\\b"} {
		if err := DropRef(common, name, sha); err == nil {
			t.Errorf("%q was taken for a ref", name)
		}
	}
	if err := DropRef("relative/.git", oneRef, sha); err == nil {
		t.Error("a relative folder was taken")
	}
	if err := DropRef(filepath.Join(t.TempDir(), "gone", ".git"), oneRef, sha); err != nil {
		t.Errorf("a repository that is gone: %v", err)
	}
	git("update-ref", oneRef, sha)
	git("pack-refs", "--all")
	lock := filepath.Join(common, "packed-refs.lock")
	if err := os.WriteFile(lock, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := DropRef(common, oneRef, sha); err == nil || !strings.Contains(err.Error(), "git is at work") {
		t.Errorf("while git packs the refs: %v", err)
	}
	if _, err := os.Stat(lock); err != nil {
		t.Error("git's own lock was removed")
	}
}

// A link among the folders of the refs does not lead the deletion out of the repository, and no hook runs.
func TestDropRefStaysInTheRepositoryAndRunsNoHook(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("links and hooks of a POSIX system")
	}
	common, sha, _, git := refRepo(t)
	git("update-ref", oneRef, sha)
	ran := filepath.Join(t.TempDir(), "ran")
	hook := filepath.Join(common, "hooks", "reference-transaction")
	os.MkdirAll(filepath.Dir(hook), 0o755)
	if err := os.WriteFile(hook, []byte("#!/bin/sh\ntouch '"+ran+"'\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := DropRef(common, oneRef, sha); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(ran); err == nil {
		t.Error("the repository's hook ran")
	}
	out := t.TempDir()
	victim := filepath.Join(out, "0")
	if err := os.WriteFile(victim, []byte(sha+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(common, "refs", "valor", "checkpoints", "s")
	os.RemoveAll(dir)
	if err := os.Symlink(out, dir); err != nil {
		t.Fatal(err)
	}
	if err := DropRef(common, oneRef, sha); err == nil {
		t.Error("the link was followed")
	}
	if _, err := os.Stat(victim); err != nil {
		t.Error("a file outside the repository was deleted")
	}
}

func TestDropRefInAReftable(t *testing.T) {
	if exec.Command("git", "init", "-q", "--ref-format=reftable", t.TempDir()).Run() != nil {
		t.Skip("this git has no reftable")
	}
	common, sha, _, git := refRepo(t, "--ref-format=reftable")
	git("update-ref", oneRef, sha)
	if err := DropRef(common, oneRef, sha); !errors.Is(err, ErrReftable) {
		t.Errorf("%v", err)
	}
}
