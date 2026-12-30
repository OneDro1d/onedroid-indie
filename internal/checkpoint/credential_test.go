// SPDX-License-Identifier: Apache-2.0

package checkpoint

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// madeUpKey looks like a token and is none; it is put together here so that no scanner takes this file for a leak.
func madeUpKey() string { return "ghp_" + strings.Repeat("a1B2c3D4e5", 3) + "f6G7h8" }

// objects is every blob of the repository, reachable or not.
func objects(t *testing.T, d string) string {
	t.Helper()
	var all strings.Builder
	for _, l := range strings.Split(git(t, d, "cat-file", "--batch-all-objects", "--batch-check"), "\n") {
		if f := strings.Fields(l); len(f) == 3 && f[1] == "blob" {
			all.WriteString(git(t, d, "cat-file", "blob", f[0]) + "\n")
		}
	}
	return all.String()
}

func TestAFileWithACredentialStaysOutOfTheRepository(t *testing.T) {
	d := repo(t)
	write(t, filepath.Join(d, "tracked.yml"), "a: 1\n")
	git(t, d, "add", "tracked.yml")
	git(t, d, "commit", "-q", "-m", "two")
	files := map[string]string{
		"notes.txt":            "the token is " + madeUpKey() + "\n",
		"tracked.yml":          "a: 1\ntoken: " + madeUpKey() + "\n",
		".env":                 "PASSWORD=short\n",
		"conf/.env.production": "PASSWORD=short too\n",
		"keys/store.P12":       "\x00\x01 a binary store",
		"id_ed25519":           "no rule knows this text",
	}
	for p, body := range files {
		write(t, filepath.Join(d, p), body)
	}
	write(t, filepath.Join(d, "plain.txt"), "nothing to hide\n")
	write(t, filepath.Join(d, ".env.example"), "PASSWORD=yours\n")
	cp := take(t, d, Default)
	if len(cp.Skipped) != 0 {
		t.Errorf("skipped: %+v", cp.Skipped)
	}
	all := objects(t, d)
	for p, body := range files {
		if strings.Contains(all, strings.TrimSpace(body)) {
			t.Errorf("the content of %s is among the repository's objects", p)
		}
	}
	for _, body := range []string{"nothing to hide", "PASSWORD=yours"} {
		if !strings.Contains(all, body) {
			t.Errorf("%q is not among the repository's objects", body)
		}
	}
	for p := range files {
		if err := os.Remove(filepath.Join(d, p)); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := Restore(kitHome, cp, d, time.Now()); err != nil {
		t.Fatal(err)
	}
	for p, body := range files {
		if got := read(t, filepath.Join(d, p)); got != body {
			t.Errorf("%s came back as %q", p, got)
		}
	}
}

// When the time for looking is over, the rest is kept in the home unseen: nothing unlooked-at goes into the repository, and
// the checkpoint is whole.
func TestWhatWasNotLookedAtStaysOutOfTheRepository(t *testing.T) {
	was := lookFor
	defer func() { lookFor = was }()
	lookFor = func(time.Duration) time.Duration { return 0 }
	d := repo(t)
	write(t, filepath.Join(d, "late.txt"), "nobody looked at this\n")
	cp := take(t, d, Default)
	if strings.Contains(objects(t, d), "nobody looked at this") {
		t.Error("it is among the repository's objects")
	}
	os.Remove(filepath.Join(d, "late.txt"))
	if _, err := Restore(kitHome, cp, filepath.Join(d, "late.txt"), time.Now()); err != nil || read(t, filepath.Join(d, "late.txt")) != "nobody looked at this\n" {
		t.Errorf("it did not come back: %v", err)
	}
	if got := was(20 * time.Second); got != 2*time.Second {
		t.Errorf("the search may take %s of 20 s", got)
	}
}

// A key that the person registered is known to the recorder alone, which hands the search over.
func TestAnOwnKeyStaysOutOfTheRepository(t *testing.T) {
	d := repo(t)
	write(t, filepath.Join(d, "notes.txt"), "zebra-7 is a key of my own\n")
	write(t, filepath.Join(d, "plain.txt"), "nothing to hide\n")
	lim := Default
	lim.Own = func(text string) bool { return strings.Contains(text, "zebra-7") }
	cp := take(t, d, lim)
	if all := objects(t, d); strings.Contains(all, "zebra-7") || !strings.Contains(all, "nothing to hide") {
		t.Error("the own key is among the repository's objects, or a plain file is not")
	}
	os.Remove(filepath.Join(d, "notes.txt"))
	if _, err := Restore(kitHome, cp, d, time.Now()); err != nil || read(t, filepath.Join(d, "notes.txt")) != "zebra-7 is a key of my own\n" {
		t.Errorf("it did not come back: %v", err)
	}
}

// What git reads must be what was looked at: a file written in between is kept in the home.
func TestAFileWrittenAfterTheLookStaysOutOfTheRepository(t *testing.T) {
	d := repo(t)
	write(t, filepath.Join(d, "tracked.txt"), "one\n")
	git(t, d, "add", "tracked.txt")
	git(t, d, "commit", "-q", "-m", "two")
	for _, p := range []string{"grows.txt", "same.txt", "goes.txt", "link.txt", "tracked.txt"} {
		write(t, filepath.Join(d, p), "nothing yet\n")
	}
	lim, once := Default, false
	lim.Own = func(string) bool { // called while the files are looked at; the last one is behind it
		once = true
		return false
	}
	was := lookedAll
	defer func() { lookedAll = was }()
	lookedAll = func() {
		write(t, filepath.Join(d, "grows.txt"), "now a key: "+madeUpKey()+"\n")
		write(t, filepath.Join(d, "same.txt"), "secret! yet\n") // the same size
		os.Remove(filepath.Join(d, "goes.txt"))
		os.Remove(filepath.Join(d, "tracked.txt"))
		os.Remove(filepath.Join(d, "link.txt"))
		if err := os.Symlink("same.txt", filepath.Join(d, "link.txt")); err != nil {
			t.Skip("no links here:", err)
		}
	}
	cp := take(t, d, lim)
	all := objects(t, d)
	if !once || strings.Contains(all, madeUpKey()) || strings.Contains(all, "secret!") {
		t.Error("what was written after the look is among the repository's objects")
	}
	if tree := git(t, d, "ls-tree", "-r", "--name-only", cp.Commit); strings.Contains(tree, "tracked.txt") || strings.Contains(tree, "goes.txt") {
		t.Errorf("files that were gone are in the checkpoint: %s", tree)
	}
	if len(cp.Skipped) != 1 || string(cp.Skipped[0].Path) != "link.txt" || !strings.Contains(cp.Skipped[0].Reason, "replaced") {
		t.Errorf("skipped: %+v", cp.Skipped)
	}
	os.Remove(filepath.Join(d, "grows.txt"))
	if _, err := Restore(kitHome, cp, filepath.Join(d, "grows.txt"), time.Now()); err != nil || !strings.Contains(read(t, filepath.Join(d, "grows.txt")), madeUpKey()) {
		t.Errorf("it did not come back: %v", err)
	}
}

func TestNamesOfCredentialFiles(t *testing.T) {
	for name, want := range map[string]bool{
		".env": true, ".env.local": true, "prod.env": true, ".envrc": true, ".env copy": true, ".env.bak": true, "id_rsa.old": true, "id_rsa~": true,
		"Server.KEY.bak": true, "server.key.bak.old": true, "credentials.json": true, "store.p12": true, ".env.example": false, ".env.example.bak": false,
		"env": false, "environment.go": false, "id_rsa.pub": false, "keys.go": false, "notes.bak": false, ".bak": false, "~": false,
	} {
		if got := credentialName(name); got != want {
			t.Errorf("%q: %v", name, got)
		}
	}
}

// The time that a file took is taken from what is left.
func TestLookingTakesFromItsTime(t *testing.T) {
	d := t.TempDir()
	write(t, filepath.Join(d, "a.txt"), strings.Repeat("words and more words\n", 1000))
	root, err := os.OpenRoot(d)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	k := &keeper{top: root, max: 1 << 20, look: time.Nanosecond}
	if k.credential("a.txt") {
		t.Error("the first file was not looked at")
	}
	if !k.credential("a.txt") {
		t.Error("the time was over, and the file was taken for a plain one")
	}
}
