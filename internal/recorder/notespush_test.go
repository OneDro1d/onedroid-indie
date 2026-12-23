// SPDX-License-Identifier: Apache-2.0

package recorder

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// A push to the default branch that changes only the agent's own working files is no release (PRODUCT.md B12). These tests
// push with the real git into a bare repository next door and give the hook what git printed.

type pushRepo struct {
	t   *testing.T
	dir string
	env []string
}

func newPushRepo(t *testing.T) *pushRepo {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skipf("no git here: %v", err)
	}
	root := t.TempDir()
	r := &pushRepo{t: t, dir: filepath.Join(root, "work")}
	cfg := filepath.Join(root, "gitconfig")
	if err := os.WriteFile(cfg, []byte("[user]\n\tname = T\n\temail = t@example.com\n[init]\n\tdefaultBranch = main\n[core]\n\tautocrlf = false\n[gc]\n\tauto = 0\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, v := range os.Environ() {
		if !strings.HasPrefix(v, "GIT_") {
			r.env = append(r.env, v)
		}
	}
	r.env = append(r.env, "GIT_CONFIG_GLOBAL="+cfg, "GIT_CONFIG_NOSYSTEM=1", "LC_ALL=C")
	if err := os.MkdirAll(r.dir, 0o700); err != nil {
		t.Fatal(err)
	}
	r.git("init", "-q", "--bare", filepath.Join(root, "far.git"))
	r.git("init", "-q")
	r.git("remote", "add", "origin", filepath.Join(root, "far.git"))
	r.write("main.go", "package main\n")
	r.write("NOTES.md", "one\n")
	r.write("memory/a.md", "one\n")
	r.commit("first")
	r.git("push", "-q", "-u", "origin", "main")
	return r
}

func (r *pushRepo) git(args ...string) string {
	r.t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir, cmd.Env = r.dir, r.env
	out, err := cmd.CombinedOutput()
	if err != nil {
		r.t.Fatalf("git %v: %v: %s", args, err, out)
	}
	return string(out)
}

func (r *pushRepo) write(name, text string) {
	r.t.Helper()
	p := filepath.Join(r.dir, filepath.FromSlash(name))
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		r.t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(text), 0o600); err != nil {
		r.t.Fatal(err)
	}
}

func (r *pushRepo) commit(msg string) {
	r.t.Helper()
	r.git("add", "-A")
	r.git("commit", "-q", "--allow-empty", "-m", msg)
}

// released runs the two hooks around a push whose output is out and says whether the turn still counts as a release.
func (r *pushRepo) released(command, out string) bool {
	r.t.Helper()
	s := store(r.t)
	in := map[string]any{"command": command}
	preCall(r.t, s, "Bash", "toolu_p", r.dir, in)
	if _, ok := noteOf(r.t, s, "toolu_p"); !ok {
		r.t.Fatalf("%s: not noted before it ran", command)
	}
	answer(r.t, s, "PostToolUse", map[string]any{"tool_name": "Bash", "tool_use_id": "toolu_p", "cwd": r.dir, "tool_input": in,
		"tool_response": map[string]any{"stdout": "", "stderr": out, "interrupted": false}})
	_, ok := noteOf(r.t, s, "toolu_p")
	return ok
}

func TestAPushOfOnlyWorkingFilesIsNoRelease(t *testing.T) {
	for name, change := range map[string]func(r *pushRepo){
		"NOTES.md":     func(r *pushRepo) { r.write("NOTES.md", "two\n") },
		"a folder":     func(r *pushRepo) { r.write("memory/a.md", "two\n"); r.write("memory/deep/b.txt", "new\n") },
		"a new folder": func(r *pushRepo) { r.write("sub/handoffs/x.md", "new\n") },
		"one removed":  func(r *pushRepo) { os.Remove(filepath.Join(r.dir, "memory", "a.md")) },
		"two commits":  func(r *pushRepo) { r.write("NOTES.md", "two\n"); r.commit("a"); r.write("CLAUDE.md", "x\n") },
		"added, then undone": func(r *pushRepo) {
			r.write("x.go", "package x\n")
			r.commit("a")
			os.Remove(filepath.Join(r.dir, "x.go"))
			r.write("NOTES.md", "two\n")
		},
	} {
		t.Run(name, func(t *testing.T) {
			r := newPushRepo(t)
			change(r)
			r.commit("notes")
			if out := r.git("push", "origin", "main"); r.released("git push origin main", out) {
				t.Errorf("still a release after:\n%s", out)
			}
		})
	}
	// the forms agents write
	for _, command := range []string{"git push", "git push origin main 2>&1 | tail -3", "git add -A && git commit -m x && git push origin HEAD:main"} {
		r := newPushRepo(t)
		r.write("NOTES.md", "two\n")
		r.commit("notes")
		if out := r.git("push", "origin", "main"); r.released(command, out) {
			t.Errorf("%s: still a release after:\n%s", command, out)
		}
	}
}

func TestAnyOtherPushIsStillARelease(t *testing.T) {
	notes := func(r *pushRepo) { r.write("NOTES.md", "two\n") }
	for name, c := range map[string]struct {
		change  func(r *pushRepo)
		command string
		push    []string
		after   func(r *pushRepo, out string) string
	}{
		"a source file too":        {change: func(r *pushRepo) { notes(r); r.write("main.go", "package main // x\n") }},
		"an earlier source commit": {change: func(r *pushRepo) { r.write("main.go", "package main // x\n"); r.commit("code"); notes(r) }},
		"a source file removed":    {change: func(r *pushRepo) { notes(r); os.Remove(filepath.Join(r.dir, "main.go")) }},
		"a source file added":      {change: func(r *pushRepo) { notes(r); r.write("cmd/x/x.go", "package x\n") }},
		"a document":               {change: func(r *pushRepo) { notes(r); r.write("README.md", "x\n") }},
		"an empty commit":          {change: func(r *pushRepo) {}}, // people push these to start a deploy
		"a link among the notes": {change: func(r *pushRepo) {
			notes(r)
			r.git("update-index", "--add", "--cacheinfo", "120000,"+strings.TrimSpace(r.git("hash-object", "-w", "NOTES.md"))+",memory/link")
			r.git("commit", "-q", "-m", "link")
			r.git("reset", "-q", "--hard")
		}},
		"a tag with it":       {change: notes, push: []string{"push", "origin", "main", "v1"}, command: "git push origin main v1"},
		"a forced push":       {change: func(r *pushRepo) { r.git("commit", "-q", "--amend", "-m", "other"); notes(r) }, push: []string{"push", "-f", "origin", "main"}, command: "git push -f origin main"},
		"a release beside it": {change: notes, command: "git push origin main && gh release create v1"},
		"two pushes":          {change: notes, command: "git push origin main; git push mirror main"},
		"output cut by head":  {change: notes, command: "git push origin main 2>&1 | head -2"},
		"no output":           {change: notes, after: func(*pushRepo, string) string { return "" }},
		"no To line":          {change: notes, after: func(_ *pushRepo, out string) string { return out[strings.Index(out, "\n")+1:] }},
		"another commit":      {change: notes, after: func(r *pushRepo, out string) string { return strings.Replace(out, "..", "..0", 1) }},
		"objects packed":      {change: notes, after: func(r *pushRepo, out string) string { r.git("gc", "-q"); return out }},
		"the ref packed":      {change: notes, after: func(r *pushRepo, out string) string { r.git("pack-refs", "--all"); return out }},
		"an object is damaged": {change: notes, after: func(r *pushRepo, out string) string {
			sha := strings.TrimSpace(r.git("rev-parse", "HEAD^{tree}"))
			p := filepath.Join(r.dir, ".git", "objects", sha[:2], sha[2:])
			os.Chmod(p, 0o600)
			if err := os.WriteFile(p, []byte("no zlib"), 0o600); err != nil {
				r.t.Fatal(err)
			}
			return out
		}},
	} {
		t.Run(name, func(t *testing.T) {
			r := newPushRepo(t)
			r.git("tag", "v1")
			c.change(r)
			r.commit("more")
			if c.push == nil {
				c.push = []string{"push", "origin", "main"}
			}
			if c.command == "" {
				c.command = "git push origin main"
			}
			out := r.git(c.push...)
			if c.after != nil {
				out = c.after(r, out)
			}
			if !r.released(c.command, out) {
				t.Errorf("%s: no release any more after:\n%s", c.command, out)
			}
		})
	}
}
