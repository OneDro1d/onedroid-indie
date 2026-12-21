// SPDX-License-Identifier: Apache-2.0

package witnesson

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// fakeRepo builds a repository out of plain files: no git program anywhere.
func fakeRepo(t *testing.T, files map[string]string) string {
	t.Helper()
	top := t.TempDir()
	for name, body := range files {
		p := filepath.Join(top, ".git", filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return top
}

func TestReadRepoBranches(t *testing.T) {
	cases := []struct {
		name        string
		files       map[string]string
		cur, def    string
		tags        []string
		notTags     []string
		descendInto string
	}{
		{"origin HEAD names the default", map[string]string{
			"HEAD": "ref: refs/heads/feature/x\n", "refs/remotes/origin/HEAD": "ref: refs/remotes/origin/trunk\n"},
			"feature/x", "trunk", nil, nil, ""},
		{"no origin HEAD: a loose main", map[string]string{
			"HEAD": "ref: refs/heads/main\n", "refs/heads/main": "abc\n"}, "main", "main", nil, nil, ""},
		{"no origin HEAD: origin/main only", map[string]string{
			"HEAD": "ref: refs/heads/x\n", "refs/remotes/origin/main": "abc\n"}, "x", "main", nil, nil, ""},
		{"main in packed-refs", map[string]string{
			"HEAD": "ref: refs/heads/x\n", "packed-refs": "# pack-refs with: peeled fully-peeled sorted \nabc refs/heads/main\n"}, "x", "main", nil, nil, ""},
		{"master when there is no main", map[string]string{
			"HEAD": "ref: refs/heads/master\n", "refs/heads/master": "abc\n"}, "master", "master", nil, nil, ""},
		{"origin/master packed", map[string]string{
			"HEAD": "ref: refs/heads/x\n", "packed-refs": "abc refs/remotes/origin/master\n"}, "x", "master", nil, nil, ""},
		{"main wins over master", map[string]string{
			"HEAD": "ref: refs/heads/x\n", "refs/heads/master": "a\n", "refs/heads/main": "b\n"}, "x", "main", nil, nil, ""},
		{"neither: empty default", map[string]string{
			"HEAD": "ref: refs/heads/dev\n", "refs/heads/dev": "a\n"}, "dev", "", nil, nil, ""},
		{"detached HEAD has no current branch", map[string]string{
			"HEAD": "0123456789abcdef0123456789abcdef01234567\n", "refs/heads/main": "a\n"}, "", "main", nil, nil, ""},
		{"origin HEAD that is not a ref is ignored", map[string]string{
			"HEAD": "ref: refs/heads/main\n", "refs/remotes/origin/HEAD": "garbage\n", "refs/heads/main": "a\n"}, "main", "main", nil, nil, ""},
		{"loose and packed tags, peeled lines and comments skipped", map[string]string{
			"HEAD": "ref: refs/heads/main\n", "refs/tags/v1.0": "a\n", "refs/tags/rel/v2": "a\n",
			"packed-refs": "# pack-refs with: peeled\nabc refs/tags/v0.9\n^def\nabc refs/heads/other\n"},
			"main", "", []string{"v1.0", "rel/v2", "v0.9"}, []string{"other", "main", "def"}, ""},
		{"HEAD missing: everything empty", map[string]string{"refs/heads/main": "a\n"}, "", "main", nil, nil, ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			top := fakeRepo(t, c.files)
			got := ReadRepo(top)
			if got.CurrentBranch != c.cur || got.DefaultBranch != c.def {
				t.Fatalf("current %q default %q, want %q %q", got.CurrentBranch, got.DefaultBranch, c.cur, c.def)
			}
			for _, tag := range c.tags {
				if !got.Tags[tag] {
					t.Errorf("tag %q missing: %v", tag, got.Tags)
				}
			}
			for _, tag := range c.notTags {
				if got.Tags[tag] {
					t.Errorf("%q is not a tag", tag)
				}
			}
		})
	}
}

func TestReadRepoFromASubfolderAndWithNoRepo(t *testing.T) {
	top := fakeRepo(t, map[string]string{"HEAD": "ref: refs/heads/main\n", "refs/heads/main": "a\n"})
	sub := filepath.Join(top, "a", "b")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	if got := ReadRepo(sub); got.CurrentBranch != "main" || got.DefaultBranch != "main" {
		t.Fatalf("from a subfolder: %+v", got)
	}
	for _, dir := range []string{"", t.TempDir(), filepath.Join(top, "missing"), "relative/path"} {
		if got := ReadRepo(dir); got.CurrentBranch != "" && dir != filepath.Join(top, "missing") {
			t.Errorf("ReadRepo(%q) = %+v, want empty", dir, got)
		}
	}
	if got := ReadRepo(t.TempDir()); got.DefaultBranch != "" || len(got.Tags) != 0 {
		t.Fatalf("no repository: %+v", got)
	}
}

func TestReadRepoWorktreeFile(t *testing.T) {
	main := fakeRepo(t, map[string]string{
		"HEAD": "ref: refs/heads/main\n", "refs/heads/main": "a\n", "refs/tags/v1": "a\n",
		"worktrees/wt/HEAD": "ref: refs/heads/feat\n", "worktrees/wt/commondir": "../..\n"})
	wt := t.TempDir()
	gitdir := filepath.Join(main, ".git", "worktrees", "wt")
	if err := os.WriteFile(filepath.Join(wt, ".git"), []byte("gitdir: "+gitdir+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	got := ReadRepo(wt)
	if got.CurrentBranch != "feat" || got.DefaultBranch != "main" || !got.Tags["v1"] {
		t.Fatalf("worktree: %+v", got)
	}
	// a relative gitdir is read from the folder holding the .git file
	rel := t.TempDir()
	os.MkdirAll(filepath.Join(rel, "real"), 0o755)
	os.WriteFile(filepath.Join(rel, "real", "HEAD"), []byte("ref: refs/heads/r\n"), 0o644)
	os.WriteFile(filepath.Join(rel, ".git"), []byte("gitdir: real\n"), 0o644)
	if got := ReadRepo(rel); got.CurrentBranch != "r" {
		t.Fatalf("relative gitdir: %+v", got)
	}
}

func TestReadRepoIsBoundedAndNeverPanics(t *testing.T) {
	// a huge packed-refs is read only up to a limit; the tags before it are kept
	var b strings.Builder
	b.WriteString("abc refs/tags/early\n")
	for i := 0; i < 400000; i++ {
		fmt.Fprintf(&b, "abc refs/tags/t%d\n", i)
	}
	top := fakeRepo(t, map[string]string{"HEAD": "ref: refs/heads/main\n", "packed-refs": b.String()})
	got := ReadRepo(top)
	if !got.Tags["early"] {
		t.Fatal("the first tag was lost")
	}
	if len(got.Tags) > MaxTags {
		t.Fatalf("%d tags: more than the limit %d", len(got.Tags), MaxTags)
	}
	// more loose tag files than the limit
	files := map[string]string{"HEAD": "ref: refs/heads/main\n"}
	for i := 0; i < MaxRefFiles+300; i++ {
		files[fmt.Sprintf("refs/tags/v%d", i)] = "a\n"
	}
	got = ReadRepo(fakeRepo(t, files))
	if len(got.Tags) > MaxRefFiles {
		t.Fatalf("%d loose tags read: more than %d files", len(got.Tags), MaxRefFiles)
	}
	// a HEAD larger than the byte limit is not read whole and gives nothing, not a panic
	big := fakeRepo(t, map[string]string{"HEAD": "ref: refs/heads/" + strings.Repeat("a", 1<<20)})
	if got := ReadRepo(big); got.CurrentBranch != "" {
		t.Fatalf("an oversized HEAD gave a branch of %d bytes", len(got.CurrentBranch))
	}
	// garbage with control characters and a NUL
	junk := fakeRepo(t, map[string]string{"HEAD": "ref: refs/heads/a\x00b\n", "packed-refs": "\x00\x01\n\n ref\n"})
	if got := ReadRepo(junk); got.CurrentBranch != "" {
		t.Fatalf("junk branch %q", got.CurrentBranch)
	}
}

func TestReadRepoNeverFollowsASymlink(t *testing.T) {
	outside := t.TempDir()
	os.WriteFile(filepath.Join(outside, "secret"), []byte("ref: refs/heads/leaked\n"), 0o644)
	top := t.TempDir()
	os.MkdirAll(filepath.Join(top, ".git"), 0o755)
	if err := os.Symlink(filepath.Join(outside, "secret"), filepath.Join(top, ".git", "HEAD")); err != nil {
		t.Skip("no symlinks here")
	}
	if got := ReadRepo(top); got.CurrentBranch != "" {
		t.Fatalf("followed a symlinked HEAD: %q", got.CurrentBranch)
	}
	// a .git that is a link to a folder is not used either
	top2 := t.TempDir()
	real := fakeRepo(t, map[string]string{"HEAD": "ref: refs/heads/main\n"})
	os.Symlink(filepath.Join(real, ".git"), filepath.Join(top2, ".git"))
	if got := ReadRepo(top2); got.CurrentBranch != "" {
		t.Fatalf("followed a symlinked .git: %q", got.CurrentBranch)
	}
}

func TestCommandDirs(t *testing.T) {
	cases := []struct {
		name, cmd, cwd string
		want           []string
	}{
		{"no cd: the call's folder", `git push origin main`, "/w", []string{"/w"}},
		{"cd absolute &&", `cd /r && git push origin main`, "/w", []string{"/r"}},
		{"cd relative", `cd sub && git push`, "/w", []string{"/w/sub"}},
		{"cd quoted", `cd "/a b" && git push`, "/w", []string{"/a b"}},
		{"git -C", `git -C /r push origin main`, "/w", []string{"/r"}},
		{"git -C relative", `git -C ../x push`, "/w/y", []string{"/w/x"}},
		{"git -C after a cd", `cd /r && git -C s push`, "/w", []string{"/r/s"}},
		{"cd from a variable is not read", `cd $REPO && git push`, "/w", []string{"/w"}},
		{"cd with ~ is not read", `cd ~/x && git push`, "/w", []string{"/w"}},
		{"git -C from a variable", `git -C "$R" push`, "/w", []string{"/w"}},
		{"cd - is not read", `cd - && git push`, "/w", []string{"/w"}},
		{"two folders are both candidates", `echo hi && cd /r && git push`, "/w", []string{"/w", "/r"}},
		{"cd alone is not a candidate", `cd /r`, "/w", nil},
		{"empty cwd, absolute cd", `cd /r && git push`, "", []string{"/r"}},
		{"empty cwd, relative cd cannot be read", `cd s && git push`, "", []string{""}},
	}
	if goos == "windows" {
		t.Skip("these are Unix folders; Windows reads /r as R:\\ (TestCommandDirsReadsGitBashFoldersOnWindows)")
	}
	for _, c := range cases {
		got := CommandDirs(c.cmd, c.cwd)
		if strings.Join(got, "|") != strings.Join(c.want, "|") {
			t.Errorf("%s: CommandDirs(%q, %q) = %q, want %q", c.name, c.cmd, c.cwd, got, c.want)
		}
	}
}

func TestBuiltinListsAreExposed(t *testing.T) {
	cmds := BuiltinCommands()
	found := map[string]Kind{}
	for _, r := range cmds {
		found[r.Match] = r.Kind
	}
	for key, k := range map[string]Kind{"gh release create": KindRelease, "git push": KindRelease, "gh pr merge": KindPR,
		"buildctl ... push=true": KindDeploy, "helm upgrade": KindDeploy} {
		if found[key] != k {
			t.Errorf("BuiltinCommands lacks %q as %q", key, k)
		}
	}
	tools := map[string]Kind{}
	for _, r := range BuiltinTools() {
		tools[r.Match] = r.Kind
	}
	for key, k := range map[string]Kind{"engram_write": KindDoc, "publish": KindRelease, "release": KindRelease, "pull_request": KindPR} {
		if tools[key] != k {
			t.Errorf("BuiltinTools lacks %q as %q (%v)", key, k, tools)
		}
	}
	if !contains(BuiltinPaths(), ".md") || !contains(BuiltinPaths(), "docs/") || !contains(BuiltinExcluded(), "NOTES.md") || !contains(BuiltinExcluded(), ".claude/") {
		t.Errorf("paths %v excluded %v", BuiltinPaths(), BuiltinExcluded())
	}
}

func TestDryRunIsNotARelease(t *testing.T) {
	cases := []struct {
		cmd  string
		kind Kind
	}{
		{`npm publish --dry-run`, KindNone},
		{`npm publish -n`, KindRelease},              // -n is npm's --no-yes, not a dry run: it publishes
		{`npm publish --dry-run false`, KindRelease}, // npm reads "false" as the flag's value: it publishes
		{`npm publish --dry-run true`, KindNone},
		{`npm publish --dry-run=true`, KindNone},
		{`npm --dry-run publish`, KindNone},
		{`npm publish --access public --dry-run`, KindNone},
		{`npm publish --dry-run=false`, KindRelease},
		{`npm publish`, KindRelease},
		{`npm publish --tag next`, KindRelease},
		{`goreleaser release --snapshot`, KindNone},
		{`goreleaser release --clean --snapshot`, KindNone},
		{`goreleaser release --skip=publish`, KindNone},
		{`goreleaser release --skip=validate,publish`, KindNone},
		{`goreleaser release --skip publish`, KindNone},
		{`goreleaser release --skip-publish`, KindNone},
		{`goreleaser release --skip=validate`, KindRelease},
		{`goreleaser release --clean`, KindRelease},
		{`goreleaser release`, KindRelease},
		{`gh release create v1 --draft`, KindRelease},
		{`npm publish --dry-run && npm publish`, KindRelease},
		// kubectl, helm and gh read --dry-run as Go flags: alone, or =client|server|true; =none or =false is a real run
		{`kubectl apply --dry-run=client -f a.yaml`, KindNone},
		{`kubectl apply --dry-run=server -f a.yaml`, KindNone},
		{`kubectl apply --dry-run -f a.yaml`, KindNone},
		{`kubectl apply --dry-run=none -f a.yaml`, KindDeploy},
		{`kubectl create deployment x --image=y --dry-run=client -o yaml`, KindNone},
		{`kubectl set image deploy/x c=y --dry-run=client`, KindNone},
		{`kubectl rollout restart deploy/x --dry-run=server`, KindNone},
		{`kubectl apply -f a.yaml`, KindDeploy},
		{`helm upgrade --install x ./c --dry-run`, KindNone},
		{`helm install x ./c --dry-run=server`, KindNone},
		{`helm upgrade x ./c --dry-run=false`, KindDeploy},
		{`helm upgrade x ./c`, KindDeploy},
		{`gh pr create --dry-run --fill`, KindNone},
		{`gh pr create --fill`, KindPR},
		{`gh pr merge 4 --dry-run`, KindPR}, // gh pr merge has no dry run: the flag is not read
	}
	for _, c := range cases {
		if k, _ := BashKind(c.cmd, RepoInfo{}); k != c.kind {
			t.Errorf("%q: kind %q, want %q", c.cmd, k, c.kind)
		}
	}
}
