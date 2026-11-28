// SPDX-License-Identifier: Apache-2.0

package transcript

import (
	"os"
	"path/filepath"
	"testing"
)

// A link planted at the fixed "<file>.tmp" must not be written through by SaveStore.
func TestSaveStoreNeverFollowsALink(t *testing.T) {
	dir := t.TempDir()
	out := filepath.Join(t.TempDir(), "outside")
	if err := os.WriteFile(out, []byte("untouched\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(dir, "mark.json")
	if err := os.Symlink(out, p+".tmp"); err != nil {
		t.Skipf("no symlinks here: %v", err)
	}
	if err := SaveStore(p, NewStore()); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(out); string(b) != "untouched\n" {
		t.Fatalf("the file behind the planted link was written: %q", b)
	}
	if fi, err := os.Lstat(p); err != nil || !fi.Mode().IsRegular() {
		t.Fatalf("the store was not written: %v", err)
	}
}
