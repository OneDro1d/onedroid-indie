// SPDX-License-Identifier: Apache-2.0

package recorder

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// A session's start takes a file that holds a registered key into the home, not among the repository's objects; and when
// keys.json cannot be read, no file goes there unknown.
func TestTheHookKeepsAnOwnKeyOutOfTheRepository(t *testing.T) {
	const key = "zq9-demo-own-key-7f3a91c2d8e4b605"
	t.Setenv("VALOR_CHECKPOINT", "")
	for name, damaged := range map[string]bool{"registered": false, "keys.json damaged": true} {
		s, d := store(t), t.TempDir()
		git := func(args ...string) string {
			b, err := exec.Command("git", append([]string{"-C", d}, args...)...).CombinedOutput()
			if err != nil {
				t.Fatalf("git %v: %v %s", args, err, b)
			}
			return string(b)
		}
		git("init", "-q")
		open := func(p string, mode os.FileMode) { // whatever the umask is: a private file goes to the home anyway
			if err := os.Chmod(p, mode); err != nil {
				t.Fatal(err)
			}
		}
		open(d, 0o755)
		for file, text := range map[string]string{"notes.txt": "use " + key + "\n", "plain.txt": "nothing to hide\n"} {
			if err := os.WriteFile(filepath.Join(d, file), []byte(text), 0o644); err != nil {
				t.Fatal(err)
			}
			open(filepath.Join(d, file), 0o644)
		}
		if err := AddKey(s, "work", key, time.Now()); err != nil {
			t.Fatal(err)
		}
		if damaged {
			if err := os.WriteFile(keysPath(s), []byte("damaged"), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		answer(t, s, "SessionStart", map[string]any{"source": "startup", "cwd": d})
		if refs := git("for-each-ref", "refs/valor/"); refs == "" {
			t.Fatalf("%s: no checkpoint was taken", name)
		}
		var all strings.Builder
		for _, l := range strings.Split(git("cat-file", "--batch-all-objects", "--batch-check"), "\n") {
			if f := strings.Fields(l); len(f) == 3 && f[1] == "blob" {
				all.WriteString(git("cat-file", "blob", f[0]))
			}
		}
		if strings.Contains(all.String(), key) || strings.Contains(all.String(), "nothing to hide") == damaged {
			t.Errorf("%s: among the repository's objects: %q", name, all.String())
		}
	}
}
