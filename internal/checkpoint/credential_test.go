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
