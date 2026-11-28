// SPDX-License-Identifier: Apache-2.0

package install

import (
	"os"
	"path/filepath"
	"testing"
)

// A link planted at the fixed "<hook>.valor-tmp" must not be written through by writeHook.
func TestWriteHookNeverFollowsALink(t *testing.T) {
	dir := t.TempDir()
	out := filepath.Join(t.TempDir(), "outside")
	if err := os.WriteFile(out, []byte("untouched\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(dir, "pre-push")
	if err := os.Symlink(out, p+".valor-tmp"); err != nil {
		t.Skipf("no symlinks here: %v", err)
	}
	if err := writeHook(p, "#!/bin/sh\nexit 0\n"); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(out); string(b) != "untouched\n" {
		t.Fatalf("the file behind the planted link was written: %q", b)
	}
	fi, err := os.Lstat(p)
	if err != nil || !fi.Mode().IsRegular() || fi.Mode().Perm() != 0o755 {
		t.Fatalf("the hook was not written executable: %v %v", fi, err)
	}
}
