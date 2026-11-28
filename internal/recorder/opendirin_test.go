// SPDX-License-Identifier: Apache-2.0

//go:build unix

package recorder

import (
	"os"
	"path/filepath"
	"testing"
)

// openDirIn and openStore (claimsubmit.go), on the shapes rootprobe_test.go shows os.Root meets: a folder is opened,
// and a FIFO, a link (out of the root or inside it), a file or nothing is refused, at once.
func TestOpenDirInOpensOnlyAFolder(t *testing.T) {
	d := t.TempDir()
	r, err := os.OpenRoot(d)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	fifo := filepath.Join(d, "f")
	mkfifo(t, fifo)
	os.Mkdir(filepath.Join(d, "in"), 0o700)
	if err := os.Symlink(t.TempDir(), filepath.Join(d, "out")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("in", filepath.Join(d, "inlink")); err != nil {
		t.Fatal(err)
	}
	t.Run("openDirIn opens a folder and nothing else, at once", func(t *testing.T) {
		os.WriteFile(filepath.Join(d, "file"), []byte("x"), 0o600)
		for name, want := range map[string]bool{"in": true, "f": false, "out": false, "inlink": false, "file": false, "none": false} {
			noHang(t, "openDirIn("+name+")", func() {
				sub, err := openDirIn(r, name)
				if sub != nil {
					sub.Close()
				}
				if (err == nil) != want {
					t.Errorf("openDirIn(%s): %v, want opened %t", name, err, want)
				}
			}, fifo)
		}
	})

	t.Run("openStore of a FIFO fails at once; of a link to a folder it opens the folder", func(t *testing.T) {
		noHang(t, "openStore(fifo)", func() {
			if sub, err := openStore(fifo); err == nil {
				sub.Close()
				t.Errorf("opened a FIFO as the store")
			}
		}, fifo)
		sub, err := openStore(filepath.Join(d, "inlink"))
		if err != nil {
			t.Fatalf("the store as a link to a folder: %v", err)
		}
		sub.Close()
	})
}
