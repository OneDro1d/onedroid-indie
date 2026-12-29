// SPDX-License-Identifier: Apache-2.0

package gitx

import (
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func ownRepo(t *testing.T, init ...string) (*Own, string, func(...string) string) {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	d := t.TempDir()
	git := func(args ...string) string {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-c", "user.name=t", "-c", "user.email=t@t"}, args...)...)
		cmd.Dir = d
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	git(append([]string{"init", "-q"}, init...)...)
	git("commit", "-q", "--allow-empty", "-m", "one")
	o, err := OpenOwn(d, func() time.Duration { return time.Minute })
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(o.Close)
	return o, git("rev-parse", "HEAD"), git
}

// A ref that is there, in whatever form git keeps it or is about to, is never replaced.
func TestNewRefNeverReplacesOne(t *testing.T) {
	o, head, git := ownRepo(t)
	const name = "refs/valor/checkpoints/s/0"
	if err := o.NewRef(name, head); err != nil || git("rev-parse", name) != head {
		t.Fatalf("a new ref: %v", err)
	}
	git("commit", "-q", "--allow-empty", "-m", "two")
	next := git("rev-parse", "HEAD")
	for _, how := range []string{"a file", "packed"} {
		if how == "packed" {
			git("pack-refs", "--all")
			if _, err := os.Stat(filepath.Join(o.Common, filepath.FromSlash(name))); err == nil {
				t.Fatal("the ref is not packed")
			}
		}
		if err := o.NewRef(name, next); err == nil || git("rev-parse", name) != head {
			t.Errorf("%s: %v, and it names %s", how, err, git("rev-parse", name))
		}
	}
	lock := filepath.Join(o.Common, "refs", "valor", "checkpoints", "s", "1.lock")
	if err := os.MkdirAll(filepath.Dir(lock), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(lock, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := o.NewRef("refs/valor/checkpoints/s/1", next); err == nil {
		t.Error("written although git holds the lock")
	}
	if _, err := os.Stat(lock); err != nil {
		t.Error("the other's lock is gone")
	}
	if left, _ := filepath.Glob(filepath.Join(filepath.Dir(lock), "0.lock")); len(left) != 0 {
		t.Error("a lock of its own is left")
	}
}

// A link among the ref's folders would lead the write to another place.
func TestNewRefFollowsNoLink(t *testing.T) {
	o, head, _ := ownRepo(t)
	away := t.TempDir()
	if err := os.Symlink(away, filepath.Join(o.Common, "refs", "valor")); err != nil {
		t.Skip(err)
	}
	if err := o.NewRef("refs/valor/checkpoints/s/0", head); err == nil {
		t.Error("written through a link")
	}
	if es, _ := os.ReadDir(away); len(es) != 0 {
		t.Errorf("made outside the repository: %v", es)
	}
}

// In a repository its group shares, the next person of the group can add a checkpoint of their own.
func TestNewRefKeepsASharedRepositoryShared(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("no such modes on Windows")
	}
	o, head, _ := ownRepo(t, "--shared=group")
	if err := o.NewRef("refs/valor/checkpoints/s/0", head); err != nil {
		t.Fatal(err)
	}
	for p, want := range map[string]fs.FileMode{"valor": 0o070, "valor/checkpoints": 0o070, "valor/checkpoints/s": 0o070, "valor/checkpoints/s/0": 0o060} {
		fi, err := os.Stat(filepath.Join(o.Common, "refs", filepath.FromSlash(p)))
		if err != nil || fi.Mode().Perm()&0o070 != want {
			t.Errorf("%s: %v %v, want the group to have %o", p, fi.Mode(), err, want)
		}
	}
}

// Only the settings that say how files are read come over, whatever their values hold.
func TestOwnTakesNoOtherSetting(t *testing.T) {
	_, _, git := ownRepo(t)
	odd := "a \"b\" \\c\t#d;e\n[core]\n\thooksPath = h"
	git("config", "core.attributesFile", odd)
	git("config", "core.hooksPath", "h")
	git("config", "core.sshCommand", "x")
	git("config", "core.autocrlf", "true")
	git("config", "core.autocrlf", "input")
	git("config", "alias.x", "!x")
	c := filepath.Join(git("rev-parse", "--absolute-git-dir"), "config")
	b, err := os.ReadFile(c)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(c, append(b, "[core]\n\ttrustctime\n"...), 0o600); err != nil { // no value: a yes
		t.Fatal(err)
	}
	o, err := OpenOwn(git("rev-parse", "--show-toplevel"), func() time.Duration { return time.Minute })
	if err != nil {
		t.Fatal(err)
	}
	defer o.Close()
	out, err := o.Run(nil, nil, "config", "-z", "--list", "--name-only")
	if err != nil {
		t.Fatal(err)
	}
	for _, k := range strings.Split(strings.TrimRight(string(out), "\x00"), "\x00") {
		ok := k == "core.repositoryformatversion" || k == "core.bare"
		for _, s := range ownSettings {
			ok = ok || k == s
		}
		if !ok {
			t.Errorf("%s came over", k)
		}
	}
	for k, want := range map[string]string{"core.attributesFile": odd, "core.autocrlf": "input"} {
		if got, err := o.Run(nil, nil, "config", "-z", "--get", k); err != nil || strings.TrimRight(string(got), "\x00") != want {
			t.Errorf("%s: %q %v, want %q", k, got, err, want)
		}
	}
	if got, err := o.Run(nil, nil, "config", "--type=bool", "--get", "core.trustctime"); err != nil || strings.TrimSpace(string(got)) != "true" {
		t.Errorf("a setting without a value: %q %v", got, err)
	}
	// git's own settings names are matched without regard to case; the list is written as git prints them
	for _, s := range ownSettings {
		if s != strings.ToLower(s) || !strings.HasPrefix(s, "core.") {
			t.Errorf("%s would never match", s)
		}
	}
}
