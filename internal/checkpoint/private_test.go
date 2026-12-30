// SPDX-License-Identifier: Apache-2.0

//go:build unix

package checkpoint

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

// The files these tests make are open to all unless a test says otherwise, whatever the umask of the machine is.
func init() { syscall.Umask(0o022) }

func mode(t *testing.T, p string) os.FileMode {
	t.Helper()
	fi, err := os.Lstat(p)
	if err != nil {
		t.Fatal(err)
	}
	return fi.Mode()
}

// A restored file is readable by no more people than the one taken, or the one it replaces, whatever the umask is.
func TestARestoredFileIsNoMoreReadable(t *testing.T) {
	for _, umask := range []int{0o022, 0o077} {
		t.Run(fmt.Sprintf("umask %03o", umask), func(t *testing.T) {
			old := syscall.Umask(umask)
			t.Cleanup(func() { syscall.Umask(old) })
			d := repo(t)
			type file struct {
				name             string
				taken, now, want os.FileMode // now 0: it is gone
			}
			files := []file{
				{"token.txt", 0o600, 0, 0o600},
				{"own.sh", 0o700, 0, 0o700},
				{"group.txt", 0o640, 0, 0o640},
				{"token-now-open.txt", 0o600, 0o644, 0o600},
				{"group-now-open.txt", 0o640, 0o644, 0o640},
				{"open-now-private.txt", 0o644, 0o600, 0o600},
				{"open-now-group.txt", 0o644, 0o640, 0o640},
				{"group-now-private.txt", 0o640, 0o600, 0o600},
				{"open.txt", 0o644, 0, 0o644 &^ os.FileMode(umask)},
				{"open.sh", 0o755, 0, 0o755 &^ os.FileMode(umask)},
				{"kept.txt", 0o600, 0, 0o600},   // committed, and unchanged when the session starts
				{"staged.txt", 0o600, 0, 0o600}, // staged, never committed
				{"kept-now-open.txt", 0o640, 0o644, 0o640},
			}
			put := func(name, body string, m os.FileMode) {
				p := filepath.Join(d, name)
				write(t, p, body)
				if err := os.Chmod(p, m); err != nil {
					t.Fatal(err)
				}
			}
			for _, f := range files {
				put(f.name, "synthetic "+f.name, f.taken)
			}
			git(t, d, "add", "kept.txt", "kept-now-open.txt")
			git(t, d, "commit", "-q", "-m", "two")
			git(t, d, "add", "staged.txt")
			cp := take(t, d, Default)
			store := t.TempDir() // as the command reads it: through the kit's store
			if err := Append(store, cp); err != nil {
				t.Fatal(err)
			}
			cp, err := Find(store, sess, -1)
			if err != nil {
				t.Fatal(err)
			}
			for _, f := range files {
				p := filepath.Join(d, f.name)
				if err := os.Remove(p); err != nil {
					t.Fatal(err)
				}
				if f.now != 0 {
					put(f.name, "changed", f.now)
				}
				if _, err := Restore(kitHome, cp, p, time.Now()); err != nil {
					t.Fatal(err)
				}
				if got := mode(t, p); got != f.want || read(t, p) != "synthetic "+f.name {
					t.Errorf("%s, taken as %v, now %v: came back as %v, want %v", f.name, f.taken, f.now, got, f.want)
				}
			}
		})
	}
}

// A link put at the file's name, or in place of its folder, after the check is not written through.
func TestRestoreDoesNotWriteThroughALinkPutThereMeanwhile(t *testing.T) {
	for name, plant := range map[string]func(t *testing.T, d, out string){
		"at the name": func(t *testing.T, d, out string) {
			if err := os.Symlink(filepath.Join(out, "y.go"), filepath.Join(d, "src", "deep", "y.go")); err != nil {
				t.Fatal(err)
			}
		},
		"at the name, to a file of the worktree": func(t *testing.T, d, out string) {
			if err := os.Symlink(filepath.Join("..", "..", "a.txt"), filepath.Join(d, "src", "deep", "y.go")); err != nil {
				t.Fatal(err)
			}
		},
		"for the folder": func(t *testing.T, d, out string) {
			if err := os.Rename(filepath.Join(d, "src", "deep"), filepath.Join(d, "src", "was")); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(out, filepath.Join(d, "src", "deep")); err != nil {
				t.Fatal(err)
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			d, out := repo(t), t.TempDir()
			cp := take(t, d, Default)
			p := filepath.Join(d, "src", "deep", "y.go")
			os.Remove(p)
			beside := read(t, filepath.Join(d, "a.txt"))
			planted := false
			betweenCheckAndWrite = func() { planted = true; plant(t, d, out) }
			t.Cleanup(func() { betweenCheckAndWrite = func() {} })
			if _, err := Restore(kitHome, cp, p, time.Now()); err == nil {
				t.Error("no error")
			}
			if left, _ := os.ReadDir(out); len(left) != 0 || !planted {
				t.Fatalf("written outside the worktree: %v (planted %v)", left, planted)
			}
			if read(t, filepath.Join(d, "a.txt")) != beside {
				t.Error("another file of the worktree was written through the link")
			}
		})
	}
}

// again is cp as the restore command reads it: through the kit's store.
func again(t *testing.T, cp *Checkpoint) *Checkpoint {
	t.Helper()
	store := t.TempDir()
	if err := Append(store, cp); err != nil {
		t.Fatal(err)
	}
	cp, err := Find(store, sess, -1)
	if err != nil {
		t.Fatal(err)
	}
	return cp
}

func setMode(t *testing.T, p string, m os.FileMode) {
	t.Helper()
	if err := os.Chmod(p, m); err != nil {
		t.Fatal(err)
	}
}

func setUmask(t *testing.T, m int) {
	old := syscall.Umask(m)
	t.Cleanup(func() { syscall.Umask(old) })
}

// A folder that not everybody could enter comes back as it was; when it is open now, the files made in it are not.
func TestAFileOfAClosedFolderIsNoMoreReadable(t *testing.T) {
	setUmask(t, 0o022)
	for name, c := range map[string]struct {
		folder  os.FileMode // as taken
		now     os.FileMode // 0: the folder is gone
		commit  bool
		wantDir os.FileMode
		want    os.FileMode
	}{
		"gone":                            {0o700, 0, false, 0o700, 0o644},
		"gone, its files committed":       {0o700, 0, true, 0o700, 0o644},
		"gone, open to the group":         {0o750, 0, false, 0o750, 0o644},
		"gone, only its names private":    {0o711, 0, false, 0o711, 0o644},
		"open now":                        {0o700, 0o755, false, 0o755, 0o600},
		"open now, its files committed":   {0o700, 0o755, true, 0o755, 0o600},
		"open to the group now":           {0o700, 0o750, false, 0o750, 0o600},
		"was open to the group, open now": {0o750, 0o755, false, 0o755, 0o640},
		"still closed":                    {0o700, 0o700, false, 0o700, 0o644},
		"was open, gone":                  {0o755, 0, false, 0o755, 0o644},
		"was open, closed now":            {0o755, 0o700, false, 0o700, 0o644},
	} {
		d := repo(t)
		setMode(t, d, 0o755)
		dir, p := filepath.Join(d, "conf"), filepath.Join(d, "conf", "deep", "a.txt")
		write(t, p, "synthetic\n")
		if c.commit {
			git(t, d, "add", "conf")
			git(t, d, "commit", "-q", "-m", "two")
		}
		setMode(t, dir, c.folder)
		cp := again(t, take(t, d, Default))
		if c.now == 0 {
			os.RemoveAll(dir)
		} else {
			os.Remove(p)
			setMode(t, dir, c.now)
		}
		if _, err := Restore(kitHome, cp, d, time.Now()); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if got := mode(t, p); got != c.want || read(t, p) != "synthetic\n" {
			t.Errorf("%s: the file came back as %v, want %v", name, got, c.want)
		}
		if got := mode(t, dir).Perm(); got != c.wantDir {
			t.Errorf("%s: the folder is %v, want %v", name, got, c.wantDir)
		}
		if got := mode(t, filepath.Dir(p)).Perm(); got != 0o755 {
			t.Errorf("%s: the open folder in it is %v", name, got)
		}
	}
}

// The worktree itself was closed and is open now: what comes back is not open.
func TestAFileOfAClosedWorktreeIsNoMoreReadable(t *testing.T) {
	setUmask(t, 0o022)
	d := repo(t)
	setMode(t, d, 0o700)
	cp := again(t, take(t, d, Default))
	setMode(t, d, 0o755)
	p := filepath.Join(d, "a.txt")
	os.Remove(p)
	if _, err := Restore(kitHome, cp, p, time.Now()); err != nil {
		t.Fatal(err)
	}
	if got := mode(t, p); got != 0o600 {
		t.Errorf("it came back as %v", got)
	}
}

// inGit is every object the repository holds, one after the other.
func inGit(t *testing.T, d string) string {
	t.Helper()
	return git(t, d, "cat-file", "--batch-all-objects", "--batch")
}

// The snapshot names no file whose content is not in the repository: git gc, repack and push --mirror would stop on it.
func TestGitCanKeepASnapshotThatLeftPrivateFilesOut(t *testing.T) {
	d := repo(t)
	for _, name := range []string{"new.key", "a.txt", "meant.key", "staged.key"} { // new, changed since the commit, add -N, changed since add
		write(t, filepath.Join(d, name), "first content of "+name)
		setMode(t, filepath.Join(d, name), 0o600)
	}
	git(t, d, "add", "-N", "meant.key")
	git(t, d, "add", "staged.key")
	write(t, filepath.Join(d, "staged.key"), "second content of staged.key")
	home := t.TempDir()
	cp, err := Take(home, d, sess, time.Now(), Default)
	if err != nil {
		t.Fatal(err)
	}
	w, err := cp.private(home)
	if err != nil || len(w.files) != 4 {
		t.Fatalf("private files: %v, %v; want 4", w.files, err)
	}
	bare := t.TempDir()
	git(t, bare, "init", "-q", "--bare")
	for _, args := range [][]string{{"fsck", "--full", "--strict"}, {"push", "-q", "--mirror", bare}, {"repack", "-adq"}, {"gc", "-q", "--prune=now"}} {
		git(t, d, args...)
	}
	git(t, bare, "rev-parse", "--verify", cp.Ref)
}

// The content of a file that not everybody could read does not go into the repository, and comes back from the kit's home.
func TestAPrivateFilesContentStaysOutOfTheRepository(t *testing.T) {
	setUmask(t, 0o022)
	d := repo(t)
	setMode(t, d, 0o755)
	for name, m := range map[string]os.FileMode{"new.key": 0o600, "group.key": 0o640, "a.txt": 0o600, "open.txt": 0o644, "run.sh": 0o700} {
		write(t, filepath.Join(d, name), "content of "+name)
		setMode(t, filepath.Join(d, name), m)
	}
	write(t, filepath.Join(d, "closed", "deep", "in.txt"), "content of in.txt")
	setMode(t, filepath.Join(d, "closed"), 0o700)
	home := t.TempDir()
	snapshot := func() *Checkpoint {
		cp, err := Take(home, d, sess, time.Now(), Default)
		if err != nil {
			t.Fatal(err)
		}
		return cp
	}
	private := map[string]os.FileMode{"new.key": 0o600, "group.key": 0o640, "a.txt": 0o600, "run.sh": 0o700, "closed/deep/in.txt": 0o644}
	first := again(t, snapshot())
	held := inGit(t, d)
	if !strings.Contains(held, "content of open.txt") {
		t.Fatal("the objects do not hold the open file: this looks at the wrong thing")
	}
	for p := range private {
		if strings.Contains(held, "content of "+filepath.Base(p)) {
			t.Errorf("the repository holds the content of %s", p)
		}
	}
	// its own files, and open.txt, new.txt, y.go, b.txt, c.txt; d.txt is gone
	if first.Files != 12 || first.Changed != 10 || len(first.Skipped) != 0 {
		t.Errorf("files %d, changed %d, skipped %v", first.Files, first.Changed, first.Skipped)
	}
	want := int64(len("content of open.txt" + "untracked work\n" + "package deep // untracked\n" + "b edited, not staged\n"))
	for p := range private {
		want += int64(len("content of " + filepath.Base(p)))
	}
	if second := snapshot(); second.NewBytes != 0 || first.NewBytes != want {
		t.Errorf("new bytes: %d, want %d; then %d, want 0", first.NewBytes, want, second.NewBytes)
	}
	filepath.WalkDir(filepath.Join(home, PrivateDir), func(p string, e fs.DirEntry, err error) error {
		if err != nil {
			t.Fatal(err)
		}
		if got := mode(t, p); got.Perm()&0o077 != 0 {
			t.Errorf("%s in the kit's home is %v", p, got)
		}
		return nil
	})
	for p := range private {
		os.Remove(filepath.Join(d, p))
	}
	write(t, filepath.Join(d, "new.key"), "changed")
	for round, wrote := range []int{len(private), 0} {
		res, err := Restore(home, first, d, time.Now())
		if err != nil {
			t.Fatal(err)
		}
		n := 0
		for _, r := range res {
			if !r.Unchanged {
				n++
			}
			if (r.Backup != "") != (round == 0 && r.Path == "new.key") {
				t.Errorf("round %d: %+v", round, r)
			}
		}
		if n != wrote || len(res) != first.Files {
			t.Errorf("round %d: %d of %d written, want %d of %d", round, n, len(res), wrote, first.Files)
		}
	}
	for p, m := range private {
		if got := mode(t, filepath.Join(d, p)); got != m || read(t, filepath.Join(d, p)) != "content of "+filepath.Base(p) {
			t.Errorf("%s came back as %v with %q", p, got, read(t, filepath.Join(d, p)))
		}
	}
}

// A linked worktree in a closed folder: its git folder is elsewhere, and others may be able to enter that.
func TestAClosedLinkedWorktreesContentStaysOutOfTheRepository(t *testing.T) {
	setUmask(t, 0o022)
	d := repo(t)
	linked := filepath.Join(t.TempDir(), "linked")
	git(t, d, "worktree", "add", "-q", linked)
	write(t, filepath.Join(linked, "more.txt"), "content of more.txt")
	setMode(t, linked, 0o700)
	cp := again(t, take(t, linked, Default))
	if strings.Contains(inGit(t, d), "content of more.txt") {
		t.Error("the repository holds it")
	}
	p := filepath.Join(linked, "more.txt")
	os.Remove(p)
	if _, err := Restore(kitHome, cp, p, time.Now()); err != nil || read(t, p) != "content of more.txt" {
		t.Errorf("%v", err)
	}
}

// The same when a folder above the linked worktree is closed, unless the git folder is behind it too.
func TestAClosedFolderAboveALinkedWorktree(t *testing.T) {
	isolate(t)
	setUmask(t, 0o022)
	for _, c := range []struct {
		name, repo, linked, closed string
		held                       bool // by the repository
	}{
		{"above the worktree alone", "open/repo", "mine/linked", "mine", false},
		{"two folders up", "open/repo", "mine/deep/linked", "mine", false},
		{"above both", "mine/repo", "mine/linked", "mine", true},
		{"above the repository alone", "mine/repo", "open/linked", "mine", true},
		{"none", "open/repo", "mine/linked", "", true},
	} {
		base := t.TempDir()
		d, linked := filepath.Join(base, c.repo), filepath.Join(base, c.linked)
		write(t, filepath.Join(d, "a.txt"), "a")
		git(t, d, "init", "-q")
		git(t, d, "add", ".")
		git(t, d, "commit", "-qm", "one")
		os.MkdirAll(filepath.Dir(linked), 0o755)
		git(t, d, "worktree", "add", "-q", linked)
		p := filepath.Join(linked, "more.txt")
		write(t, p, "content of more.txt")
		if c.closed != "" {
			setMode(t, filepath.Join(base, c.closed), 0o700)
		}
		cp := again(t, take(t, linked, Default))
		if held := strings.Contains(inGit(t, d), "content of more.txt"); held != c.held {
			t.Errorf("%s: the repository holds it: %v", c.name, held)
		}
		os.Remove(p)
		if _, err := Restore(kitHome, cp, p, time.Now()); err != nil || read(t, p) != "content of more.txt" || mode(t, p) != 0o644 {
			t.Errorf("%s: %v, %v", c.name, err, mode(t, p))
		}
	}
}

// Where a link in a closed folder leads, and its name, do not go into the repository. An open link is git's.
func TestALinkInAClosedFolderStaysOutOfTheRepository(t *testing.T) {
	setUmask(t, 0o022)
	d := repo(t)
	hidden, open := filepath.Join(d, "closed", "hiddenname"), filepath.Join(d, "openname")
	write(t, filepath.Join(d, "closed", "x.txt"), "x")
	if err := os.Symlink("leads-to-hidden", hidden); err != nil {
		t.Skip("no links here: ", err)
	}
	if err := os.Symlink("leads-to-open", open); err != nil {
		t.Fatal(err)
	}
	setMode(t, filepath.Join(d, "closed"), 0o700)
	cp := again(t, take(t, d, Default))
	held := inGit(t, d)
	if strings.Contains(held, "leads-to-hidden") || strings.Contains(held, "hiddenname") || !strings.Contains(held, "leads-to-open") {
		t.Error("the repository holds the hidden link, or not the open one")
	}
	if res, err := Restore(kitHome, cp, hidden, time.Now()); err != nil || len(res) != 1 || !res[0].Unchanged {
		t.Errorf("unchanged: %+v, %v", res, err)
	}
	os.Remove(hidden)
	os.Remove(open)
	if _, err := Restore(kitHome, cp, d, time.Now()); err != nil {
		t.Fatal(err)
	}
	for p, want := range map[string]string{hidden: "leads-to-hidden", open: "leads-to-open"} {
		if to, err := os.Readlink(p); err != nil || to != want {
			t.Errorf("%s leads to %q, %v", p, to, err)
		}
	}
}

// A name that is not UTF-8 is a name like any other.
func TestANameThatIsNotUTF8(t *testing.T) {
	setUmask(t, 0o022)
	d := repo(t)
	key, big := filepath.Join(d, "k\xffy"), filepath.Join(d, "b\xffg")
	if err := os.WriteFile(key, []byte("synthetic"), 0o600); err != nil {
		t.Skip("this file system takes no such name: ", err)
	}
	write(t, filepath.Join(d, "k\xfey"), "another")
	write(t, big, "small")
	git(t, d, "add", "b\xffg")
	write(t, big, strings.Repeat("large", 100))
	dir := filepath.Join(d, "d\xffr")
	write(t, filepath.Join(dir, "in.txt"), "synthetic")
	setMode(t, dir, 0o700)
	cp := again(t, take(t, d, Limits{MaxFile: 300, MaxTotal: 1 << 20, Budget: Default.Budget}))
	os.Remove(key)
	os.RemoveAll(dir)
	for _, p := range []string{key, dir} {
		if _, err := Restore(kitHome, cp, p, time.Now()); err != nil {
			t.Fatalf("%q: %v", p, err)
		}
	}
	if mode(t, key) != 0o600 || read(t, key) != "synthetic" || mode(t, dir).Perm() != 0o700 {
		t.Errorf("the file came back as %v, its folder as %v", mode(t, key), mode(t, dir))
	}
	// one that was too large to take is not replaced by what the index has
	if _, err := Restore(kitHome, cp, big, time.Now()); err == nil || !strings.Contains(err.Error(), "not captured") {
		t.Errorf("%v", err)
	}
}

// A file with the bytes it had that more people can read since is closed again.
func TestAnUnchangedFileThatWasOpenedIsClosedAgain(t *testing.T) {
	setUmask(t, 0o022)
	d := repo(t)
	p, same := filepath.Join(d, "token.txt"), filepath.Join(d, "same.txt")
	write(t, p, "synthetic")
	setMode(t, p, 0o600)
	write(t, same, "open")
	cp := again(t, take(t, d, Default))
	setMode(t, p, 0o644)
	for _, f := range []struct {
		p         string
		want      os.FileMode
		unchanged bool
	}{{p, 0o600, false}, {p, 0o600, true}, {same, 0o644, true}} {
		res, err := Restore(kitHome, cp, f.p, time.Now())
		if err != nil || len(res) != 1 || res[0].Unchanged != f.unchanged || res[0].Backup != "" || mode(t, f.p) != f.want {
			t.Errorf("%s: %+v %v %v", f.p, res, err, mode(t, f.p))
		}
	}
}

// An unchanged file in a folder that somebody has opened since is left as it is.
func TestAnUnchangedFileInAFolderOpenedSinceIsLeftAlone(t *testing.T) {
	setUmask(t, 0o022)
	d := repo(t)
	p := filepath.Join(d, "conf", "a.txt")
	write(t, p, "synthetic")
	setMode(t, filepath.Dir(p), 0o700)
	cp := again(t, take(t, d, Default))
	setMode(t, filepath.Dir(p), 0o755)
	res, err := Restore(kitHome, cp, p, time.Now())
	if err != nil || len(res) != 1 || !res[0].Unchanged || mode(t, p) != 0o644 {
		t.Errorf("%+v %v %v", res, err, mode(t, p))
	}
}

// When what the checkpoint kept of private files is gone or changed, restore says so and writes nothing.
func TestRestoreWithoutThePrivateFilesSaysSo(t *testing.T) {
	setUmask(t, 0o022)
	for name, harm := range map[string]func(p string) error{
		"gone":    os.Remove,
		"changed": func(p string) error { return os.WriteFile(p, []byte(`{"files":[]}`), 0o600) },
	} {
		for _, what := range []string{"the list", "the content"} {
			d, home := repo(t), t.TempDir()
			p := filepath.Join(d, "a.txt") // committed: git has an older version of it, open to all
			write(t, p, "synthetic")
			setMode(t, p, 0o600)
			cp, err := Take(home, d, sess, time.Now(), Default)
			if err != nil {
				t.Fatal(err)
			}
			sum := cp.PrivateList
			if what == "the content" {
				then, err := cp.private(home)
				if err != nil {
					t.Fatal(err)
				}
				sum = then.files["a.txt"].SHA256
			}
			if err := harm(filepath.Join(home, PrivateDir, sum[:2], sum)); err != nil {
				t.Fatal(err)
			}
			os.Remove(p)
			if _, err := Restore(home, cp, p, time.Now()); err == nil {
				t.Errorf("%s %s: no error", what, name)
			}
			if _, err := os.Lstat(p); !errors.Is(err, fs.ErrNotExist) {
				t.Errorf("%s %s: something was written", what, name)
			}
		}
	}
}

// A file kept once and damaged since is kept again.
func TestDamagedContentIsKeptAgain(t *testing.T) {
	home := t.TempDir()
	sum, _, err := put(home, []byte("synthetic"))
	if err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(home, PrivateDir, sum[:2], sum), []byte("synthetix"), 0o600)
	if _, fresh, err := put(home, []byte("synthetic")); err != nil || !fresh {
		t.Errorf("fresh %v, %v", fresh, err)
	}
	if b, err := get(home, sum); err != nil || string(b) != "synthetic" {
		t.Errorf("%q %v", b, err)
	}
}

// The kit's home inside the worktree does not take in what it kept before.
func TestTheKitsHomeInTheWorktreeIsNotTakenAgain(t *testing.T) {
	d := repo(t)
	home := filepath.Join(d, "kit")
	write(t, filepath.Join(d, "token.txt"), "synthetic")
	setMode(t, filepath.Join(d, "token.txt"), 0o600)
	var n [3]int
	for i := range n {
		cp, err := Take(home, d, sess, time.Now(), Default)
		if err != nil {
			t.Fatal(err)
		}
		n[i] = cp.Files
	}
	if n[1] != n[0] || n[2] != n[0] {
		t.Errorf("files taken: %v", n)
	}
}

// A private file that cannot be read is named, and the rest is taken.
func TestAPrivateFileThatCannotBeRead(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("root reads every file")
	}
	d := repo(t)
	write(t, filepath.Join(d, "none.txt"), "synthetic")
	setMode(t, filepath.Join(d, "none.txt"), 0)
	cp := take(t, d, Default)
	if len(cp.Skipped) != 1 || cp.Skipped[0].Path != "none.txt" || cp.Skipped[0].Reason != "could not be read" {
		t.Errorf("%+v", cp.Skipped)
	}
}

// A checkpoint from before the kit kept such a list still restores.
func TestAnOlderCheckpointRestores(t *testing.T) {
	d := repo(t)
	cp := take(t, d, Default)
	cp.PrivateList = ""
	p := filepath.Join(d, "a.txt")
	os.Remove(p)
	if _, err := Restore(t.TempDir(), cp, p, time.Now()); err != nil || read(t, p) != "a committed\n" {
		t.Errorf("%v", err)
	}
}
