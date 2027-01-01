// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestAFileIsLookedForFromTheTopFolderToo(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	top := filepath.Join(home, "project")
	sub := filepath.Join(top, "web", "src")
	inner := filepath.Join(top, "inner") // a repository of its own
	loose := filepath.Join(home, "loose")
	for path, text := range map[string]string{
		filepath.Join(top, ".git", "HEAD"):      "x\n",
		filepath.Join(top, "api", "parse.py"):   "one\ntwo\nthree\n",
		filepath.Join(top, "README.md"):         "the project\nmore\nlast\n",
		filepath.Join(top, "same.md"):           "same\n",
		filepath.Join(sub, "README.md"):         "the source\n",
		filepath.Join(sub, "same.md"):           "same\n",
		filepath.Join(sub, "app.js"):            "js\n",
		filepath.Join(inner, ".git", "HEAD"):    "x\n",
		filepath.Join(loose, "a.txt"):           "a\n",
		filepath.Join(home, ".git", "HEAD"):     "x\n",
		filepath.Join(home, ".ssh", "id_dummy"): "private\n",
		filepath.Join(home, "outside.txt"):      "outside\n",
	} {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for _, c := range []struct {
		name, dir, file string
		line            int
		mark, why       string
	}{
		{"from the top folder", sub, "api/parse.py", 2, markGreen, "api/parse.py:2: two"},
		{"from where the shell stands", sub, "app.js", 1, markGreen, "app.js:1: js"},
		{"by its whole path", sub, filepath.Join(top, "api", "parse.py"), 3, markGreen, "api/parse.py:3: three"},
		{"with .. in it", sub, "../../api/parse.py", 1, markGreen, "api/parse.py:1: one"},
		{"a line that only the top folder's file has", sub, "README.md", 3, markGreen, "README.md:3: last"},
		{"in both, and they differ", sub, "README.md", 1, markGreen, "the source; the repository's top folder has another README.md"},
		{"in both, and alike", sub, "same.md", 1, markGreen, "same.md:1: same"},
		{"in neither", sub, "api/gone.py", 1, markRed, "file not found here: api/gone.py"},
		{"no such line in either", sub, "api/parse.py", 9, markRed, "file not found here"},
		{"from the top folder itself", top, "api/gone.py", 1, markRed, "file not found here: api/gone.py"},
		{"above the repository", sub, "../../../outside.txt", 1, markOrange, "not read"},
		{"of a repository around this one", inner, "api/parse.py", 1, markRed, "file not found here"},
		{"of a home folder kept in git", loose, ".ssh/id_dummy", 1, markRed, "file not found here"},
	} {
		raw, _ := json.Marshal(map[string]any{"file": filepath.ToSlash(c.file), "line": c.line})
		mark, why, _ := pointerMark(raw, nil, 0, c.dir, nil, func(s string) string { return s })
		if why = filepath.ToSlash(why); mark != c.mark || !strings.Contains(why, c.why) {
			t.Errorf("%s: %s %q, want %s %q", c.name, mark, why, c.mark, c.why)
		}
		if alike := c.name == "in both, and alike"; alike && strings.Contains(why, "another") {
			t.Errorf("%s: %q", c.name, why)
		}
		ev, ok := remoteEvidence(pointer{File: c.file, Line: c.line}, nil, 0, c.dir, nil, func(s string) string { return s })
		if c.mark == markGreen && !ok || c.mark != markGreen && ok && !strings.HasPrefix(c.name, "no such line") {
			t.Errorf("%s: the remote check has it: %t", c.name, ok)
		}
		if ok && strings.Contains(string(ev.Bytes), "private") {
			t.Errorf("%s: sent %q", c.name, ev.Bytes)
		}
	}
}
