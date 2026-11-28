package attrib

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"testing"

	"github.com/OneDro1d/onedroid-indie/internal/transcript"
)

func call(name string, v any) transcript.ToolCall {
	b, _ := json.Marshal(v)
	return transcript.ToolCall{Name: name, Input: b}
}

func TestPaths(t *testing.T) {
	cases := []struct {
		name  string
		input any
		cwd   string
		want  []string
	}{
		{"windows file path", map[string]string{"file_path": `C:\Work\Repo\a.go`}, "", []string{`C:\Work\Repo\a.go`}},
		{"git -C in a command", map[string]string{"command": "git -C /home/u/repo commit -m x"}, "", []string{"/home/u/repo"}},
		{"PR #146 roots", map[string]string{"command": "cp /Volumes/ext/a /tmp/b && ls /var/x /mnt/c/y"}, "", []string{"/Volumes/ext/a", "/tmp/b", "/var/x", "/mnt/c/y"}},
		{"a URL is not a path", map[string]string{"command": "curl https://example.com/a/b"}, "", nil},
		{"nested input", map[string]any{"edits": []any{map[string]string{"file_path": "/srv/r/x"}}}, "", []string{"/srv/r/x"}},
		{"no path", map[string]string{"pattern": "foo"}, "", nil},
	}
	for _, c := range cases {
		b, _ := json.Marshal(c.input)
		if got := Paths(b, c.cwd); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
	// A relative git -C is resolved against the session's folder.
	b, _ := json.Marshal(map[string]string{"command": "git -C ../other status"})
	got := Paths(b, "/home/u/notepad")
	if len(got) != 1 || filepath.ToSlash(got[0]) != filepath.ToSlash(filepath.Join(osPath("/home/u/notepad"), "..", "other")) && NormPath(got[0]) != NormPath(osPath("/home/u/other")) {
		t.Errorf("relative -C: %q", got)
	}
}

func TestIsEdit(t *testing.T) {
	for _, c := range []struct {
		c    transcript.ToolCall
		want bool
	}{
		{call("Edit", map[string]string{"file_path": "/x"}), true},
		{call("Write", map[string]string{"file_path": "/x"}), true},
		{call("MultiEdit", map[string]string{"file_path": "/x"}), true},
		{call("Read", map[string]string{"file_path": "/x"}), false},
		{call("Grep", map[string]string{"path": "/x"}), false},
		{call("Bash", map[string]string{"command": "git -C /r commit -qm x"}), true},
		{call("Bash", map[string]string{"command": "git -c core.x=y -C /r add ."}), true},
		{call("Bash", map[string]string{"command": "git -C /r log --oneline"}), false},
		{call("Bash", map[string]string{"command": "cat /a > /r/out.txt"}), true},
		{call("Bash", map[string]string{"command": "go test ./... > /dev/null 2>&1"}), false},
		{call("Bash", map[string]string{"command": "ls /r 2>/dev/null | head"}), false},
		{call("Bash", map[string]string{"command": "sed -i 's/a/b/' /r/x"}), true},
		{call("PowerShell", map[string]string{"command": "Set-Content -Path C:\\r\\x -Value 1"}), true},
		{call("Agent", map[string]string{"prompt": "edit /r/x"}), false},
	} {
		if got := IsEdit(c.c); got != c.want {
			t.Errorf("IsEdit(%s %s) = %v", c.c.Name, c.c.Input, got)
		}
	}
}

// tree makes folders with .git entries: a main checkout (a .git folder) and a linked
// worktree (a .git file), and a folder in no repository.
func tree(t *testing.T) (base, a, b, wt string) {
	base = t.TempDir()
	a = filepath.Join(base, "repoA")
	b = filepath.Join(base, "repoB")
	wt = filepath.Join(base, "repoA-wt")
	for _, d := range []string{filepath.Join(a, ".git"), filepath.Join(b, ".git"), filepath.Join(a, "sub"), wt, filepath.Join(base, "else")} {
		os.MkdirAll(d, 0o755)
	}
	os.WriteFile(filepath.Join(wt, ".git"), []byte("gitdir: "+filepath.Join(a, ".git", "worktrees", "wt")+"\n"), 0o644)
	return
}

func TestResolver(t *testing.T) {
	base, a, b, wt := tree(t)
	r := NewResolver(filepath.Join(base, "claude-home"))
	for _, c := range []struct{ p, want string }{
		{filepath.Join(a, "sub", "new-file.go"), RealKey(a)}, // a file not written yet
		{a, RealKey(a)},
		{filepath.Join(b, "x"), RealKey(b)},
		{filepath.Join(wt, "x", "y"), RealKey(wt)}, // a linked worktree is its own checkout
		{filepath.Join(base, "else", "x"), ""},
		{filepath.Join(base, "claude-home", "projects", "x.jsonl"), ""},
		{"", ""},
	} {
		if got := r.Worktree(c.p); got != c.want {
			t.Errorf("Worktree(%q) = %q, want %q", c.p, got, c.want)
		}
	}
	if runtime.GOOS == "windows" {
		bash := "/" + string([]rune(NormPath(a))[0]) + NormPath(a)[2:] + "/sub"
		if got := r.Worktree(bash); got != NormPath(a) {
			t.Errorf("Git Bash path %q = %q", bash, got)
		}
	}
}

func TestOwnerRuleOrder(t *testing.T) {
	base, a, b, _ := tree(t)
	tr := &Tracker{Res: NewResolver(filepath.Join(base, "claude-home"))}
	A, B := RealKey(a), RealKey(b)
	st := &transcript.FileState{}
	f := transcript.File{Path: "x.jsonl", Session: "s"}
	notepad := filepath.Join(base, "else")
	msg := func(turn int, cwd string) transcript.Message {
		return transcript.Message{Turn: turn, CWD: cwd, Branch: "feat/x"}
	}
	prompt := func() { st.Turn++; tr.Prompt(st, f, "placeholder") }

	// Turn 1, from a notepad session: reads A, edits B with git -C. Edits beat reads.
	prompt()
	tr.Tools(st, f, notepad, "", []transcript.ToolCall{
		call("Read", map[string]string{"file_path": filepath.Join(a, "sub", "x")}),
		call("Bash", map[string]string{"command": "git -C " + filepath.ToSlash(b) + " commit -qm x"}),
	})
	if o, r := tr.Owners(st, msg(1, notepad), nil); !reflect.DeepEqual(o, []string{B}) || r != RulePaths {
		t.Fatalf("turn 1: %v %s", o, r)
	}
	// Turn 2 names nothing: sticky B, although the cwd is elsewhere.
	prompt()
	if o, r := tr.Owners(st, msg(2, a), nil); !reflect.DeepEqual(o, []string{B}) || r != RuleSticky {
		t.Fatalf("turn 2: %v %s", o, r)
	}
	// Turn 1 is ended and keeps its owner.
	if o, _ := tr.Owners(st, msg(1, notepad), nil); !reflect.DeepEqual(o, []string{B}) {
		t.Fatalf("turn 1 after: %v", o)
	}
	// Turn 3 only reads A and B: split between both.
	prompt()
	tr.Tools(st, f, notepad, "", []transcript.ToolCall{
		call("Grep", map[string]string{"path": a}),
		call("Read", map[string]string{"file_path": filepath.Join(b, "README")}),
		call("Read", map[string]string{"file_path": filepath.Join(base, "else", "notes.md")}),
	})
	if o, r := tr.Owners(st, msg(3, notepad), nil); !reflect.DeepEqual(o, []string{A, B}) || r != RulePaths {
		t.Fatalf("turn 3: %v %s", o, r)
	}
	// Turn 4 names nothing: sticky is now the split.
	prompt()
	if o, _ := tr.Owners(st, msg(4, notepad), nil); !reflect.DeepEqual(o, []string{A, B}) {
		t.Fatalf("turn 4: %v", o)
	}

	// A fresh transcript with no named path and no sticky: the cwd decides.
	st2 := &transcript.FileState{}
	if o, r := tr.Owners(st2, msg(0, filepath.Join(a, "sub")), nil); !reflect.DeepEqual(o, []string{A}) || r != RuleCWD {
		t.Fatalf("cwd: %v %s", o, r)
	}
	// A cwd in no repository: no owner.
	if o, r := tr.Owners(st2, msg(0, notepad), nil); o != nil || r != RuleNone {
		t.Fatalf("no repo: %v %s", o, r)
	}
	// The folder is gone: the branch decides, through the repository's answer.
	gone := filepath.Join(base, "removed-wt")
	bo := func(cwd, branch string) string {
		if branch == "feat/x" {
			real, _ := filepath.EvalSymlinks(a) // as git prints a checkout: its links resolved
			return real
		}
		return ""
	}
	if o, r := tr.Owners(st2, msg(0, gone), bo); !reflect.DeepEqual(o, []string{A}) || r != RuleBranch {
		t.Fatalf("branch: %v %s", o, r)
	}
}

func TestShare(t *testing.T) {
	tok := transcript.Tokens{Input: 101, Output: 3, CacheRead: 1000001, CacheWrite5m: 1, CacheWrite1h: 0}
	owners := []string{"a", "b", "c"}
	var sum transcript.Tokens
	for _, o := range owners {
		s, ok := Share(tok, owners, o)
		if !ok {
			t.Fatal(o)
		}
		sum.Add(s)
	}
	if sum != tok {
		t.Errorf("shares add up to %+v, want %+v", sum, tok)
	}
	if s, _ := Share(tok, owners, "a"); s.Input != 34 || s.CacheWrite5m != 1 {
		t.Errorf("a = %+v", s)
	}
	if _, ok := Share(tok, owners, "z"); ok {
		t.Error("not an owner")
	}
}

func TestBranchOwnerWithGit(t *testing.T) {
	if testing.Short() {
		t.Skip()
	}
	base := t.TempDir()
	repo := filepath.Join(base, "repo")
	os.MkdirAll(repo, 0o755)
	git(t, repo, "init", "-q")
	os.WriteFile(filepath.Join(repo, "f"), []byte("x"), 0o644)
	git(t, repo, "add", ".")
	git(t, repo, "commit", "-q", "-m", "init")
	git(t, repo, "branch", "feat/A-1")
	wt := filepath.Join(base, "wt")
	git(t, repo, "worktree", "add", "-q", "-b", "feat/B-2", wt)
	r, err := Open(repo)
	if err != nil {
		t.Fatal(err)
	}
	gone := filepath.Join(base, "gone")
	if got := r.BranchOwner(gone, "feat/B-2"); RealKey(got) != RealKey(wt) {
		t.Errorf("checked out in a worktree: %q", got)
	}
	if got := r.BranchOwner(gone, "feat/A-1"); RealKey(got) != RealKey(repo) {
		t.Errorf("not checked out: the main checkout, got %q", got)
	}
	if r.BranchOwner(gone, "main") != "" || r.BranchOwner(repo, "feat/A-1") != "" || r.BranchOwner(gone, "nope") != "" {
		t.Error("main, a folder still there, or an unknown branch: no owner")
	}
}

// On Windows a network name found in text is never looked up (each lookup blocked for about
// 6 s on the laptop, past the commit's budget); elsewhere "//x" is the local path /x.
func TestResolverNeverLooksUpNetworkNames(t *testing.T) {
	r := NewResolver("/nowhere")
	var asked []string
	r.Exists = func(dir string) bool { asked = append(asked, dir); return false }
	for _, p := range []string{`\\p`, `\\n\n\g`, "//host/share/repo/f.go", `\\host\share\repo`} {
		if w := r.Worktree(p); w != "" {
			t.Errorf("%q: %q", p, w)
		}
	}
	if runtime.GOOS == "windows" && len(asked) != 0 {
		t.Errorf("looked up network names: %q", asked)
	}
	if runtime.GOOS == "windows" && isDir(`\\host\share`) {
		t.Error("isDir asked the network")
	}
}

// A path through a symbolic link names the checkout it really is in, under the same key as the
// checkout's own (git prints the real path). On macOS /tmp and /var are links to /private/...,
// and a repository opened through a linked folder lost its cost lines (19 Nov, demo scenario 3).
func TestWorktreeResolvesSymlinks(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symbolic links need privileges on Windows")
	}
	base := t.TempDir()
	real := filepath.Join(base, "real", "repo")
	if err := os.MkdirAll(filepath.Join(real, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(base, "link")
	if err := os.Symlink(filepath.Join(base, "real"), link); err != nil {
		t.Fatal(err)
	}
	resolved, err := filepath.EvalSymlinks(real)
	if err != nil {
		t.Fatal(err)
	}
	want := NormPath(resolved)
	r := NewResolver(filepath.Join(base, "neutral"))
	for _, p := range []string{filepath.Join(link, "repo", "a.go"), filepath.Join(link, "repo"), filepath.Join(real, "a.go")} {
		if got := r.Worktree(p); got != want {
			t.Errorf("Worktree(%q) = %q, want %q", p, got, want)
		}
	}
	if got := RealKey(filepath.Join(link, "repo")); got != want {
		t.Errorf("RealKey(link) = %q, want %q", got, want)
	}
	missing := filepath.Join(base, "gone", "x")
	if got := RealKey(missing); got != NormPath(missing) {
		t.Errorf("RealKey of a missing path = %q, want it unchanged", got)
	}
}

// The path itself is resolved before the walk up, not only the folder where .git is found
// (PR #5 check, cases c2 and d2): a link inside a repository that points outside it is not
// that repository, and a link from anywhere into a repository's folder is.
func TestWorktreeResolvesTheStartingPath(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symbolic links need privileges on Windows")
	}
	base := t.TempDir()
	repo := filepath.Join(base, "repo")
	outside := filepath.Join(base, "outside")
	for _, d := range []string{filepath.Join(repo, ".git"), filepath.Join(repo, "src", "pkg"), outside} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	out := filepath.Join(repo, "out") // inside the repository, pointing outside it
	if err := os.Symlink(outside, out); err != nil {
		t.Fatal(err)
	}
	into := filepath.Join(base, "shortcut") // outside any repository, pointing into one
	if err := os.Symlink(filepath.Join(repo, "src"), into); err != nil {
		t.Fatal(err)
	}
	realRepo, err := filepath.EvalSymlinks(repo)
	if err != nil {
		t.Fatal(err)
	}
	r := NewResolver(filepath.Join(base, "neutral"))
	if got := r.Worktree(filepath.Join(out, "x.go")); got != "" {
		t.Errorf("a link inside the repo to outside it: Worktree = %q, want none", got)
	}
	for _, p := range []string{filepath.Join(into, "pkg", "a.go"), filepath.Join(into, "pkg"), filepath.Join(into, "new-file.go")} {
		if got := r.Worktree(p); got != NormPath(realRepo) {
			t.Errorf("a link into the repo: Worktree(%q) = %q, want %q", p, got, NormPath(realRepo))
		}
	}
	if got := r.Worktree(filepath.Join(repo, "src", "pkg", "b.go")); got != NormPath(realRepo) {
		t.Errorf("a plain path: Worktree = %q, want %q", got, NormPath(realRepo))
	}
}
