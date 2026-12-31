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
		{"d=/a; d=/b", "$d", "/b /a"}, {"d=/a; d=/a", "$d", "/a"}, {"d=/a; d=/b; d=/a", "$d", "/a /b"}, {"d=1; d=2; d=3; d=4", "$d", "4 3 2 1"}, {"d=1; d=2; d=3; d=4; d=5", "$d", "5 4 3 ?"}, {"d=1; d=2; d=3; d=4; d=5; d=6; d=7", "$d", "7 6 5 ?"},
		{"a=/x; d=$a/y", "$d", "/x/y"}, {"d=/x; d=$d/y", "$d", "/x/y /x"}, {"a=/x; b=/y", "$a$b", "/x/y"}, {"a=1; a=2; b=3; b=4", "$a$b", "24 23 14 13"},
		{"d=/a ls", "$d", "/a ?"}, {"d=/a ls; d=/b", "$d", "/b /a ?"}, {"export d=/a", "$d", "/a"}, {"local d=/a e=/b", "$e", "/b"}, {"readonly d=/a", "$d", "/a"}, {"declare d=/a", "$d", "/a"}, {"typeset d=/a", "$d", "/a"}, {"echo d=/a", "$d", "$d"},
		{"d=/a; read d", "$d", "? /a"}, {"read d; d=/a", "$d", "/a ?"}, {"d=/a; for d in b; do ls; done", "$d", "? /a"}, {"d=/a; for e in d; do ls; done", "$d", "/a"}, {"read d", "$d", "?"}, {"d=/a; read -r e d", "$d", "? /a"}, {"d=/a; d+=/b", "$d", "? /a"},
		{"f=$1", "${f%/*}", "${1%/*}"}, {"f=$1; g=$f", "${g##*/}", "${1##*/}"}, {"f=/a/b", "${f%/*}", "?"}, {"f=$1", "${f/a/b}", "${f/a/b}"},

		// too many words: nothing is known of it
		{"a=1; a=2; b=3; b=4; b=5", "$a$b", "25 24 23 15 $a$b"}, {"a=1; a=2; b=3; b=4; b=5; d=$a$b", "$d", "25 24 23 ?"},

		// what else may set it, whatever is known already
		{"d=/a; printf -v d x", "$d", "? /a"}, {"d=/a; printf -vd x", "$d", "? /a"}, {"d=/a; printf x d2", "$d", "/a"}, {"d=/a; d[0]=x", "$d", "? /a"}, {"d=(a b)", "$d", " ?"}, {"d+=(a b)", "$d", "?"}, {"d=/a; declare -n r=d", "$d", "? /a"},
		{"declare -n r=d; d=/a", "$d", "/a ?"}, {"typeset -n r=$1; d=/a", "$d", "/a"}, {"declare -l d=/A", "$d", "? /A"}, {"declare -a d=/a", "$d", "/a"}, {"declare -x d", "$d", "$d"}, {"d=/a; export d", "$d", "/a"}, {"local d; d=/a", "$d", "/a"},
		{"d=/a; echo ${d:=/b}", "$d", "/a ?"}, {"d=/a; echo ${d=/b}", "$d", "/a ?"}, {"d=/a; echo ${d::=/b}", "$d", "/a ?"}, {"d=/a; echo ${d:-/b}", "$d", "/a"}, {"d=/a; read -r -t 5 -n 20 -u 0 -d X -p a d", "$d", "? /a"}, {"d=/a; read -ra d", "$d", "? /a"}, {"d=/a; read -rad", "$d", "? /a"},
		{"REPLY=/a; read", "$REPLY", "? /a"}, {"REPLY=/a; read d", "$REPLY", "? /a"}, {"REPLY=/a; select d in b; do ls; done", "$REPLY", "? /a"}, {"MAPFILE=/a; mapfile", "$MAPFILE", "? /a"}, {"MAPFILE=/a; readarray", "$MAPFILE", "? /a"}, {"OPTARG=/a; getopts a o", "$OPTARG", "? /a"}, {"d=/a; getopts a d", "$d", "? /a"}, {"d=/a; mapfile -t d", "$d", "? /a"}, {"d=/a; unset d", "$d", "? /a"},
		{"d=/a; foo d", "$d", "? /a"}, {"d=/a; foo d[1]", "$d", "? /a"}, {"d=/a; foo d.txt ./d -d", "$d", "/a"}, {"d=/a; for f in d; do ls; done", "$d", "/a"}, {"d=/a; env d=/b sh", "$d", "/b ? /a"}, {"d=/a; sudo d=/b sh", "$d", "/b ? /a"}, {"d=/a; foo d=/b", "$d", "/a"},
		{"d=/a; source x", "$d", "? /a"}, {"d=/a; . x", "$d", "? /a"}, {". x; d=/a", "$d", "/a"}, {"d=/a; e=/b; . x", "$d$e", "?? ?/b /a? /a/b"}, {`d=/a; eval "$(foo)"`, "$d", "? /a"}, {"d=/a; eval `foo`", "$d", "? /a"}, {`d=/a; eval "$x"`, "$d", "? /a"}, {`d=/a; eval "ls $x"`, "$d", "/a"}, {"d=/a; bash -c 'e=1; ls'", "$d", "/a"},

		// a name that the line works out may be any
		{`d=/a; declare "$n=x"`, "$d", "/a ?"}, {`d=/a; export ${n}=x`, "$d", "/a ?"}, {`d=/a; printf -v "$n" x`, "$d", "/a ?"}, {`d=/a; printf %s "$n"`, "$d", "/a"}, {`d=/a; eval "$n=x"`, "$d", "/a ?"}, {`d=/a; read $n`, "$d", "/a ?"}, {`d=/a; $n x`, "$d", "/a"},

		// a loop that makes one text longer and longer says nothing of the other variables
		{"e=/c; while x; do " + strings.Repeat("d=$d/b; ", 514) + "done", "$e", "/c"},

		// what runs again, or later than it is written
		{"d=/a; for i in 1; do ls; d=/b; done", "$d", "/b /a"}, {"d=/a; for i in 1; do d=$d/b; done", "$d", "/a/b /a/b/b ?/b/b ?"}, {"a=/a; b=/a; c=/a; while x; do a=$b; b=$c; c=/b; done", "$a", "/a /b ?"},
	} {
		v := newLineVars(c.line + " " + c.w)
		cmds, _ := shellcmd.Given(c.line)
		v.ahead(c.line, cmds)
		for _, cmd := range cmds {
			v.note(cmd)
		}
		got := strings.ReplaceAll(strings.Join(v.in(c.w, whole), " "), shellcmd.Worked, "?")
		if got != c.want {
			t.Errorf("%s: %s is %q, want %q", c.line, c.w, got, c.want)
		}
	}
	line := strings.Repeat("d=$d/a; ", 100)
	v := newLineVars(line)
	cmds, _ := shellcmd.Given(line)
	for _, cmd := range cmds {
		v.note(cmd)
	}
	if texts := v.texts["d"]; len(texts) != maxValues || texts[maxValues-1] != shellcmd.Worked {
		t.Errorf("the texts of one variable: %q", texts)
	}
	v = newLineVars("ls $e")
	cmds, _ = shellcmd.Given("d=/a; read x; source y; echo $e")
	for _, cmd := range cmds {
		v.note(cmd)
	}
	if len(v.texts) != 0 {
		t.Errorf("kept, and nobody reads it: %q", v.texts)
	}
	// each turn takes the text one variable further, and there are more of them than turns: any may have it
	names, loop := "abcdefghijklmnop", "while x; do "
	set := ""
	for i := range names {
		set += names[i:i+1] + "=/x; "
		if i > 0 {
			loop += names[i-1:i] + "=$" + names[i:i+1] + "; "
		}
	}
	line = set + loop + "p=$1; done; cd $a"
	v = newLineVars(line)
	cmds, _ = shellcmd.Given(line)
	v.ahead(line, cmds)
	if !slices.Contains(v.in("$a", nil), shellcmd.Worked) {
		t.Errorf("a long way through a loop: %q", v.in("$a", nil))
	}
	v = &lineVars{texts: map[string][]string{"d": {strings.Repeat("a", maxPath)}}}
	if got := v.in("$d$d$d", nil); len(got) > 1 || slices.ContainsFunc(got, func(w string) bool { return len(w) > 2*maxPath }) {
		t.Errorf("a word of %d bytes", len(got[0]))
	}
}
