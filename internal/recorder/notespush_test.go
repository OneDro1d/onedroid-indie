// SPDX-License-Identifier: Apache-2.0

package recorder

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/OneDro1d/onedroid-indie/internal/witnesson"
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
		"every ending of a note": func(r *pushRepo) {
			for _, f := range []string{"memory/a.mdx", "memory/b.rst", "handoffs/c.adoc", ".claude/rules/D.MD", "memory/e.txt"} {
				r.write(f, "new\n")
			}
		},
		"one removed": func(r *pushRepo) { os.Remove(filepath.Join(r.dir, "memory", "a.md")) },
		"two commits": func(r *pushRepo) { r.write("NOTES.md", "two\n"); r.commit("a"); r.write("CLAUDE.md", "x\n") },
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
		// a folder's name does not make source or settings a note
		"source under memory/":        {change: func(r *pushRepo) { notes(r); r.write("src/memory/pool.go", "package memory\n") }},
		"source under handoffs/":      {change: func(r *pushRepo) { notes(r); r.write("handoffs/x.py", "x\n") }},
		"settings under .claude/":     {change: func(r *pushRepo) { notes(r); r.write(".claude/settings.json", "{}\n") }},
		"a hook under .claude/":       {change: func(r *pushRepo) { notes(r); r.write(".claude/hooks/x.sh", "x\n") }},
		"no ending under memory/":     {change: func(r *pushRepo) { notes(r); r.write("memory/Makefile", "x\n") }},
		"a note's ending in the name": {change: func(r *pushRepo) { notes(r); r.write("memory/a.md.go", "package a\n") }},
		"text outside the folders":    {change: func(r *pushRepo) { notes(r); r.write("robots.txt", "x\n") }},
		"a link among the notes": {change: func(r *pushRepo) {
			notes(r)
			r.git("update-index", "--add", "--cacheinfo", "120000,"+strings.TrimSpace(r.git("hash-object", "-w", "NOTES.md"))+",memory/link.md")
			r.git("commit", "-q", "-m", "link")
			r.git("reset", "-q", "--hard")
		}},
		"another branch": {change: notes, after: func(_ *pushRepo, out string) string { return strings.Replace(out, "-> main", "-> other", 1) }},
		"a plus sign":    {change: notes, after: func(_ *pushRepo, out string) string { return strings.Replace(out, "\n   ", "\n + ", 1) }},
		"three dots":     {change: notes, after: func(_ *pushRepo, out string) string { return strings.Replace(out, "..", "...", 1) }},
		"two objects start the same": {change: notes, after: func(r *pushRepo, out string) string {
			sha := strings.TrimSpace(r.git("rev-parse", "HEAD~1"))
			twin := sha[2:39] + "0"
			if sha[39] == '0' {
				twin = sha[2:39] + "1"
			}
			r.write(".git/objects/"+sha[:2]+"/"+twin, "x")
			return out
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

func TestAPushOfWorkingFilesInOtherForms(t *testing.T) {
	push := func(r *pushRepo) string {
		r.write("NOTES.md", "two\n")
		r.commit("notes")
		return r.git("push", "origin", "main")
	}
	r := newPushRepo(t)
	if out := strings.ReplaceAll(push(r), "\n", "\r\n"); r.released("git push", out) {
		t.Errorf("Windows line ends: still a release after:\n%q", out)
	}
	r = newPushRepo(t)
	r.git("update-index", "--chmod=+x", "memory/a.md")
	r.git("commit", "-q", "-m", "mode")
	r.git("reset", "-q", "--hard")
	if out := r.git("push", "origin", "main"); r.released("git push", out) {
		t.Errorf("an executable note: still a release after:\n%s", out)
	}
	// a linked worktree: its .git is a file, and the objects are in the first one's folder
	r = newPushRepo(t)
	r.git("checkout", "-q", "-b", "side")
	tree := filepath.Join(t.TempDir(), "tree")
	r.git("worktree", "add", "-q", tree, "main")
	r.dir = tree
	if out := push(r); r.released("git push origin main", out) {
		t.Errorf("a linked worktree: still a release after:\n%s", out)
	}
}

func TestAPushOfANameWithABackslashIsARelease(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("no such file name on Windows")
	}
	r := newPushRepo(t)
	r.git("-c", "core.protectNTFS=false", "update-index", "--add", "--cacheinfo", "100644,"+strings.TrimSpace(r.git("hash-object", "-w", "NOTES.md"))+`,src\NOTES.md`)
	r.git("-c", "core.protectNTFS=false", "commit", "-q", "-m", "name")
	if out := r.git("push", "origin", "main"); !r.released("git push origin main", out) {
		t.Errorf("no release any more after:\n%s", out)
	}
}

// A path the person added counts whatever its ending; one they removed does not count, and adding a default folder again
// says that all of it is working files.
func TestAPushIsReadWithThePathsThePersonChose(t *testing.T) {
	for _, c := range []struct {
		name, file string
		extra      witnesson.Extra
		release    bool
	}{
		{"an added folder", "sessions/1.jsonl", witnesson.Extra{AddExcluded: []string{"sessions/"}}, false},
		{"an added ending", "journal.log", witnesson.Extra{AddExcluded: []string{".log"}}, false},
		{"an added name", "repos.json", witnesson.Extra{AddExcluded: []string{"repos.json"}}, false},
		{"a default folder added", "memory/index.json", witnesson.Extra{AddExcluded: []string{"memory/"}}, false},
		{"another folder added", "memory/index.json", witnesson.Extra{AddExcluded: []string{"sessions/"}}, true},
		{"a removed folder", "memory/a.md", witnesson.Extra{RemoveExcluded: []string{"memory/"}}, true},
		{"a removed name", "NOTES.md", witnesson.Extra{RemoveExcluded: []string{"NOTES.md"}}, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			r := newPushRepo(t)
			r.write(c.file, "changed\n")
			r.commit("more")
			out := r.git("push", "origin", "main")
			s := store(t)
			if err := SaveWitnessOn(s, c.extra); err != nil {
				t.Fatal(err)
			}
			in := map[string]any{"command": "git push origin main"}
			preCall(t, s, "Bash", "toolu_c", r.dir, in)
			answer(t, s, "PostToolUse", map[string]any{"tool_name": "Bash", "tool_use_id": "toolu_c", "cwd": r.dir, "tool_input": in,
				"tool_response": map[string]any{"stdout": "", "stderr": out}})
			if _, ok := noteOf(t, s, "toolu_c"); ok != c.release {
				t.Errorf("%s: release %v, want %v", c.file, ok, c.release)
			}
		})
	}
}

// The home's own list counts, git's output may be in stdout, and only a Bash call is read.
func TestAPushIsReadWithTheHomesListAndOnlyFromBash(t *testing.T) {
	r := newPushRepo(t)
	r.write("sessions/1.jsonl", "{}\n")
	r.commit("journal")
	out := r.git("push", "origin", "main")
	if !r.released("git push origin main", out) {
		t.Error("sessions/ is no working folder by default")
	}
	s := store(t)
	if err := SaveWitnessOn(s, witnesson.Extra{AddExcluded: []string{"sessions/"}}); err != nil {
		t.Fatal(err)
	}
	in := map[string]any{"command": "git push origin main"}
	for _, c := range []struct {
		tool string
		kept bool
	}{{"mcp__x__create_release", true}, {"Bash", false}} {
		preCall(t, s, c.tool, "toolu_q", r.dir, in)
		answer(t, s, "PostToolUse", map[string]any{"tool_name": c.tool, "tool_use_id": "toolu_q", "cwd": r.dir, "tool_input": in,
			"tool_response": map[string]any{"stdout": out, "stderr": ""}})
		if _, ok := noteOf(t, s, "toolu_q"); ok != c.kept {
			t.Errorf("%s: noted %v, want %v", c.tool, ok, c.kept)
		}
	}
}
