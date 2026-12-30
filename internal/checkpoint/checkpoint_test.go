// SPDX-License-Identifier: Apache-2.0

package checkpoint

import (
	"crypto/sha256"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

const sess = "0f0e0d0c-1111-2222-3333-444455556666"

// git runs git in dir for a test, with no user or system config able to change the outcome.
func git(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %s: %v\n%s", strings.Join(args, " "), err, out)
	}
	return strings.TrimSpace(string(out))
}

func isolate(t *testing.T) {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	t.Setenv("GIT_AUTHOR_NAME", "dev")
	t.Setenv("GIT_AUTHOR_EMAIL", "dev@example.org")
	t.Setenv("GIT_COMMITTER_NAME", "dev")
	t.Setenv("GIT_COMMITTER_EMAIL", "dev@example.org")
}

func write(t *testing.T, path, body string) {
	t.Helper()
	os.MkdirAll(filepath.Dir(path), 0o755)
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func read(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func fileHash(t *testing.T, path string) [32]byte {
	b, _ := os.ReadFile(path)
	return sha256.Sum256(b)
}

// repo: a committed history, then the state a developer leaves before starting the agent: an
// unstaged edit, a staged edit, an untracked file, an ignored file and a deleted tracked file.
func repo(t *testing.T) string {
	t.Helper()
	isolate(t)
	d := t.TempDir()
	git(t, d, "init", "-q", "-b", "main")
	write(t, filepath.Join(d, "a.txt"), "a committed\n")
	write(t, filepath.Join(d, "b.txt"), "b committed\n")
	write(t, filepath.Join(d, "c.txt"), "c committed\n")
	write(t, filepath.Join(d, "d.txt"), "d committed\n")
	write(t, filepath.Join(d, ".gitignore"), "*.log\n")
	write(t, filepath.Join(d, "src", "deep", "x.go"), "package deep\n")
	git(t, d, "add", "-A")
	git(t, d, "commit", "-q", "-m", "one")
	write(t, filepath.Join(d, "b.txt"), "b edited, not staged\n")
	write(t, filepath.Join(d, "c.txt"), "c edited and staged\n")
	git(t, d, "add", "c.txt")
	write(t, filepath.Join(d, "new.txt"), "untracked work\n")
	write(t, filepath.Join(d, "src", "deep", "y.go"), "package deep // untracked\n")
	write(t, filepath.Join(d, "debug.log"), "ignored\n")
	os.Remove(filepath.Join(d, "d.txt"))
	return d
}

func take(t *testing.T, dir string, lim Limits) *Checkpoint {
	t.Helper()
	cp, err := Take(kitHome, dir, sess, time.Now(), lim)
	if err != nil {
		t.Fatalf("Take: %v", err)
	}
	return cp
}

// Every file as it was at session start comes back, untracked included, after the agent
// overwrote or deleted it with Bash. Ignored files are not taken; a file deleted before the start
// is not in the checkpoint.
func TestRestoresSessionStartState(t *testing.T) {
	d := repo(t)
	cp := take(t, d, Default)
	if cp.Commit == "" || !strings.HasPrefix(cp.Ref, "refs/valor/checkpoints/"+sess+"/") {
		t.Fatalf("checkpoint %+v", cp)
	}
	// What an agent's shell does, which no edit tool's undo sees.
	write(t, filepath.Join(d, "b.txt"), "clobbered\n")
	write(t, filepath.Join(d, "c.txt"), "clobbered\n")
	os.Remove(filepath.Join(d, "new.txt"))
	os.RemoveAll(filepath.Join(d, "src"))

	for path, want := range map[string]string{
		"a.txt": "a committed\n", "b.txt": "b edited, not staged\n", "c.txt": "c edited and staged\n",
		"new.txt": "untracked work\n",
	} {
		if _, err := Restore(kitHome, cp, filepath.Join(d, path), time.Now()); err != nil {
			t.Fatalf("restore %s: %v", path, err)
		}
		if got := read(t, filepath.Join(d, path)); got != want {
			t.Errorf("%s = %q, want %q", path, got, want)
		}
	}
	// A whole folder.
	res, err := Restore(kitHome, cp, filepath.Join(d, "src"), time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if len(res) != 2 || read(t, filepath.Join(d, "src", "deep", "y.go")) != "package deep // untracked\n" {
		t.Fatalf("folder restore: %+v", res)
	}
	for _, p := range []string{"debug.log", "d.txt"} {
		if _, err := Restore(kitHome, cp, filepath.Join(d, p), time.Now()); err == nil {
			t.Errorf("%s restored, but it was not in the worktree's tracked or untracked files", p)
		}
	}
}

// Taking a checkpoint changes nothing the developer can see: not the index, not HEAD,
// not a branch, not the status, not the stash.
func TestTakeLeavesTheRepositoryAlone(t *testing.T) {
	d := repo(t)
	idx := filepath.Join(d, ".git", "index")
	beforeIdx, beforeStatus, beforeHead := fileHash(t, idx), git(t, d, "status", "--porcelain"), git(t, d, "rev-parse", "HEAD")
	beforeBranches := git(t, d, "for-each-ref", "refs/heads", "refs/tags", "refs/stash")
	take(t, d, Default)
	if fileHash(t, idx) != beforeIdx {
		t.Error("the index changed")
	}
	if got := git(t, d, "status", "--porcelain"); got != beforeStatus {
		t.Errorf("status changed:\n%s\nwas\n%s", got, beforeStatus)
	}
	if git(t, d, "rev-parse", "HEAD") != beforeHead || git(t, d, "for-each-ref", "refs/heads", "refs/tags", "refs/stash") != beforeBranches {
		t.Error("HEAD, a branch, a tag or the stash changed")
	}
}

// Unchanged files cost nothing. A second checkpoint of the same tree adds no objects and
// gets the next number.
func TestDeduplicatedAndNumbered(t *testing.T) {
	d := repo(t)
	first := take(t, d, Default)
	second := take(t, d, Default)
	if first.N != 0 || second.N != 1 || first.Ref == second.Ref {
		t.Fatalf("numbers %d %d refs %s %s", first.N, second.N, first.Ref, second.Ref)
	}
	if second.NewBytes != 0 {
		t.Errorf("second checkpoint of an unchanged tree cost %d bytes", second.NewBytes)
	}
	if first.Tree != second.Tree {
		t.Errorf("same worktree, different trees %s %s", first.Tree, second.Tree)
	}
	if first.Files != 7 { // a b c .gitignore x.go new.txt y.go (d.txt deleted, debug.log ignored)
		t.Errorf("files = %d, want 7", first.Files)
	}
}

// The size caps. A file over the per-file cap is listed as skipped with its reason, and
// restoring it says so instead of quietly bringing back its committed version.
func TestCapsSkipAndSaySo(t *testing.T) {
	d := repo(t)
	write(t, filepath.Join(d, "big.bin"), strings.Repeat("x", 4096))
	write(t, filepath.Join(d, "a.txt"), strings.Repeat("y", 4096)) // tracked, edited, over the cap
	cp := take(t, d, Limits{MaxFile: 1024, MaxTotal: 1 << 20, Budget: Default.Budget})
	skipped := map[string]string{}
	for _, s := range cp.Skipped {
		skipped[string(s.Path)] = s.Reason
	}
	if !strings.Contains(skipped["big.bin"], "per-file") || !strings.Contains(skipped["a.txt"], "per-file") {
		t.Fatalf("skipped %+v", cp.Skipped)
	}
	if _, err := Restore(kitHome, cp, filepath.Join(d, "a.txt"), time.Now()); err == nil || !strings.Contains(err.Error(), "not captured") {
		t.Fatalf("restore of a skipped file: %v", err)
	}
	// Restoring the whole worktree must not put a.txt's committed version over the developer's
	// edit: the snapshot only holds the committed one, because the edit was over the cap.
	res, err := Restore(kitHome, cp, d, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if got := read(t, filepath.Join(d, "a.txt")); got != strings.Repeat("y", 4096) {
		t.Fatalf("a.txt overwritten with %q…", got[:12])
	}
	said := false
	for _, r := range res {
		if r.Path == "a.txt" && strings.Contains(r.Skipped, "not captured") {
			said = true
		}
	}
	if !said {
		t.Fatalf("folder restore did not say a.txt was skipped: %+v", res)
	}

	d2 := repo(t)
	write(t, filepath.Join(d2, "u1.txt"), strings.Repeat("1", 600))
	write(t, filepath.Join(d2, "u2.txt"), strings.Repeat("2", 600))
	cp2 := take(t, d2, Limits{MaxFile: 1 << 20, MaxTotal: 700, Budget: Default.Budget})
	total := 0
	for _, s := range cp2.Skipped {
		if strings.Contains(s.Reason, "total") {
			total++
		}
	}
	if total == 0 {
		t.Fatalf("total cap not applied: %+v", cp2.Skipped)
	}
}

// Outside a git worktree there is nothing to take, and that is not an error the agent sees.
func TestNotARepository(t *testing.T) {
	isolate(t)
	if _, err := Take(kitHome, t.TempDir(), sess, time.Now(), Default); !errors.Is(err, ErrNotRepo) {
		t.Fatalf("err = %v, want ErrNotRepo", err)
	}
}

// Restore keeps the current file when it differs, leaves an equal file alone, and never
// writes outside the worktree it checkpointed.
func TestRestoreKeepsCurrentAndStaysInside(t *testing.T) {
	d := repo(t)
	cp := take(t, d, Default)
	write(t, filepath.Join(d, "b.txt"), "agent's version\n")
	res, err := Restore(kitHome, cp, filepath.Join(d, "b.txt"), time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if len(res) != 1 || res[0].Backup == "" || read(t, res[0].Backup) != "agent's version\n" {
		t.Fatalf("result %+v", res)
	}
	res, err = Restore(kitHome, cp, filepath.Join(d, "b.txt"), time.Now())
	if err != nil || len(res) != 1 || !res[0].Unchanged || res[0].Backup != "" {
		t.Fatalf("second restore %+v %v", res, err)
	}
	outside := filepath.Join(filepath.Dir(d), "elsewhere.txt")
	if _, err := Restore(kitHome, cp, outside, time.Now()); err == nil || !strings.Contains(err.Error(), "outside") {
		t.Fatalf("outside path: %v", err)
	}
	sibling := d + "-x"
	os.MkdirAll(sibling, 0o755)
	if _, err := Restore(kitHome, cp, filepath.Join(sibling, "a.txt"), time.Now()); err == nil || !strings.Contains(err.Error(), "outside the worktree this checkpoint") {
		t.Fatalf("a sibling folder sharing the worktree's name as a prefix: %v", err)
	}
}

// An executable keeps its mode.
func TestExecutableBit(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("no executable bit")
	}
	d := repo(t)
	p := filepath.Join(d, "run.sh")
	write(t, p, "#!/bin/sh\necho hi\n")
	os.Chmod(p, 0o755)
	cp := take(t, d, Default)
	os.Remove(p)
	if _, err := Restore(kitHome, cp, p, time.Now()); err != nil {
		t.Fatal(err)
	}
	if fi, _ := os.Stat(p); fi.Mode().Perm()&0o100 == 0 {
		t.Fatalf("mode %v", fi.Mode())
	}
}

// A repository with no commit yet (the agent's first session in a fresh folder).
func TestUnbornRepository(t *testing.T) {
	isolate(t)
	d := t.TempDir()
	git(t, d, "init", "-q", "-b", "main")
	write(t, filepath.Join(d, "first.txt"), "nothing committed\n")
	cp := take(t, d, Default)
	if cp.Head != "" {
		t.Errorf("head %q", cp.Head)
	}
	os.Remove(filepath.Join(d, "first.txt"))
	if _, err := Restore(kitHome, cp, filepath.Join(d, "first.txt"), time.Now()); err != nil {
		t.Fatal(err)
	}
	if read(t, filepath.Join(d, "first.txt")) != "nothing committed\n" {
		t.Fatal("not restored")
	}
	if git(t, d, "status", "--porcelain") != "?? first.txt" {
		t.Error("the unborn repository's index changed")
	}
}

// The kit's ref keeps the objects alive through git's own clean-up.
func TestSurvivesGC(t *testing.T) {
	d := repo(t)
	cp := take(t, d, Default)
	os.Remove(filepath.Join(d, "new.txt"))
	git(t, d, "gc", "-q", "--prune=now")
	if _, err := Restore(kitHome, cp, filepath.Join(d, "new.txt"), time.Now()); err != nil {
		t.Fatal(err)
	}
	if read(t, filepath.Join(d, "new.txt")) != "untracked work\n" {
		t.Fatal("not restored after gc")
	}
}

// The checkpoint list lives in the kit's store and finds a session by the start of its id.
func TestStoreListFind(t *testing.T) {
	d := repo(t)
	store := filepath.Join(t.TempDir(), "valor")
	cp := take(t, d, Default)
	if err := Append(store, cp); err != nil {
		t.Fatal(err)
	}
	cp2 := take(t, d, Default)
	Append(store, cp2)
	fi, err := os.Stat(filepath.Join(store, "checkpoints.jsonl"))
	if err != nil || fi.Mode().Perm() != 0o600 {
		t.Fatalf("store file %v %v", fi, err)
	}
	got, err := Find(store, sess[:8], -1)
	if err != nil || got.N != 0 || got.Commit != cp.Commit {
		t.Fatalf("Find first: %+v %v", got, err)
	}
	got, err = Find(store, sess[:8], 1)
	if err != nil || got.Commit != cp2.Commit {
		t.Fatalf("Find n=1: %+v %v", got, err)
	}
	if _, err := Find(store, "ffff", -1); err == nil {
		t.Fatal("found a session with no checkpoint")
	}
}

// A linked worktree (git worktree add): its own index and files are taken, the ref lands in the
// shared repository, and the main worktree is left alone.
func TestLinkedWorktree(t *testing.T) {
	d := repo(t)
	linked := filepath.Join(t.TempDir(), "linked")
	git(t, d, "worktree", "add", "-q", "-b", "side", linked)
	write(t, filepath.Join(linked, "only-here.txt"), "untracked in the linked worktree\n")
	mainStatus := git(t, d, "status", "--porcelain")
	cp := take(t, linked, Default)
	if realPath(cp.Worktree) != realPath(linked) {
		t.Fatalf("worktree %s, want %s", cp.Worktree, linked)
	}
	if git(t, d, "rev-parse", "--verify", cp.Ref) != cp.Commit {
		t.Fatal("the ref is not visible from the main worktree's repository")
	}
	if git(t, d, "status", "--porcelain") != mainStatus {
		t.Error("the main worktree's status changed")
	}
	os.Remove(filepath.Join(linked, "only-here.txt"))
	if _, err := Restore(kitHome, cp, filepath.Join(linked, "only-here.txt"), time.Now()); err != nil {
		t.Fatal(err)
	}
	if read(t, filepath.Join(linked, "only-here.txt")) != "untracked in the linked worktree\n" {
		t.Fatal("not restored")
	}
	if _, err := os.Stat(filepath.Join(d, "only-here.txt")); err == nil {
		t.Fatal("restored into the main worktree")
	}
}

// Past its budget a checkpoint fails and says so, and leaves no ref behind.
func TestBudgetExceeded(t *testing.T) {
	d := repo(t)
	_, err := Take(kitHome, d, sess, time.Now(), Limits{MaxFile: Default.MaxFile, MaxTotal: Default.MaxTotal, Budget: time.Nanosecond})
	if err == nil || !strings.Contains(err.Error(), "longer than") {
		t.Fatalf("err = %v", err)
	}
	if refs := git(t, d, "for-each-ref", "refs/valor/"); refs != "" {
		t.Fatalf("refs left behind: %s", refs)
	}
}

// A first git call that runs out of time is the budget running out, not a folder outside a worktree (issue #110: on a
// slow Windows runner, TestBudgetExceeded got "not inside a git worktree"). The first call is made to time out on every
// platform, however fast git is.
func TestASlowFirstGitCallIsOverBudgetNotOutsideAWorktree(t *testing.T) {
	d := repo(t)
	old := showToplevel
	showToplevel = func(_ time.Duration, dir string, args ...string) (string, error) {
		return old(-1, dir, args...)
	}
	t.Cleanup(func() { showToplevel = old })
	_, err := Take(kitHome, d, sess, time.Now(), Default)
	if err == nil || errors.Is(err, ErrNotRepo) || !strings.Contains(err.Error(), "longer than") {
		t.Fatalf("err = %v, want the budget error", err)
	}
	if refs := git(t, d, "for-each-ref", "refs/valor/"); refs != "" {
		t.Fatalf("refs left behind: %s", refs)
	}
}

// The same for a later git call.
func TestASlowLaterGitCallIsOverBudget(t *testing.T) {
	d := repo(t)
	old, least := showToplevel, leastTime
	showToplevel = func(_ time.Duration, dir string, args ...string) (string, error) {
		return old(time.Minute, dir, args...)
	}
	leastTime = -1
	t.Cleanup(func() { showToplevel, leastTime = old, least })
	if _, err := Take(kitHome, d, sess, time.Now(), Limits{MaxFile: Default.MaxFile, MaxTotal: Default.MaxTotal, Budget: time.Nanosecond}); err == nil || !strings.Contains(err.Error(), "longer than") {
		t.Fatalf("err = %v, want the budget error", err)
	}
}

// Outside a worktree it is still ErrNotRepo.
func TestOutsideAWorktreeIsStillNotARepo(t *testing.T) {
	d := t.TempDir()
	if _, err := gitxTop(d); err == nil {
		t.Skip("the temp folder is inside a git worktree here")
	}
	if _, err := Take(kitHome, d, sess, time.Now(), Default); !errors.Is(err, ErrNotRepo) {
		t.Fatalf("err = %v, want ErrNotRepo", err)
	}
}

func gitxTop(dir string) (string, error) {
	return showToplevel(time.Minute, dir, "rev-parse", "--show-toplevel")
}

// A session id that is not a plain name never becomes a ref outside the kit's namespace.
func TestRefNameIsSafe(t *testing.T) {
	d := repo(t)
	cp, err := Take(kitHome, d, "../../heads/main", time.Now(), Default)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(cp.Ref, "refs/valor/checkpoints/h-") {
		t.Fatalf("ref %s", cp.Ref)
	}
	if git(t, d, "rev-parse", "main") == cp.Commit {
		t.Fatal("main moved")
	}
}
