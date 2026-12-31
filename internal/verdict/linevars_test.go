// SPDX-License-Identifier: Apache-2.0

package verdict

import (
	"slices"
	"strings"
	"testing"

	"github.com/OneDro1d/onedroid-indie/internal/shellcmd"
)

// Which texts a word with variables may be after a line: every one that its variables may have, the newest first.
func TestLineVars(t *testing.T) {
	whole := func(w string) bool { return w == "$1" }
	for _, c := range []struct{ line, w, want string }{
		{"d=/a", "$d", "/a"}, {"d=/a", "${d}/x", "/a/x"}, {"d=/a", "x", "x"}, {"d=/a", "$e", "$e"}, {"d=/a", "$1", "$1"}, {"", "$d", "$d"}, {"d=/a", "$dx", "$dx"},
		{"d=/a; d=/b", "$d", "/b /a"}, {"d=/a; d=/a", "$d", "/a"}, {"d=/a; d=/b; d=/a", "$d", "/a /b"}, {"d=1; d=2; d=3; d=4; d=5", "$d", "5 4 3 2"},
		{"a=/x; d=$a/y", "$d", "/x/y"}, {"d=/x; d=$d/y", "$d", "/x/y /x"}, {"a=/x; b=/y", "$a$b", "/x/y"}, {"a=1; a=2; b=3; b=4", "$a$b", "24 23 14 13"},
		{"d=/a ls", "$d", "$d"}, {"d=/a ls; d=/b", "$d", "/b"}, {"export d=/a", "$d", "/a"}, {"local d=/a e=/b", "$e", "/b"}, {"readonly d=/a", "$d", "/a"}, {"echo d=/a", "$d", "$d"},
		{"d=/a; read d", "$d", "? /a"}, {"d=/a; for d in b; do ls; done", "$d", "? /a"}, {"d=/a; for e in d; do ls; done", "$d", "/a"}, {"read d", "$d", "$d"}, {"d=/a; read -r e d", "$d", "? /a"}, {"d=/a; d+=/b", "$d", "? /a"},
		{"f=$1", "${f%/*}", "${1%/*}"}, {"f=$1; g=$f", "${g##*/}", "${1##*/}"}, {"f=/a/b", "${f%/*}", "?"}, {"f=$1", "${f/a/b}", "${f/a/b}"},
	} {
		v := lineVars{}
		cmds, _ := shellcmd.Given(c.line)
		for _, cmd := range cmds {
			v.note(cmd)
		}
		got := strings.ReplaceAll(strings.Join(v.in(c.w, whole), " "), shellcmd.Worked, "?")
		if got != c.want {
			t.Errorf("%s: %s is %q, want %q", c.line, c.w, got, c.want)
		}
	}
	v := lineVars{}
	cmds, _ := shellcmd.Given(strings.Repeat("d=$d/a; ", 100))
	for _, cmd := range cmds {
		v.note(cmd)
	}
	if len(v["d"]) != maxValues {
		t.Errorf("%d texts of one variable", len(v["d"]))
	}
	v = lineVars{"d": {strings.Repeat("a", maxPath)}}
	if got := v.in("$d$d$d", nil); len(got) > 1 || slices.ContainsFunc(got, func(w string) bool { return len(w) > 2*maxPath }) {
		t.Errorf("a word of %d bytes", len(got[0]))
	}
}
