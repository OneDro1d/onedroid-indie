package attrib

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/OneDro1d/onedroid-indie/internal/gitx"
)

// linkedRepo makes a repository under <base>/real and returns it as reached through the
// symbolic link <base>/link (as a macOS /var or /tmp path reaches /private/...), so the
// test is about links whatever TMPDIR is. git prints the real folder; a transcript, a cwd and
// a command name the linked one.
func linkedRepo(t *testing.T) (base, linkRepo, realRepo string) {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	base = t.TempDir()
	realDir := filepath.Join(base, "real")
	os.MkdirAll(filepath.Join(realDir, "repo", "sub"), 0o755)
	if err := os.Symlink(realDir, filepath.Join(base, "link")); err != nil {
		t.Skip("no symbolic links here: " + err.Error())
	}
	realRepo = gitx.ResolveLinks(filepath.Join(realDir, "repo")) // t.TempDir may itself be reached through a link
	linkRepo = filepath.Join(base, "link", "repo")
	git(t, realRepo, "init", "-q")
	os.WriteFile(filepath.Join(realRepo, "f.txt"), []byte("x"), 0o644)
	git(t, realRepo, "add", ".")
	git(t, realRepo, "commit", "-q", "-m", "init")
	return
}

// The checkout git lists is the real folder; a path through a link into it is in it.
func TestWorktreeOfThroughALink(t *testing.T) {
	_, linkRepo, realRepo := linkedRepo(t)
	r, err := Open(filepath.Join(linkRepo, "sub"))
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{
		filepath.Join(linkRepo, "sub", "x.go"),
		filepath.Join(linkRepo, "not", "written", "yet.go"),
		linkRepo,
	} {
		if got := r.WorktreeOf(p); RealKey(got) != RealKey(realRepo) || got == "" {
			t.Errorf("WorktreeOf(%q) = %q, want the checkout %q", p, got, realRepo)
		}
	}
	if !r.FolderRule(filepath.Join(linkRepo, "gone", "dir")) {
		t.Error("FolderRule: a folder under the checkout, named through a link, is in it")
	}
}

// A tool input naming the repository through a link names the repository.
func TestMatcherThroughALink(t *testing.T) {
	base, linkRepo, _ := linkedRepo(t)
	r, err := Open(linkRepo)
	if err != nil {
		t.Fatal(err)
	}
	m := NewMatcher(r.Roots)
	for name, input := range map[string]map[string]string{
		"git -C":         {"command": "git -C " + filepath.ToSlash(linkRepo) + " status"},
		"a file to make": {"file_path": filepath.ToSlash(filepath.Join(linkRepo, "sub", "new.go"))},
	} {
		b, _ := json.Marshal(input)
		if got := m.Match(b); got != RefThis {
			t.Errorf("%s: Match = %v, want RefThis", name, got)
		}
	}
	// A path outside the repository, linked or not, still is not it.
	b, _ := json.Marshal(map[string]string{"file_path": filepath.ToSlash(filepath.Join(base, "link", "else", "x"))})
	if got := m.Match(b); got == RefThis {
		t.Errorf("a sibling folder through the link matched the repository")
	}
}

// A worktree made from a folder named through a link belongs to the repository.
func TestLearnRootsThroughALink(t *testing.T) {
	base, linkRepo, realRepo := linkedRepo(t)
	made := filepath.Join(base, "made-wt")
	got := LearnRoots([]Add{{From: linkRepo, Path: made}}, []string{realRepo})
	if len(got) != 2 {
		t.Errorf("roots = %v, want the made worktree learned", got)
	}
}
