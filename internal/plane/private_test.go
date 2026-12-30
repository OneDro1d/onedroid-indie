// SPDX-License-Identifier: Apache-2.0

package plane

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func perm(t *testing.T, p string) os.FileMode {
	t.Helper()
	fi, err := os.Lstat(p)
	if err != nil {
		t.Fatal(err)
	}
	return fi.Mode().Perm()
}

// A folder of the connection that others may enter is closed by whatever uses it next.
func TestThePlaneFoldersAreClosedToOthers(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("no permission bits")
	}
	runs := func(home string) string { return filepath.Join(Dir(home), "runs") }
	for name, c := range map[string]struct {
		dir func(home string) string
		use func(home string) error
	}{
		"load":        {Dir, func(h string) error { _, _, err := Load(h); return err }},
		"a refusal":   {Dir, func(h string) error { return NoteRefusal(h, RunnerRefusal{RequestID: "r"}) }},
		"a pin":       {Dir, func(h string) error { _, err := pinCentreKey(h, strings.Repeat("a", 64)); return err }},
		"a sync":      {Dir, func(h string) error { unlock, err := lockSync(h); unlock(); return err }},
		"set aside":   {func(h string) string { return path(h, "refused") }, func(h string) error { return setAside(h, pendingFile{BatchID: "b"}, 400, "x", time.Now()) }},
		"a kept body": {runs, func(h string) error { return KeepUnsent(h, "r", []byte("{}")) }},
		"a mark":      {TakenDir, func(h string) error { _, err := Take(h, "r", time.Now().Add(time.Hour), time.Now()); return err }},
	} {
		home := t.TempDir()
		for _, d := range []string{Dir(home), c.dir(home)} {
			if err := os.MkdirAll(d, 0o700); err != nil {
				t.Fatal(err)
			}
		}
		for _, f := range []string{"connection.json", "pending.json"} { // setting a batch aside removes the pending one
			if err := os.WriteFile(path(home, f), []byte("{}"), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		if err := os.Chmod(c.dir(home), 0o710); err != nil {
			t.Fatal(err)
		}
		if err := c.use(home); err != nil {
			t.Errorf("%s: %v", name, err)
		}
		if got := perm(t, c.dir(home)); got != 0o700 {
			t.Errorf("%s: the folder is %v after it", name, got)
		}
	}
}

// Connecting closes a folder that was open to others, and writes no credential behind a link.
func TestConnectWritesTheCredentialIntoAClosedFolder(t *testing.T) {
	f := newFake(t)
	home := t.TempDir()
	if runtime.GOOS != "windows" {
		if err := os.MkdirAll(Dir(home), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(Dir(home), 0o777); err != nil {
			t.Fatal(err)
		}
		if _, err := Connect(home, f.srv.URL, goodCode, opts(f)); err != nil {
			t.Fatal(err)
		}
		if got := perm(t, Dir(home)); got != 0o700 {
			t.Errorf("the folder is %v after connecting", got)
		}
	}
	linked, out := t.TempDir(), t.TempDir()
	plant(t, out, Dir(linked))
	if _, err := Connect(linked, f.srv.URL, goodCode, opts(f)); err == nil {
		t.Error("connected through a link")
	}
	if left, _ := os.ReadDir(out); len(left) != 0 {
		t.Errorf("written behind the link: %v", left)
	}
}

// A link in place of the plane folder is refused, and nothing is written behind it.
func TestALinkInPlaceOfThePlaneFolderIsRefused(t *testing.T) {
	home, out := t.TempDir(), t.TempDir()
	if err := os.WriteFile(filepath.Join(out, "connection.json"), []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}
	plant(t, out, Dir(home))
	if _, ok, err := Load(home); err == nil || ok {
		t.Errorf("a linked plane folder was used: %v %v", ok, err)
	}
	if err := NoteRefusal(home, RunnerRefusal{RequestID: "r"}); err == nil {
		t.Error("a refusal was written behind the link")
	}
	if left, _ := os.ReadDir(out); len(left) != 1 {
		t.Errorf("files behind the link: %v", left)
	}
}
