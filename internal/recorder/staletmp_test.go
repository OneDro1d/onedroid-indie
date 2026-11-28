// SPDX-License-Identifier: Apache-2.0

package recorder

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

// A crash between CreateTemp and Rename leaves ".<name>.<random>.tmp". The next write of the same file removes
// the stale ones, and only those: same base name, that exact pattern, a regular file, older than ten minutes.
func TestWriteAtomicRemovesStaleTemps(t *testing.T) {
	dir := t.TempDir()
	outside := filepath.Join(t.TempDir(), "outside")
	os.WriteFile(outside, []byte("untouched\n"), 0o600)
	old := time.Now().Add(-time.Hour)
	mk := func(name string, age time.Time) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
		os.Chtimes(p, age, age)
		return p
	}
	stale := mk(".state.json.1234567.tmp", old)
	stale2 := mk(".state.json.89.tmp", old)
	fresh := mk(".state.json.5555.tmp", time.Now().Add(-time.Minute)) // a concurrent writer's, still live
	otherName := mk(".other.json.1234567.tmp", old)
	notRandom := mk(".state.json.abc.tmp", old)
	suffixed := mk(".state.json.1234567.tmp.keep", old)
	plain := mk("state.json.1234567.tmp", old)
	dirTmp := filepath.Join(dir, ".state.json.42.tmp")
	os.Mkdir(dirTmp, 0o700)
	os.Chtimes(dirTmp, old, old)
	linkTmp := filepath.Join(dir, ".state.json.77.tmp")
	if err := os.Symlink(outside, linkTmp); err != nil {
		t.Logf("no symlinks here: %v", err)
		linkTmp = ""
	}

	if err := writeAtomic(filepath.Join(dir, "state.json"), []byte("{}\n")); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{stale, stale2} {
		if _, err := os.Lstat(p); !os.IsNotExist(err) {
			t.Errorf("%s: a stale temp file was left behind", filepath.Base(p))
		}
	}
	keep := []string{fresh, otherName, notRandom, suffixed, plain, dirTmp}
	if linkTmp != "" {
		keep = append(keep, linkTmp)
	}
	for _, p := range keep {
		if _, err := os.Lstat(p); err != nil {
			t.Errorf("%s: removed though it is not a stale temp file of state.json: %v", filepath.Base(p), err)
		}
	}
	if b, _ := os.ReadFile(outside); string(b) != "untouched\n" {
		t.Errorf("the file behind a link was touched: %q", b)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "state.json")); string(b) != "{}\n" {
		t.Errorf("state.json = %q", b)
	}
}
