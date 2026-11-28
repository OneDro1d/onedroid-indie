package attrib

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func in(v any) json.RawMessage {
	b, _ := json.Marshal(v)
	return b
}

func TestNormPath(t *testing.T) {
	for _, c := range []struct{ in, want string }{
		{`C:\Work\Repo\`, "c:/work/repo"}, // vector from the earlier implementation
		{"/c/Work/repo", "c:/work/repo"},
		{"/home/u/repo//", "/home/u/repo"},
		{`\\server\share\x`, "/server/share/x"},
		{"  /tmp/x ", "/tmp/x"},
	} {
		if got := NormPath(c.in); got != c.want {
			t.Errorf("NormPath(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}

func TestMatcher(t *testing.T) {
	// The earlier implementation's "paths in tool calls" vectors.
	m := NewMatcher([]string{`C:\Work\repo`, "C:/Work/repo-wt"})
	for _, c := range []struct {
		name  string
		input json.RawMessage
		want  Ref
	}{
		{"windows path inside", in(map[string]string{"file_path": `C:\Work\repo\src\a.js`}), RefThis},
		{"git bash path", in(map[string]string{"command": "git -C /c/Work/repo-wt status"}), RefThis},
		{"sibling with the same prefix", in(map[string]string{"command": "cat C:/Work/repo-other/x.md"}), RefOther},
		{"temp is neutral", in(map[string]string{"command": "cat C:/Users/me/AppData/Local/Temp/x.txt"}), RefNone},
		{".claude is neutral", in(map[string]string{"file_path": "/c/Users/me/.claude/projects/x.jsonl"}), RefNone},
		{"no path", in(map[string]string{"pattern": "foo"}), RefNone},
		{"naming the repository wins", in(map[string]string{"command": "cp C:/Work/elsewhere/a C:/Work/repo/b"}), RefThis},
		{"null", json.RawMessage("null"), RefNone},
		{"empty", nil, RefNone},
	} {
		if got := m.Match(c.input); got != c.want {
			t.Errorf("%s: got %v, want %v", c.name, got, c.want)
		}
	}
}

func TestMatcherRootsOutsideHome(t *testing.T) {
	// A repository under /tmp, /var, /mnt or /Volumes is found too.
	m := NewMatcher([]string{"/Volumes/ext/repo", "/var/lib/repo", "/tmp/t-1/repo", "/mnt/c/code/repo"})
	for _, c := range []struct {
		name  string
		input json.RawMessage
		want  Ref
	}{
		{"/Volumes", in(map[string]string{"file_path": "/Volumes/ext/repo/src/a.js"}), RefThis},
		{"/var in a command", in(map[string]string{"command": "cd /var/lib/repo && ls"}), RefThis},
		{"/tmp", in(map[string]string{"file_path": "/tmp/t-1/repo/x.js"}), RefThis},
		{"the root itself", in(map[string]string{"command": "cat /mnt/c/code/repo"}), RefThis},
		// The part #146 left: the "elsewhere" side knows these roots too, so a session moving
		// to another repository there stops counting for this one.
		{"sibling with the same prefix", in(map[string]string{"file_path": "/Volumes/ext/repo-other/a.js"}), RefOther},
		{"elsewhere under /var", in(map[string]string{"command": "cd /var/lib/other && make"}), RefOther},
		{"elsewhere under /mnt", in(map[string]string{"file_path": "/mnt/d/else/x.go"}), RefOther},
		{"sibling under /tmp", in(map[string]string{"command": "cat /tmp/t-1/repo2/x"}), RefNone},
	} {
		if got := m.Match(c.input); got != c.want {
			t.Errorf("%s: got %v, want %v", c.name, got, c.want)
		}
	}
	// /home worked before #146 already.
	h := NewMatcher([]string{"/home/coder/repo"})
	if got := h.Match(in(map[string]string{"command": "git -C /home/coder/repo log"})); got != RefThis {
		t.Errorf("/home: %v", got)
	}
	if got := h.Match(in(map[string]string{"command": "cat /home/coder/other/x"})); got != RefOther {
		t.Errorf("/home other: %v", got)
	}
}

func TestMatchAllAndSticky(t *testing.T) {
	m := NewMatcher([]string{"/home/u/repo"})
	this := in(map[string]string{"file_path": "/home/u/repo/a"})
	other := in(map[string]string{"file_path": "/home/u/else/a"})
	none := in(map[string]string{"pattern": "x"})
	if m.MatchAll([]json.RawMessage{other, this}) != RefThis || m.MatchAll([]json.RawMessage{none, other}) != RefOther || m.MatchAll(nil) != RefNone {
		t.Error("MatchAll")
	}
	var s Sticky
	steps := []struct {
		ref  Ref
		want bool
	}{{RefNone, false}, {RefThis, true}, {RefNone, true}, {RefNone, true}, {RefOther, false}, {RefNone, false}, {RefThis, true}}
	for i, st := range steps {
		if got := s.Step(st.ref); got != st.want {
			t.Errorf("step %d: got %v", i, got)
		}
	}
}

func TestWorktreeAdds(t *testing.T) {
	// Vectors from the earlier implementation.
	if got := WorktreeAdds("git -C C:/W/repo worktree add C:/W/wt -b feat/x origin/main", ""); !reflect.DeepEqual(got, []Add{{From: "C:/W/repo", Path: "C:/W/wt"}}) {
		t.Errorf("1: %v", got)
	}
	if got := WorktreeAdds("git -C /c/W/repo worktree add -B gaps/all /c/W/wt2 origin/gaps/all 2>&1 | tail -1", ""); !reflect.DeepEqual(got, []Add{{From: "/c/W/repo", Path: "/c/W/wt2"}}) {
		t.Errorf("2: %v", got)
	}
	got := WorktreeAdds("git worktree add --detach ../wt3 HEAD", "C:/W/repo")
	if len(got) != 1 || NormPath(got[0].Path) != "c:/w/wt3" {
		t.Errorf("3: %v", got)
	}
	if got := WorktreeAdds("git -C $R worktree add $P/x HEAD", ""); len(got) != 0 {
		t.Errorf("shell variable: %v", got)
	}
	if got := WorktreeAdds("git status", "/x"); len(got) != 0 {
		t.Errorf("no add: %v", got)
	}
	if got := WorktreeAdds(`git -C "C:/My Repo" worktree add "C:/wt" HEAD`, ""); len(got) != 1 || got[0].From != "C:/My Repo" || got[0].Path != "C:/wt" {
		t.Errorf("quoted: %v", got)
	}
	adds := AddsFromInputs([]json.RawMessage{in(map[string]string{"command": "git worktree add ../b"}), in(map[string]string{"file_path": "x"})}, "/home/u/a")
	if len(adds) != 1 || adds[0].Path != "/home/u/b" {
		t.Errorf("from inputs: %v", adds)
	}
}

func TestLearnRoots(t *testing.T) {
	adds := []Add{
		{From: "/w/wt1", Path: "/w/wt2"}, // made from a worktree learnt below: needs the fixed point
		{From: "/w/repo", Path: "/w/wt1"},
		{From: "/w/elsewhere", Path: "/w/wt9"},
	}
	got := LearnRoots(adds, []string{"/w/repo"})
	if !reflect.DeepEqual(got, []string{"/w/repo", "/w/wt1", "/w/wt2"}) {
		t.Errorf("got %v", got)
	}
}

// ---------- with git ----------

func git(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-c", "user.name=t", "-c", "user.email=t@example.com", "-c", "init.defaultBranch=main"}, args...)...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

func TestRepoAndWorktrees(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	base := t.TempDir()
	repo := filepath.Join(base, "repo")
	os.MkdirAll(filepath.Join(repo, "sub"), 0o755)
	git(t, repo, "init", "-q")
	os.WriteFile(filepath.Join(repo, "f.txt"), []byte("x"), 0o644)
	git(t, repo, "add", ".")
	git(t, repo, "commit", "-q", "-m", "init")
	git(t, repo, "branch", "feat/CAT-1-x")
	git(t, repo, "branch", "dev")
	wt := filepath.Join(base, "wt")
	git(t, repo, "worktree", "add", "-q", "-b", "feat/CAT-2", wt)

	r, err := Open(filepath.Join(repo, "sub"))
	if err != nil {
		t.Fatal(err)
	}
	if r.Linked {
		t.Error("the main checkout is not a linked worktree")
	}
	if len(r.Roots) != 2 {
		t.Errorf("roots = %v", r.Roots)
	}
	if !r.Branches["feat/CAT-1-x"] || !r.Branches["feat/CAT-2"] || r.Branches["dev"] || r.Branches["main"] {
		t.Errorf("branches = %v", r.Branches)
	}
	w, err := Open(wt)
	if err != nil {
		t.Fatal(err)
	}
	if !w.Linked || w.Common != r.Common || w.Current != "feat/CAT-2" {
		t.Errorf("worktree: linked=%v common=%q/%q current=%q", w.Linked, w.Common, r.Common, w.Current)
	}
	if got := r.WorktreeOf(filepath.Join(wt, "a", "b")); RealKey(got) != RealKey(wt) {
		t.Errorf("WorktreeOf = %q", got)
	}
	if got := r.WorktreeOf(filepath.Join(base, "else")); got != "" {
		t.Errorf("WorktreeOf elsewhere = %q", got)
	}

	// Rule 1: in the checkout, in a worktree, or a folder sharing the common dir.
	for _, c := range []struct {
		cwd  string
		want bool
	}{
		{repo, true}, {filepath.Join(repo, "sub"), true}, {wt, true},
		{filepath.ToSlash(wt), true}, {base, false}, {"", false},
	} {
		if got := r.FolderRule(c.cwd); got != c.want {
			t.Errorf("FolderRule(%q) = %v", c.cwd, got)
		}
	}
	// A worktree git does not list (made with --git-dir tricks) is found by its common dir.
	r2 := *r
	r2.Roots = []string{repo}
	r2.cwdCache = map[string]bool{}
	if !r2.FolderRule(wt) {
		t.Error("common-dir fallback")
	}

	// Rule 2: the folder is gone and the branch is one of the repository's.
	gone := filepath.Join(base, "removed-wt")
	for _, c := range []struct {
		cwd, branch string
		want        bool
	}{
		{gone, "feat/CAT-1-x", true},
		{gone, "main", false},
		{gone, "nope", false},
		{repo, "feat/CAT-1-x", false}, // still there: rule 1's business
		{"", "feat/CAT-1-x", false},
	} {
		if got := r.BranchRule(c.cwd, c.branch); got != c.want {
			t.Errorf("BranchRule(%q,%q) = %v", c.cwd, c.branch, got)
		}
	}

	// Evaluate gives every per-repository verdict; the owner is Tracker.Owners' (owner.go).
	m := NewMatcher(r.Roots)
	var s Sticky
	v := r.Evaluate(m, &s, base, "", []json.RawMessage{in(map[string]string{"command": "git -C " + filepath.ToSlash(repo) + " status"})})
	if v.Folder || v.Branch || !v.Paths || v.Ref != RefThis {
		t.Errorf("verdicts = %+v", v)
	}
	if _, err := Open(base); err == nil {
		t.Error("a folder outside git is refused")
	}
}
