// SPDX-License-Identifier: Apache-2.0

package shellcmd

import (
	"slices"
	"strings"
	"testing"
)

// Behind a count of lines or of more than one name, GNU xargs 4.10 has the place of an -I before it no more.
func TestACountTakesThePlaceOfXargsBack(t *testing.T) {
	read := func(options string) *Options { return (*Options)(nil).and("xargs", strings.Fields(options)) }
	for _, count := range []string{"-n 2", "-n2", "-rn 2", "-rn2", "-0n2", "--max-args=2", "--max-args 2", "--max-a=2", "-L 1", "-L1", "-rL2", "-l", "-l1", "-rl", "--max-lines", "--max-lines=1", "--max-l", "-n 1 -n 2", "-n 2 -n 1", "-L 2 -n 1"} {
		for _, place := range []string{"-I X", "-IX", "-iX", "--replace=X", "-rI X"} {
			if o := read(place + " " + count); o.takes("aX") || !o.may("aX") || o.only || !slices.Contains(o.marks(), "X") {
				t.Errorf("%s %s: %+v", place, count, o)
			}
			if o := read(count + " " + place); !o.takes("aX") || o.may("aX") || !o.only {
				t.Errorf("%s %s: %+v", count, place, o)
			}
			if o := read(place + " " + count + " " + place); !o.takes("aX") || !o.only {
				t.Errorf("%s %s %s: %+v", place, count, place, o)
			}
		}
	}
	for _, other := range []string{"-n 1", "-n1", "-n 01", "-n +1", "--max-args=1", "-P 2", "-s 999", "-x", "-t", "-r", "-E e", "-e", "-a f", "-d n", "-an2", "-dn"} {
		if o := read("-I X " + other); !o.takes("aX") || !o.only {
			t.Errorf("-I X %s: %+v", other, o)
		}
	}
	if o := read("-I a -n 2 -I X"); o.may("a") || !o.takes("X") { // the first one is gone for good
		t.Errorf("two places: %+v", o)
	}
	if o := read("-n 2"); o.only || o.may("X") {
		t.Errorf("no place: %+v", o)
	}
	if o := read("-J X"); o.only || !o.takes("X") { // BSD: without the place the names come at the end
		t.Errorf("-J: %+v", o)
	}
	for options, want := range map[string]bool{"-I X": false, "-I X -L1": true, "": true, "-J X": true} {
		if c := (Cmd{Words: []string{"rm", "a"}, By: read(options), Grows: true, Fed: [][]string{{"echo", "b"}}}); c.AtEnd() != want {
			t.Errorf("xargs %s rm a: at the end %v", options, !want)
		}
	}
}

// What the options of GNU parallel 20240222 name a place, as --dry-run answers.
func TestPlacesThatOptionsOfParallelName(t *testing.T) {
	for _, c := range []struct {
		options          []string
		take, none, both string // words with a place, without one, and those that are read both ways
	}{
		{[]string{"-I", "X", "-n", "2"}, "X", "{} zz", ""},
		{[]string{"-I", "X", "-L1"}, "X", "zz", ""},
		{[]string{"-I", "X", "-I", "Y"}, "Y", "X {} zz", ""},
		{[]string{"-I", "X", "-i", "Y"}, "X Y", "zz", ""},
		{[]string{"--rpl", "DD s:a:b:"}, "DD aDDb {} {.}", "zz", ""},
		{[]string{"--rpl=DD s:a:b:"}, "DD", "zz", ""},
		{[]string{"--rp", "DD"}, "DD", "zz", ""},
		{[]string{"--rpl", "{d} s:a:b:"}, "{d} {1d} {-1d}", "{dd} zz", ""},
		{[]string{"--rpl", "{x(.)} s:$$1::"}, "{}", "zz", "{xf}"},
		{[]string{"--er", "EE"}, "EE {} {/}", "{.} {1.} zz", ""},
		{[]string{"--ext", "EE"}, "EE", "{.}", ""},
		{[]string{"--bnr", "BB"}, "BB {.}", "{/} {1/}", ""},
		{[]string{"--basenamereplace=BB"}, "BB", "{/}", ""},
		{[]string{"--dnr", "DD"}, "DD", "{//} {1//}", ""},
		{[]string{"--dirname", "DD"}, "DD", "{//}", ""},
		{[]string{"--bner", "BB"}, "BB", "{/.}", ""},
		{[]string{"--seqreplace", "SS"}, "SS", "{#}", ""},
		{[]string{"--slotreplace", "SS"}, "SS", "{%}", ""},
		{[]string{"--plus"}, "{} {.} {#}", "zz", "{+/} {##} {..} {%.txt} {/a/b} {:3}"},
		{nil, "{}", "{+/} {..} {%.txt} {:3} zz", ""},
	} {
		o := (*Options)(nil).and("parallel", c.options)
		for _, w := range strings.Fields(c.take) {
			if !o.takes(w) {
				t.Errorf("%q: %s is no place", c.options, w)
			}
		}
		for _, w := range strings.Fields(c.none) {
			if o.takes(w) || o.may(w) {
				t.Errorf("%q: %s is a place", c.options, w)
			}
		}
		for _, w := range strings.Fields(c.both) {
			if o.takes(w) || !o.may(w) {
				t.Errorf("%q: %s is not read both ways", c.options, w)
			}
		}
	}
	for options, want := range map[string]string{"": "cd {=1=}; ls ,,a;b,, {=1=", "--parens ,,,,": "cd {_= s:a:b:; =}; ls {=1=} {_=1=", "--parens x": "cd {=1=}; ls ,,a;b,, {=1="} {
		o := (*Options)(nil).and("parallel", strings.Fields(options))
		if got := o.plain("cd {= s:a:b:; =}; ls ,,a;b,, {=1="); got != want {
			t.Errorf("%s: %q, want %q", options, got, want)
		}
	}
	var many []string
	for i := range maxMarks + 2 {
		many = append(many, "--rpl", strings.Repeat("x", i+1))
	}
	if at := (Cmd{Words: []string{"rm", "zz"}, By: (*Options)(nil).and("parallel", many)}).PutIn(); at != 0 {
		t.Errorf("with too many places to tell each word counts as one: %d", at)
	}
	if got := (Cmd{By: (*Options)(nil).and("parallel", many)}).Places().Folders("zz", "a/b"); strings.Join(got, " ") != "a/b b a ." {
		t.Errorf("with too many places to tell a word leads to %q", got)
	}
}

// Where a cd to a word leads with a name in it.
func TestFoldersOfAName(t *testing.T) {
	p := Cmd{By: (*Options)(nil).and("parallel", []string{"-I", "QQ", "--rpl", "DD s:a:b:", "--rpl", "{x(.)} s:$$1::", "--parens", "<::>"})}.Places()
	around := "/a/b/c c /a/b b /a a /"
	for w, want := range map[string]string{
		"QQ": "/a/b/c", "$1": "/a/b/c", "${1}": "/a/b/c", "$@": "/a/b/c", "$(dirname QQ)": "/a/b", "$(dirname \"$1\")/x": "/a/b/x", "$HOME/x": "$HOME/x", "x": "x", "$(pwd)": "$(pwd)", "{//}": "/a/b", "${1%/*}": "/a/b",
		"DD": around, "<:s:a:b:>": around, "$(realpath QQ)": around, "`realpath $1`": around, "$(dirname $(dirname QQ))": around, "$(dirname `dirname QQ`)": around, "$(dirname DD)": around, "$(dirname $d)": around, "$(dirname {}/..)": "/a/b/c", "$(dirname $HOME/x)": "$HOME", "$(dirname ~/x)": "~", "$(dirname QQ/..)": "/a/b/c",
		"$(/usr/bin/dirname QQ)": around, "${1%/c}": around, "${1/c/}": around, "$d": around, "{+/}": around, "{= s:a:b: =}": around, "$(realpath $(echo QQ))": around, "$(realpath QQ": around, "`realpath QQ": around,
		"{xq}/x":           "/a/b/c/x c/x /a/b/x b/x /a/x a/x //x",
		"$(realpath QQ)/x": "/a/b/c/x c/x /a/b/x b/x /a/x a/x //x", strings.Repeat("x", maxWorkedOut+1): around,
	} {
		if got := p.Folders(w, "/a/b/c"); strings.Join(got, " ") != want {
			t.Errorf("%.40s: %q, want %q", w, got, want)
		}
	}
	for name, want := range map[string]string{"a/b": "a/b b a .", "a": "a .", "/": "/", "~/a": "~/a a ~ .", "/a/": "/a/ a /", "": ""} {
		if got := p.Folders("DD", name); strings.Join(got, " ") != want {
			t.Errorf("%s: %q, want %q", name, got, want)
		}
	}
	if n := len(p.Folders("DD", strings.Repeat("a/", 1000))); n > maxAround+2 {
		t.Errorf("%d folders", n)
	}
	if got := p.Folders("DD", strings.Repeat("a", maxWorkedOut+1)); len(got) != 1 {
		t.Errorf("%d folders of a name that is too long", len(got))
	}
}
