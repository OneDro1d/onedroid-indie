// SPDX-License-Identifier: Apache-2.0

package plugins

import (
	"bytes"
	"io/fs"
	"strings"
	"testing"
)

// WithEffort changes the effort line of each agent and nothing else; "" is the tree as embedded, and an effort gives the
// tree another stamp, so its folder is never taken for the plain one.
func TestWithEffortChangesOnlyTheAgentsEffort(t *testing.T) {
	plain, low := Tree(), WithEffort(Tree(), "low")
	if WithEffort(plain, "") != plain {
		t.Fatal(`WithEffort(fsys, "") is not fsys`)
	}
	files, err := listFiles(plain)
	if err != nil {
		t.Fatal(err)
	}
	agents := 0
	for _, name := range files {
		a, _ := fs.ReadFile(plain, name)
		b, err := fs.ReadFile(low, name)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.HasPrefix(name, "agents/") {
			if !bytes.Equal(a, b) {
				t.Errorf("%s changed", name)
			}
			continue
		}
		agents++
		if !bytes.Contains(a, []byte("\neffort: high\n")) {
			t.Fatalf("%s as embedded has no effort: high line, so this test tests nothing", name)
		}
		if want := bytes.Replace(a, []byte("\neffort: high\n"), []byte("\neffort: low\n"), 1); !bytes.Equal(b, want) {
			t.Errorf("%s:\n%s", name, b)
		}
	}
	if agents == 0 {
		t.Fatal("no agents in the tree")
	}
	s1, _ := Stamp(plain, "v1")
	s2, _ := Stamp(low, "v1")
	if s1 == s2 {
		t.Error("the stamp does not change with the effort")
	}
}
