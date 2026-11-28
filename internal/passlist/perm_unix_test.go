// SPDX-License-Identifier: Apache-2.0

//go:build unix

package passlist

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"
)

// The key and machine id are 0600 under the common umask 022, not only under a strict one.
func TestKeyFilesPrivateUnderUmask022(t *testing.T) {
	old := syscall.Umask(0o022)
	defer syscall.Umask(old)
	dir := filepath.Join(t.TempDir(), "valor")
	if _, _, err := LoadOrCreateKey(dir); err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{keyFile, machineFile} {
		fi, err := os.Stat(filepath.Join(dir, f))
		if err != nil || fi.Mode().Perm() != 0o600 {
			t.Fatalf("%s: %v %v", f, fi.Mode(), err)
		}
	}
	if fi, err := os.Stat(dir); err != nil || fi.Mode().Perm() != 0o700 {
		t.Fatalf("dir: %v %v", fi.Mode(), err)
	}
}
