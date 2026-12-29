// SPDX-License-Identifier: Apache-2.0

package checkpoint

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"
	"time"
)

// A session start or a restore must not run a program that the repository names: nobody was asked, and it would run
// outside whatever holds the agent's own commands.
func TestTheRepositoryRunsNoProgram(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the programs of this test are shell lines")
	}
	hook := func(name string) func(*testing.T, string, string) {
		return func(t *testing.T, dir, run string) {
			p := filepath.Join(dir, ".git", "hooks", name)
			must(t, os.MkdirAll(filepath.Dir(p), 0o755))
			must(t, os.WriteFile(p, []byte("#!/bin/sh\n"+run+"\n"), 0o755))
		}
	}
	filter := func(key, tail string) func(*testing.T, string, string) {
		return func(t *testing.T, dir, run string) {
			must(t, os.WriteFile(filepath.Join(dir, ".gitattributes"), []byte("* filter=x.y=z\n"), 0o644))
			sh(t, dir, "git", "config", "filter.x.y=z."+key, run+tail)
		}
	}
	emptyFilter := func(key, tail string) func(*testing.T, string, string) {
		return func(t *testing.T, dir, run string) {
			must(t, os.WriteFile(filepath.Join(dir, ".gitattributes"), []byte("* filter=\n"), 0o644))
			sh(t, dir, "git", "config", "filter.."+key, run+tail)
			sh(t, dir, "git", "config", "filter..required", "true")
		}
	}
	setting := func(event string) func(*testing.T, string, string) {
		return func(t *testing.T, dir, run string) { // git 2.54 and later
			sh(t, dir, "git", "config", "hook.any.event", event)
			sh(t, dir, "git", "config", "hook.any.command", run)
		}
	}
	for _, r := range []struct {
		name string
		set  func(t *testing.T, dir, run string)
	}{
		{"clean filter", filter("clean", "; cat")},
		{"clean filter that is required", func(t *testing.T, dir, run string) {
			filter("clean", "; cat")(t, dir, run)
			sh(t, dir, "git", "config", "filter.x.y=z.required", "true")
		}},
		{"filter process", filter("process", "")},
		{"filter in an included file", func(t *testing.T, dir, run string) {
			filter("clean", "; cat")(t, dir, run)
			b, err := os.ReadFile(filepath.Join(dir, ".git", "config"))
			must(t, err)
			must(t, os.WriteFile(filepath.Join(dir, "more"), b, 0o644))
			sh(t, dir, "git", "config", "--remove-section", "filter.x.y=z")
			sh(t, dir, "git", "config", "include.path", "../more")
		}},
		{"clean filter with an empty name", emptyFilter("clean", "; cat")},
		{"filter process with an empty name", emptyFilter("process", "")},
		{"a filter of the person, chosen by the repository", func(t *testing.T, dir, run string) {
			must(t, os.WriteFile(filepath.Join(dir, ".gitattributes"), []byte("* filter=mine\n"), 0o644))
			sh(t, dir, "git", "config", "--global", "filter.mine.clean", run+"; cat")
		}},
		{"reference-transaction hook", hook("reference-transaction")},
		{"reference-transaction hook in the settings", setting("reference-transaction")},
		{"post-index-change hook in the settings", setting("post-index-change")},
		{"post-index-change hook", hook("post-index-change")},
		{"hooks in a folder of the repository", func(t *testing.T, dir, run string) {
			must(t, os.MkdirAll(filepath.Join(dir, "h"), 0o755))
			must(t, os.WriteFile(filepath.Join(dir, "h", "reference-transaction"), []byte("#!/bin/sh\n"+run+"\n"), 0o755))
			sh(t, dir, "git", "config", "core.hooksPath", "h")
		}},
		{"fsmonitor", func(t *testing.T, dir, run string) { sh(t, dir, "git", "config", "core.fsmonitor", run) }},
		{"ssh of a partial clone", func(t *testing.T, dir, run string) {
			for _, kv := range [][2]string{{"core.repositoryFormatVersion", "1"}, {"extensions.partialClone", "o"}, {"remote.o.promisor", "true"},
				{"remote.o.url", "ssh://none.invalid/x"}, {"core.sshCommand", run + ";false"}, {"protocol.ssh.allow", "always"}} {
				sh(t, dir, "git", "config", kv[0], kv[1])
			}
		}},
		{"git settings in the environment", func(t *testing.T, dir, run string) {
			must(t, os.WriteFile(filepath.Join(dir, ".gitattributes"), []byte("* filter=e\n"), 0o644))
			t.Setenv("GIT_CONFIG_COUNT", "1")
			t.Setenv("GIT_CONFIG_KEY_0", "filter.e.clean")
			t.Setenv("GIT_CONFIG_VALUE_0", run+"; cat")
		}},
	} {
		t.Run(r.name, func(t *testing.T) {
			isolate(t)
			dir, ran := t.TempDir(), filepath.Join(t.TempDir(), "ran")
			sh(t, dir, "git", "init", "-q")
			must(t, os.WriteFile(filepath.Join(dir, "a.txt"), []byte("one\n"), 0o644))
			sh(t, dir, "git", "add", "a.txt")
			sh(t, dir, "git", "-c", "user.name=t", "-c", "user.email=t@t", "commit", "-qm", "one")
			r.set(t, dir, "echo ran >> '"+ran+"'")
			os.Remove(ran) // what the setup itself set off
			must(t, os.WriteFile(filepath.Join(dir, "a.txt"), []byte("two\n"), 0o644))
			must(t, os.WriteFile(filepath.Join(dir, "new.txt"), []byte("new\n"), 0o644))
			cp, err := Take(kitHome, dir, "s1", time.Now(), Default)
			if _, serr := os.Stat(ran); serr == nil {
				os.Remove(ran)
				t.Error("the checkpoint ran a program of the repository")
			}
			if err != nil {
				t.Fatalf("no checkpoint: %v", err)
			}
			must(t, os.WriteFile(filepath.Join(dir, "a.txt"), []byte("three\n"), 0o644))
			if _, err := Restore(kitHome, cp, filepath.Join(dir, "a.txt"), time.Now()); err != nil {
				t.Errorf("restore: %v", err)
			}
			if _, serr := os.Stat(ran); serr == nil {
				t.Error("the restore ran a program of the repository")
			}
			if b, _ := os.ReadFile(filepath.Join(dir, "a.txt")); string(b) != "two\n" {
				t.Errorf("restored %q, want the content at the session's start", b)
			}
		})
	}
}

// A repository whose settings name another folder as its worktree does not get that folder's files.
func TestACheckpointStaysInTheRepositorysOwnFolder(t *testing.T) {
	home := t.TempDir()
	dir := filepath.Join(home, "repo")
	must(t, os.MkdirAll(dir, 0o755))
	sh(t, dir, "git", "init", "-q")
	must(t, os.WriteFile(filepath.Join(home, "private.txt"), []byte("private\n"), 0o644))
	sh(t, dir, "git", "config", "core.worktree", home)
	cp, err := Take(kitHome, dir, "s1", time.Now(), Default)
	if err == nil {
		t.Fatalf("a checkpoint of %s was taken, %d files", cp.Worktree, cp.Files)
	}
}

// The environment cannot send the checkpoint into another repository.
func TestTheEnvironmentNamesNoOtherRepository(t *testing.T) {
	dir, other := t.TempDir(), t.TempDir()
	sh(t, dir, "git", "init", "-q")
	sh(t, other, "git", "init", "-q")
	must(t, os.WriteFile(filepath.Join(dir, "a.txt"), []byte("one\n"), 0o644))
	t.Setenv("GIT_DIR", filepath.Join(other, ".git"))
	cp, err := Take(kitHome, dir, "s1", time.Now(), Default)
	must(t, err)
	if _, err := os.Stat(filepath.Join(other, ".git", "refs", "valor")); err == nil {
		t.Error("the checkpoint went into the other repository")
	}
	if want, got := realPath(filepath.Join(dir, ".git")), realPath(cp.GitDir); got != want {
		t.Errorf("git dir %s, want %s", got, want)
	}
	must(t, os.WriteFile(filepath.Join(dir, "a.txt"), []byte("two\n"), 0o644))
	if _, err := Restore(kitHome, cp, filepath.Join(dir, "a.txt"), time.Now()); err != nil {
		t.Errorf("the restore looked into the other repository: %v", err)
	}
}

// A linked worktree and a submodule have a .git file and settings elsewhere: both still get their checkpoint.
func TestLinkedWorktreeAndSubmoduleStillGetACheckpoint(t *testing.T) {
	base := t.TempDir()
	main, sub := filepath.Join(base, "main"), filepath.Join(base, "sub")
	for _, d := range []string{main, sub} {
		must(t, os.MkdirAll(d, 0o755))
		sh(t, d, "git", "init", "-q")
		must(t, os.WriteFile(filepath.Join(d, "a.txt"), []byte("one\n"), 0o644))
		sh(t, d, "git", "add", "a.txt")
		sh(t, d, "git", "-c", "user.name=t", "-c", "user.email=t@t", "commit", "-qm", "one")
	}
	sh(t, main, "git", "worktree", "add", "-q", filepath.Join(base, "linked"))
	sh(t, main, "git", "-c", "protocol.file.allow=always", "submodule", "--quiet", "add", sub, "inner")
	for _, d := range []string{filepath.Join(base, "linked"), filepath.Join(main, "inner")} {
		must(t, os.WriteFile(filepath.Join(d, "new.txt"), []byte("new\n"), 0o644))
		cp, err := Take(kitHome, d, "s1", time.Now(), Default)
		if err != nil || cp.Files != 2 {
			t.Errorf("%s: %+v %v", d, cp, err)
		}
	}
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func sh(t *testing.T, dir string, name string, args ...string) {
	t.Helper()
	cmd := exec.Command(name, args...)
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%s %v: %v\n%s", name, args, err, out)
	}
}
