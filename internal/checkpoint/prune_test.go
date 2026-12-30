// SPDX-License-Identifier: Apache-2.0

package checkpoint

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func takeAt(t *testing.T, store, d, session string, at time.Time) *Checkpoint {
	t.Helper()
	cp, err := Take(store, d, session, at, Default)
	if err != nil {
		t.Fatal(err)
	}
	if err := Append(store, cp); err != nil {
		t.Fatal(err)
	}
	return cp
}

// The ids look like Claude Code's: a word such as old also stands in a path (a Mac's temp folder is below /private/var/folders).
const oldSession = "0a1e0a1e-0000-4000-8000-0000000000a1"

// aged makes every private file older than the hour that Prune waits.
func aged(t *testing.T, store string) (n int) {
	t.Helper()
	old := time.Now().Add(-48 * time.Hour)
	filepath.WalkDir(filepath.Join(store, PrivateDir), func(p string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			n++
			return os.Chtimes(p, old, old)
		}
		return nil
	})
	return n
}

func private_(t *testing.T, store string) string {
	t.Helper()
	var all strings.Builder
	filepath.WalkDir(filepath.Join(store, PrivateDir), func(p string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			b, _ := os.ReadFile(p)
			all.Write(b)
		}
		return nil
	})
	return all.String()
}

func TestPruneDeletesOldSessionsAndNothingElse(t *testing.T) {
	store, d, now := t.TempDir(), repo(t), time.Now()
	month := now.AddDate(0, 0, -30)
	write(t, filepath.Join(d, ".env"), "OLD=only the old session has this\n")
	write(t, filepath.Join(d, "id_rsa"), "both sessions have this\n")
	old0 := takeAt(t, store, d, oldSession, now.AddDate(0, 0, -50))
	old1 := takeAt(t, store, d, oldSession, now.AddDate(0, 0, -40))
	write(t, filepath.Join(d, ".env"), "NEW=the new session has this\n")
	begun := takeAt(t, store, d, "resumed", now.AddDate(0, 0, -45)) // its start is old, and it goes on
	again := takeAt(t, store, d, "resumed", now.AddDate(0, 0, -2))
	aged(t, store)
	refs := func() string { return git(t, d, "for-each-ref", "--format=%(refname)", "refs/valor/") }
	heads := git(t, d, "for-each-ref", "refs/heads/")

	before := refs()
	kept := private_(t, store)
	p, err := Prune(store, month, now, true)
	if err != nil || len(p.Gone) != 2 || len(p.Left) != 0 || p.Files == 0 || p.Bytes == 0 {
		t.Fatalf("dry: %+v %v", p, err)
	}
	if list, _ := List(store); len(list) != 4 || refs() != before || private_(t, store) != kept {
		t.Error("a dry run changed something")
	}
	dry := *p
	if p, err = Prune(store, month, now, false); err != nil || len(p.Gone) != 2 || p.Files != dry.Files || p.Bytes != dry.Bytes {
		t.Fatalf("%+v %v, the dry run said %+v", p, err, dry)
	}
	if got := refs(); strings.Contains(got, old0.Ref) || strings.Contains(got, old1.Ref) || !strings.Contains(got, begun.Ref) || !strings.Contains(got, again.Ref) {
		t.Errorf("the refs: %s", got)
	}
	if git(t, d, "for-each-ref", "refs/heads/") != heads {
		t.Error("a branch was changed")
	}
	list, err := List(store)
	if err != nil || len(list) != 2 || list[0].SessionID != "resumed" {
		t.Errorf("listed: %+v %v", list, err)
	}
	now2 := private_(t, store)
	if strings.Contains(now2, "only the old session") || !strings.Contains(now2, "both sessions") || !strings.Contains(now2, "the new session") {
		t.Errorf("kept in the home: %q", now2)
	}
	for _, f := range []string{".env", "id_rsa"} {
		os.Remove(filepath.Join(d, f))
	}
	if _, err := Restore(store, begun, d, time.Now()); err != nil || !strings.HasPrefix(read(t, filepath.Join(d, ".env")), "NEW=") || read(t, filepath.Join(d, "id_rsa")) != "both sessions have this\n" {
		t.Errorf("a kept checkpoint does not come back: %v", err)
	}
	if p, err := Prune(store, month, now, false); err != nil || len(p.Gone)+len(p.Left)+p.Files != 0 {
		t.Errorf("a second time: %+v %v", p, err)
	}
}

// The number of a deleted checkpoint is not used again: restore would take a later state for the session's start.
func TestAPrunedSessionThatGoesOnHasNoStart(t *testing.T) {
	store, d, now := t.TempDir(), repo(t), time.Now()
	takeAt(t, store, d, "s", now.AddDate(0, 0, -50))
	if _, err := Prune(store, now.AddDate(0, 0, -30), now, false); err != nil {
		t.Fatal(err)
	}
	if cp := takeAt(t, store, d, "s", now); cp.N != 1 || !strings.HasSuffix(cp.Ref, "/s/1") {
		t.Errorf("the next checkpoint is %d, %s", cp.N, cp.Ref)
	}
	if cp, err := Find(store, "s", -1); err == nil {
		t.Errorf("checkpoint %d was taken for the start", cp.N)
	}
	if cp, err := Find(store, "s", 1); err != nil || cp.N != 1 {
		t.Errorf("number 1: %+v %v", cp, err)
	}
	if cp := takeAt(t, store, repo(t), "s", now); cp.N != 0 {
		t.Errorf("another repository's first is %d", cp.N)
	}
}

// A session that starts at the same time has put its files into the home and is not in the list yet.
func TestPruneLeavesAStartingSessionsFiles(t *testing.T) {
	store, d, now := t.TempDir(), repo(t), time.Now()
	write(t, filepath.Join(d, ".env"), "A=1\n")
	takeAt(t, store, d, oldSession, now.AddDate(0, 0, -50))
	aged(t, store)
	starting, err := Take(store, d, "starting", now, Default) // the same file, so the old one's copy is used again
	if err != nil {
		t.Fatal(err)
	}
	if p, err := Prune(store, now.AddDate(0, 0, -30), time.Now().Add(time.Second), false); err != nil || len(p.Gone) != 1 {
		t.Fatalf("%+v %v", p, err)
	}
	if err := Append(store, starting); err != nil {
		t.Fatal(err)
	}
	os.Remove(filepath.Join(d, ".env"))
	if _, err := Restore(store, starting, d, now); err != nil || read(t, filepath.Join(d, ".env")) != "A=1\n" {
		t.Errorf("its file was deleted: %v", err)
	}
}

// What cannot be deleted stays in the list, and is named.
func TestPruneKeepsWhatItCannotDelete(t *testing.T) {
	store, d, now := t.TempDir(), repo(t), time.Now()
	write(t, filepath.Join(d, ".env"), "A=1\n")
	cp := takeAt(t, store, d, oldSession, now.AddDate(0, 0, -50))
	aged(t, store)
	month := now.AddDate(0, 0, -30)
	lock := filepath.Join(cp.GitDir, filepath.FromSlash(cp.Ref)) + ".lock"
	write(t, lock, "")
	p, err := Prune(store, month, now, false)
	if err != nil || len(p.Gone) != 0 || len(p.Left) != 1 || !strings.Contains(p.Left[0].Err.Error(), "git is at work") {
		t.Fatalf("%+v %v", p, err)
	}
	if list, _ := List(store); len(list) != 1 {
		t.Error("it is not in the list any more")
	}
	if p.Files != 0 || !strings.Contains(private_(t, store), "A=1") {
		t.Errorf("its files were deleted: %+v", p)
	}
	os.Remove(lock)

	// a line somebody changed must not delete another ref
	bad := *cp
	bad.Ref = "refs/heads/work"
	git(t, d, "branch", "work", cp.Commit) // the very commit, so only its name saves it
	bad.SessionID = "bad"
	if err := Append(store, &bad); err != nil {
		t.Fatal(err)
	}
	if p, err = Prune(store, month, now, false); err != nil || len(p.Gone) != 1 || len(p.Left) != 1 || p.Left[0].SessionID != "bad" {
		t.Errorf("%+v %v", p, err)
	}
	if git(t, d, "rev-parse", "work") != cp.Commit {
		t.Error("a branch was deleted")
	}

	// a repository that is gone took its checkpoints along
	gone := repo(t)
	takeAt(t, store, gone, "gone", now.AddDate(0, 0, -50))
	os.RemoveAll(gone)
	if p, err = Prune(store, month, now, false); err != nil || len(p.Gone) != 1 || p.Gone[0].SessionID != "gone" {
		t.Errorf("%+v %v", p, err)
	}
}

// The private files are left alone when the list of a kept checkpoint is damaged, and not when a person deleted the folder.
func TestPruneAndAMissingList(t *testing.T) {
	store, d, now := t.TempDir(), repo(t), time.Now()
	write(t, filepath.Join(d, ".env"), "A=1\n")
	cp := takeAt(t, store, d, "new", now)
	list := filepath.Join(store, PrivateDir, cp.PrivateList[:2], cp.PrivateList)
	write(t, list, "not what it was")
	n := aged(t, store)
	if p, err := Prune(store, now.AddDate(0, 0, -30), now, false); err == nil || !strings.Contains(err.Error(), "left alone") || p.Files != 0 {
		t.Errorf("a damaged list: %+v %v", p, err)
	}
	if aged(t, store) != n {
		t.Error("a file was deleted")
	}
	os.RemoveAll(filepath.Join(store, PrivateDir))
	if _, err := Prune(store, now.AddDate(0, 0, -30), now, false); err != nil {
		t.Errorf("no folder: %v", err)
	}
}

// A line that cannot be read may name any private file, so none is deleted; a session that it names, and one with a
// checkpoint that has no time, count as going on.
func TestPruneKeepsMoreWhenTheListIsDamaged(t *testing.T) {
	list := func(store string) string { return filepath.Join(store, storeFile) }
	for name, damage := range map[string]func(line string) string{
		"cut":       func(l string) string { return l[:len(l)/2] },
		"no brace":  func(l string) string { return strings.TrimSuffix(l, "}") },
		"no commit": func(l string) string { return strings.Replace(l, `"commit":`, `"commitment":`, 1) },
	} {
		t.Run(name, func(t *testing.T) {
			store, d, now := t.TempDir(), repo(t), time.Now()
			write(t, filepath.Join(d, ".env"), "A=1\n")
			takeAt(t, store, d, oldSession, now.AddDate(0, 0, -50))
			begun := takeAt(t, store, d, "goes-on", now.AddDate(0, 0, -45))
			write(t, filepath.Join(d, ".env"), "B=2\n")
			takeAt(t, store, d, "goes-on", now)
			n := aged(t, store)
			lines := strings.Split(strings.TrimSpace(read(t, list(store))), "\n")
			whole := strings.Join(lines, "\n") + "\n\n" // an empty line is no fault
			lines[2] = damage(lines[2])
			write(t, list(store), strings.Join(lines, "\n")+"\n")
			for _, dry := range []bool{true, false} {
				p, err := Prune(store, now.AddDate(0, 0, -30), now, dry)
				if err == nil || !strings.Contains(err.Error(), "line 3 of ") || !strings.Contains(err.Error(), "left alone") || p.Files != 0 {
					t.Errorf("dry %t: %+v %v", dry, p, err)
				}
				if len(p.Gone) != 1 || p.Gone[0].SessionID != oldSession {
					t.Errorf("dry %t: gone %+v", dry, p.Gone)
				}
			}
			if aged(t, store) != n {
				t.Error("a private file was deleted")
			}
			if git(t, d, "rev-parse", begun.Ref) != begun.Commit {
				t.Error("the start of a session that goes on was deleted")
			}
			write(t, list(store), whole)
			if p, err := Prune(store, now.AddDate(0, 0, -30), now, false); err != nil || len(p.Gone) != 1 {
				t.Errorf("mended: %+v %v", p, err)
			}
		})
	}
	store, d, now := t.TempDir(), repo(t), time.Now()
	takeAt(t, store, d, "s", now.AddDate(0, 0, -50))
	timeless := *takeAt(t, store, d, "s", now)
	b := read(t, list(store))
	at := strings.Index(b[strings.Index(b, "\n"):], `"at":"`) + strings.Index(b, "\n")
	write(t, list(store), b[:at]+b[at+strings.Index(b[at:], ",")+1:])
	for _, dry := range []bool{true, false} {
		p, err := Prune(store, now.AddDate(0, 0, -30), now, dry)
		if err != nil || len(p.Gone) != 0 || len(p.Left) != 1 || p.Left[0].N != timeless.N || !strings.Contains(p.Left[0].Err.Error(), "no time") {
			t.Errorf("no time, dry %t: %+v %v", dry, p, err)
		}
	}
}

// A repository that is not there is named: when it was only moved, its refs stay in it.
func TestPruneNamesARepositoryThatIsNotThere(t *testing.T) {
	store, d, now := t.TempDir(), repo(t), time.Now()
	cp := takeAt(t, store, d, oldSession, now.AddDate(0, 0, -50))
	takeAt(t, store, repo(t), "there", now.AddDate(0, 0, -50))
	if err := os.Rename(d, d+"-moved"); err != nil {
		t.Fatal(err)
	}
	for _, dry := range []bool{true, false} {
		if p, err := Prune(store, now.AddDate(0, 0, -30), now, dry); err != nil || len(p.Gone) != 2 || len(p.Absent) != 1 || p.Absent[0] != cp.GitDir {
			t.Errorf("dry %t: %+v %v", dry, p, err)
		}
	}
}
