// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The witness file and the bundle are published: the folder given with --dir is named in neither, absolute or relative.
func TestTheFolderOfDirIsNotInWhatIsPublished(t *testing.T) {
	for _, form := range []string{"absolute", "relative"} {
		t.Run(form, func(t *testing.T) {
			home, src := witnessSetup(t)
			parent := t.TempDir()
			dir := filepath.Join(parent, "client-folder-name")
			if err := os.CopyFS(dir, os.DirFS(src)); err != nil {
				t.Fatal(err)
			}
			if form == "relative" {
				t.Chdir(parent)
				dir = "client-folder-name"
			}
			signedWitness(t, dir)
			out := t.TempDir()
			if code, o, e := bundleRun(t, "--dir", dir, "--out", out, "--identity", "dev@example.com"); code != 0 {
				t.Fatalf("%d %s\n%s", code, o, e)
			}
			files := 0
			for _, root := range []string{out, filepath.Join(home, "witness")} {
				err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
					if err != nil || d.IsDir() {
						return err
					}
					b, err := os.ReadFile(p)
					files++
					if strings.Contains(string(b), "client-folder-name") || strings.Contains(string(b), parent) {
						t.Errorf("%s names the folder:\n%s", p, b)
					}
					return err
				})
				if err != nil {
					t.Fatal(err)
				}
			}
			if files < 5 {
				t.Errorf("only %d files looked at", files)
			}
		})
	}
}

// The text for a decision that rests on Claude Code's transcript does not name the folder either.
func TestTheFolderOfDirIsNotInTheTranscriptText(t *testing.T) {
	chainSetup(t, []string{longChain()}, []string{"GOOS=darwin go vet ./..."}, true)
	dir := filepath.Join(t.TempDir(), "client-folder-name")
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if code, out, errs := witnessRun(t, "e\n\nh\nit ran\n", "--dir", dir, "--name", "alice"); code != 0 {
		t.Fatalf("%d %s %s", code, errs, out)
	}
	if w := witnessFile(t); strings.Contains(w, "client-folder-name") || !strings.Contains(w, "the folder given with --dir; session record entries") {
		t.Errorf("%s", w)
	}
}
