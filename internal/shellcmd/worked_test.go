// SPDX-License-Identifier: Apache-2.0

package shellcmd

import (
	"path"
	"strings"
	"testing"
)

func asItIs(w string) string { return w }

// fromW is a path as seen from /w.
func fromW(p string) string {
	if path.IsAbs(p) || strings.HasPrefix(p, "~") || strings.HasPrefix(p, "$") {
		return p
	}
	return path.Join("/w", p)
}

// What a word is with a name in it: exactly, as a bash 5.2 and GNU parallel 20240222 make it.
func TestWhatIsMadeOfAName(t *testing.T) {
	p := Cmd{By: (*Options)(nil).and("parallel", []string{"-I", "QQ"})}.Places()
	for _, c := range []struct{ name, w, want string }{
		{"/a/b/c", "QQ", "/a/b/c"}, {"/a/b/c", "$1", "/a/b/c"}, {"/a/b/c", "${1}/x", "/a/b/c/x"}, {"/a/b/c", "$@", "/a/b/c"}, {"/a/b/c", "x", "x"}, {"/a/b/c", "$HOME/x", "$HOME/x"},
		{"/a/b/c", "$(dirname QQ)", "/a/b"}, {"/a/b/c", `$(dirname "$1")/x`, "/a/b/x"}, {"/a/b/c", `"$(dirname -- "$1")"`, `"/a/b"`}, {"/a/b/c", "$(dirname $(dirname QQ))", "/a"}, {"/a/b/c", "$(dirname `dirname QQ`)", "/a"},
		{"/a/b/c", "`dirname QQ`", "/a/b"}, {"/a/b/c", "$(/usr/bin/dirname QQ)", "/a/b"}, {"/a/b/c", "$(command dirname QQ)", "/a/b"}, {"/a/b/c", "$(dirname QQ 2>/dev/null)", "/a/b"}, {"/a/b/c", "$(dirname $HOME/x)", "$HOME"},
		{"/a/b/c", `$(dirname QQ/\))/x`, "/a/b/c/x"}, {"/a/b/c", "$(dirname ~/x)", "~"}, {"/a/b/c", "$(pwd)", "/w"}, {"/a/b/c", "$(foo /x)", "$(foo /x)"}, {"/a/b/c", "$(basename QQ)", "c"}, {"/a/b.c", "$(basename QQ .c)", "b"}, {"/a/b/", "$(basename QQ)", "b"}, {"/a/b-old", "$(basename QQ -old)", "b"}, {"/a/b/c", "$(echo QQ)", "/a/b/c"},
		{"/a/b/c", "$(echo -n QQ)", "/a/b/c"}, {"/a/b/c", "$(printf %s QQ)", "/a/b/c"}, {"/a/b/c", "$(printf '%s\\n' QQ)", "/a/b/c"}, {"b", "$(realpath QQ)", "/w/b"}, {"b", "$(realpath -m -- QQ)", "/w/b"}, {"b", "$(readlink -f QQ)", "/w/b"},
		{"b", "$(cd QQ && pwd)", "/w/b"}, {"b", "$(cd QQ; pwd -P)", "/w/b"}, {"b", "$(cd $(dirname QQ) && pwd)", "/w"}, {"b", "$(dirname QQ)", "."}, {"/a/b/", "$(dirname QQ)", "/a"},
		{"/a/b/c", "{//}", "/a/b"}, {"/a/b/c", "{1//}", "/a/b"}, {"/a/b/c", "{/}", "c"}, {"/a/b/", "{/}", ""}, {"/a/b.c.d", "{.}", "/a/b.c"}, {"/a/b.c.d", "{1.}", "/a/b.c"}, {"/a/b.c.d", "{..}", "/a/b"}, {"/a/b.c", "{..}", "/a/b.c"},
		{"/a.b/c", "{.}", "/a.b/c"}, {"/a/.v.bak", "{.}", "/a/.v"}, {"/a/b.c.d", "{/.}", "b.c"}, {"/a/b.c", "{+/}", "/a"}, {"b", "{+/}", ""}, {"/a/b.c", "{%.c}", "/a/b"}, {"/a/b.c", "{#/a}", "/b.c"},
		{"/a/b/c", "${1%/*}", "/a/b"}, {"b", "${1%/*}", "b"}, {"/a/b/", "${1%/*}", "/a/b"}, {"/b", "${1%/*}", ""}, {"/a/b/c", "${1%%/*}", ""}, {"a/b/c", "${1%%/*}", "a"}, {"/a/b/c", "${1##*/}", "c"}, {"a/b/c", "${1#*/}", "b/c"},
		{"/a/b.c.d", "${1%.*}", "/a/b.c"}, {"/a.b/c", "${1%.*}", "/a"}, {"/a/b.c.d", "${1%%.*}", "/a/b"}, {"/a/b.bak", "${1%.bak}", "/a/b"}, {"/a/b", "${1%.bak}", "/a/b"}, {"/a/b", "${1#/a}", "/b"}, {"/a/b", "${@%/b}", "/a"},
	} {
		if got, exact := p.Folders(c.w, c.name, fromW); !exact || got[0] != c.want {
			t.Errorf("%s in %s: %q (exact %v), want %q", c.name, c.w, got, exact, c.want)
		}
	}
	for _, w := range []string{"$(foo QQ)", "$(git -C QQ rev-parse --show-toplevel)", "$(dirname QQ | cat)", "$(dirname QQ x)", "$(dirname -z QQ)", "$(basename -s .c QQ)", "$(echo -e QQ)", "$(realpath --relative-to=/a QQ)", "$(readlink QQ)", "$(dirname QQ >x)",
		"$(d=QQ; echo $d)", "$(HOME=/x; echo $HOME)", "$(printf x%s QQ)", "$(cd QQ && ls)", "$(cd QQ || pwd)", "$(echo QQ && pwd && ls)", "$(echo QQ/*)", "$(dirname $d)", "$d", "${d}", "${1/a/b}", "${1%[a]}", `${1%\}}`, "${1%$2}", "${1:-x}", "${1^}", "{= s:a:b: =}", "{=1=}", "{+.}", "{#}", "{a}",
		"$(foo QQ", "`foo QQ", strings.Repeat("$(dirname ", 12) + "QQ" + strings.Repeat(")", 12), strings.Repeat("x", maxWorkedOut+1)} {
		if got, exact := p.Folders(w, "b/c", fromW); exact || strings.Join(got, " ") != "b/c /w/b/c c /w/b b /w w /" {
			t.Errorf("%.50s: %q (exact %v)", w, got, exact)
		}
	}
	if got, _ := p.Folders("$(foo QQ)/x", "/a/b", fromW); strings.Join(got, " ") != "/a/b/x /a/b/x b/x /a/x a/x //x" {
		t.Errorf("a path behind it: %q", got)
	}
	o := Cmd{By: (*Options)(nil).and("parallel", []string{"--rpl", "DD s:a:b:", "--rpl", "{x(.)} s:$$1::", "--parens", "<::>"})}.Places()
	for _, w := range []string{"DD", "<:s:a:b:>", "<:s", "{xq}", "$(dirname DD)"} {
		if got, exact := o.Folders(w, "b", fromW); exact || strings.Join(got, " ") != "b /w/b b /w w /" {
			t.Errorf("%s: %q (exact %v)", w, got, exact)
		}
	}
	if n, _ := p.Folders("$d", strings.Repeat("/a", 1000), asItIs); len(n) > maxAround+2 {
		t.Errorf("%d folders", len(n))
	}
	if got, _ := p.Folders("$d", strings.Repeat("a", maxWorkedOut+1), asItIs); len(got) != 1 {
		t.Errorf("%d folders of a name that is too long", len(got))
	}
}

// A substitution without a name is known too, when its programs only work out a path.
func TestLiteral(t *testing.T) {
	for w, want := range map[string]string{
		"$(dirname /a/b)": "/a", "$(dirname /a/b)/c": "/a/c", "`dirname /a/b`": "/a", "$(pwd)/x": "/w/x", "$(realpath a)": "/w/a", "$(dirname $HOME/a)": "$HOME", "$(cd /a && pwd)": "/a",
		"$(dirname $1)": "", "$(foo /a)": "", "$x": "", "/a": "", "$(dirname {})": "", "$(dirname /a/b)/$x": "",
	} {
		got, ok := Literal(w, fromW)
		if ok != (want != "") || ok && got != want {
			t.Errorf("%s: %q %v, want %q", w, got, ok, want)
		}
	}
}

// Which words are a place and nothing else, and which have one.
func TestWholeAndHas(t *testing.T) {
	p := Cmd{By: (*Options)(nil).and("parallel", []string{"-I", "QQ", "--rpl", "DD s:a:b:"})}.Places()
	for w, want := range map[string][2]bool{"QQ": {true, true}, "{}": {true, true}, "{2}": {true, true}, "$1": {true, true}, "${1}": {true, true}, "$@": {true, true}, "QQ/x": {false, true}, "$1x": {false, true}, "{.}": {false, true}, "{/}": {false, true},
		"DD": {false, true}, "$d": {false, true}, "`x`": {false, true}, "x": {false, false}, "": {false, false}} {
		if got := [2]bool{p.Whole(w), p.Has(w)}; got != want {
			t.Errorf("%s: %v, want %v", w, got, want)
		}
	}
}
