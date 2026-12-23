// SPDX-License-Identifier: Apache-2.0

package witnesson

import (
	"bytes"
	"compress/zlib"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The bounds of reading loose objects. What a push does with real repositories is in internal/recorder/notespush_test.go.

func looseObject(t *testing.T, common, sha, text string) {
	t.Helper()
	var b bytes.Buffer
	z := zlib.NewWriter(&b)
	z.Write([]byte(text))
	z.Close()
	d := filepath.Join(common, "objects", sha[:2])
	if err := os.MkdirAll(d, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(d, sha[2:]), b.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestNotesPushReadsOnlyAWholeObjectOfTheKind(t *testing.T) {
	dir, sha := t.TempDir(), strings.Repeat("ab", 20)
	for text, want := range map[string]bool{
		"tree 3\x00abc":   true,
		"tree 4\x00abc":   false,
		"tree 2\x00abc":   false,
		"commit 3\x00abc": false,
		"abc":             false,
	} {
		looseObject(t, dir, sha, text)
		if _, ok := (&objects{common: dir}).object(sha, "tree"); ok != want {
			t.Errorf("%q: read %v, want %v", text, ok, want)
		}
	}
}

func TestNotesPushTakesNoNameThatTwoObjectsShare(t *testing.T) {
	dir, a := t.TempDir(), strings.Repeat("ab", 20)
	b := a[:38] + "cd"
	looseObject(t, dir, a, "tree 0\x00")
	if got, ok := (&objects{common: dir}).full(a[:7]); !ok || got != a {
		t.Errorf("one object: got %q %v", got, ok)
	}
	looseObject(t, dir, b, "tree 0\x00")
	if got, ok := (&objects{common: dir}).full(a[:7]); ok {
		t.Errorf("two objects: took %q", got)
	}
}

func TestNotesPushStopsAtItsBounds(t *testing.T) {
	dir, a := t.TempDir(), strings.Repeat("ab", 20)
	looseObject(t, dir, a, "tree 0\x00")
	agree := func(string, string) bool { return true }
	if !(&objects{common: dir, read: maxObjects - 1}).diff("", a, "", maxTreeDepth, agree) {
		t.Error("the last object and the last level are not read")
	}
	if (&objects{common: dir, read: maxObjects}).diff("", a, "", 0, agree) {
		t.Error("one object too many was read")
	}
	if (&objects{common: dir}).diff("", a, "", maxTreeDepth+1, agree) {
		t.Error("one level too deep was read")
	}
}
