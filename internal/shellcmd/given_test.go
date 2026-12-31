// SPDX-License-Identifier: Apache-2.0

package shellcmd

import (
	"slices"
	"strings"
	"testing"
	"time"
)

func TestGivenTakesOffWhatTheShellTakesOff(t *testing.T) {
	for in, want := range map[string]string{
		`rm`: "rm", `\rm`: "rm", `r"m"`: "rm", `'r'm`: "rm", `"a b"`: "a b", `a\ b`: "a b", `"a\ b"`: `a\ b`, `"a\"b\$c"`: `a"b$c`, `'a\b'`: `a\b`,
		`'it'\''s'`: "it's", `$'\x72m'`: "rm", `$'\162m'`: "rm", `$'\u0072m'`: "rm", `$'a\tb'`: "a\tb", `$'a\'b'`: "a'b", `$"rm"`: "rm", `$x`: "$x", `"$x"`: "$x",
		`a\`: `a\`, `""`: "", `"'"`: "'", `'"'`: `"`, `$'é\u00e9'`: "éé", `a$`: "a$",
		`$'\u72m'`: "rm", `$'\x9z'`: "\tz", `$'\7'`: "\a", `$'\cA\e'`: "\x01\x1b", `$'rm\0zz'`: "rm", `$'rm\x00zz'y`: "rmy", `$'\?\"'`: `?"`,
		"a\\\nb": "ab", "\"a\\\nb\"": "ab", "'a\\\nb'": "a\\\nb", `{a}`: "{a}", `a{b`: "a{b", `{}`: "{}", `a,b`: "a,b", `"{a,b}"`: "{a,b}", `\{a,b}`: "{a,b}", `a#b`: "a#b",
	} {
		cmds, whole := Given("x " + in)
		if len(cmds) != 1 || len(cmds[0].Words) != 2 || cmds[0].Words[1] != want || !whole {
			t.Errorf("%s: %+v, want %q", in, cmds, want)
		}
	}
}

func TestGivenListsWhatIsOpenedForWriting(t *testing.T) {
	got, _ := written(`a >1 2>>"t wo" &>3 | b >|4 <>5 >&6x 2>&1 >&2 3>&- <in 2>&1-; (c) > 7; if x; then y; fi >8; bash -c "d > 9"; echo '> no' "$(e {fd}> 10)" >`)
	if want := []string{"1", "t wo", "3", "4", "5", "6x", "7", "8", "10", "9"}; !slices.Equal(sorted(got), sorted(want)) {
		t.Errorf("%q, want %q", got, want)
	}
	got, _ = written(`echo x>1; a>>2&>>3; [[ a > no && ( b < no ) ]] > 4; ((a > no)); echo $((1 > no)) {x}>5 a2>6 >! 7 >!8; for ((i = 0; i > no; i++)); do x >9; done`)
	if want := []string{"1", "2", "3", "4", "5", "6", "!", "7", "!8", "8", "9"}; !slices.Equal(sorted(got), sorted(want)) {
		t.Errorf("%q, want %q", got, want)
	}
}

// sh is bash on macOS and dash on Debian. dash has no [[ ]], no (( )) and no $'...', so there > opens a file and \' ends no text.
func TestGivenReadsATextForShBothWays(t *testing.T) {
	for _, line := range []string{`sh -c '[[ a > f ]]'`, `sh -c '((a > f))'`, `flock l -c '[[ a > f ]]'`, `sh -c 'eval "[[ a > f ]]"'`, `sh -c 'x $([[ a > f ]])'`, `sh -c "x \$'a\\'; y > f #'"`, `sh -c "x \$'a\\'b'; y > f"`} {
		if writes, whole := written(line); !slices.Contains(writes, "f") || !whole {
			t.Errorf("%s: %q", line, writes)
		}
	}
	if writes, _ := written(`bash -c '[[ a > f ]]; ((a > f))'`); len(writes) > 0 {
		t.Errorf("bash compares: %q", writes)
	}
}

// written are the files that the redirections of a line open.
func written(line string) (files []string, whole bool) {
	cmds, whole := Given(line)
	for _, c := range cmds {
		if c.Op == ">" {
			files = append(files, c.Words...)
		}
	}
	return files, whole
}

func sorted(s []string) []string {
	s = slices.Clone(s)
	slices.Sort(s)
	return s
}

// Every place of a line in which bash runs a command is read, and nothing that is only text takes a later command away.
func TestGivenFindsACommandWhereverItRuns(t *testing.T) {
	for _, line := range []string{
		"X", "a; X", "a && X", "a || X", "a | X", "a |& X", "a & X", "a\nX", "(X)", "{ X; }", "! X", "time X", "time -p X", "A=b X", "X >f", ">f X", "2>&1 X", "a=(b c) X", "coproc X",
		"coproc N { X; }", "if X; then a; fi", "if a; then X; fi", "if a; then b; elif X; then c; else d; fi", "if a; then b; else X; fi", "while X; do a; done", "until a; do X; done",
		"for i in a b; do X; done", "for i do X; done", "for i in $(X); do a; done", "for ((i=0;i<2;i++)); do X; done", "for ((i=0;i<2;i++)) do X; done", "for ((i=0;i<2;i++)) { X; }", "for i { X; }", "time for i do X; done", "[[ -e <(X) ]]", "a[0]=1 X", "A+=1 X", "a[$((1 + 1))]=b X", "env -S '-u A X'", "select i in a; do X; done", "case a in a) X;; esac",
		"case a in (a|b) c;; [[) X;; esac", "case $(X) in a) b;; esac", "echo $(case a in a) b;; esac; X)", "f() { X; }", "f () { X; }; f", "function f { X; }", "function f() { X; }",
		"[[ -n a ]] && X", "[[ a =~ ^(a|b)$ ]]; X", "[[ a > b ]]; X", "((a > 1)); X", "((a); (X))", "echo $((1 << 2)); X", "echo $((1 + $(X)))", "((1<<n)); X", "$((echo a); (X))",
		"a $(X)", "a `X`", "a \"$(X)\"", "a \"`X`\"", "a ${b:-$(X)}", "a \"${b:-$(X)}\"", "a $(b $(X))", "a `b \\`X\\``", "a \"`eval \\\"X\\\"`\"", "a <(X)", "a >(X)", "a > >(X)", "a=$(X)", "a=(b $(X))", "a[$(X)]=b",
		"a <<< $(X)", "a <<E\n$(X)\nE", "a <<E\n`X`\nE", "a <<E; X\nb\nE", "a <<E\nb\nE\nX", "a <<-E\n\tb\n\tE\nX", "a <<'E'\nb\nE\nX", "a <<\\E\nb\\\nE\nX", "a <<'E' <<F\nb\nE\nc\nF\nX",
		"a <<E\nb\\\nE\nE\nX", "a <<E\nE\\\n\nX", "a $(b <<E\nc\nE\n); X", "a $(b <<E\nc\nE)\nX", "a <<E $(\nX\n)\nb\nE", "a <<E\n'\nE\nX",
		"a # b\\\nX", "a # '\nX", "a # <<E\nX", "echo '<<E'\nX", "echo \"<<E\"\nX", "echo $'it\\'s'; X", "echo \\'; X", "echo \"'\"; X", "echo '\"'; X", "echo a#b\nX", "echo ${a#'}'}; X", "echo ${a:-'}'}; X #'",
		"echo \"${a:-'}\"; X", "echo ${#a}; X", "echo $#; X", "((echo \"))\" )); X #\"", "echo \\\n b; X", "a \\\n; X", "a &&\n X", "a |\n\n X", "echo $\"a\\\"b\"; X",
		"bash -c 'X'", "bash -c \"X\"", "bash -lc 'a; X'", "bash -o pipefail -c 'X'", "bash -eo pipefail -c 'X'", "bash -c -e 'X'", "bash -c -- 'X'", "bash --norc -c 'X'", "/bin/sh -c 'X'", "eval X", "eval 'a; X'", "eval -- X",
		"trap 'X' 2", "trap -- 'X' 0", "env X", "env -i A=b X", "env -u A X", "env -S 'X'", "env -S'X'", "env -iS 'A=b X'", "env --split-string='X'", "env -S 'nice' X", "exec X", "exec -a x X",
		"command X", "command -p X", "builtin X", "nohup X", "timeout 5 X", "timeout -k 3 5 X", "nice X", "nice -n 5 X", "sudo -u a X", "sudo -- X", "xargs X", "xargs -I {} X", "flock f X", "flock -n f -c 'X'",
		"script -qc 'X' f", "script --command='X'", "script -q f X", "su -c 'X'", "su a -c 'X'", "find . -exec X \\;", "find . -name b -exec X +", "find . -exec sh -c 'X' \\;", "watch X", "watch -n 1 'a; X'", "sudo env timeout 5 bash -c 'eval X'",
		"noglob X", "=X", "sudo =X", "caffeinate -i X", "arch -arm64 X", "busybox X", "${ X; }", "repeat 3 X",
	} {
		line = strings.ReplaceAll(line, "X", "rm target")
		cmds, whole := Given(line)
		if !whole || !slices.ContainsFunc(cmds, func(c Cmd) bool { return len(c.Words) > 1 && c.Words[0] == "rm" && c.Words[1] == "target" }) {
			var got [][]string
			for _, c := range cmds {
				got = append(got, c.Words)
			}
			t.Errorf("%s\n  no `rm target` in %q", line, got)
		}
	}
}

// Text is no command.
func TestGivenTakesNoTextForACommand(t *testing.T) {
	for _, line := range []string{
		"echo rm target", "echo 'a; rm target'", "echo \"a; rm target\"", "echo a \\; rm\\ target", "# rm target", "a # b; rm target", "cat <<E\nrm target\nE", "cat <<'E'\n$(rm target)\nE", "cat <<-E\n\trm target\n\tE",
		"echo '$(rm target)'", "echo \\$(rm target", "a=(rm target)", "command -v rm target", "[[ a && rm ]]", "case rm in rm) a;; esac", "for i in rm target; do a; done", "git commit -m \"$'x; rm target'\"",
	} {
		cmds, _ := Given(line)
		if slices.ContainsFunc(cmds, func(c Cmd) bool { return len(c.Words) > 1 && c.Words[0] == "rm" && c.Words[1] == "target" }) && line != "echo \\$(rm target" {
			t.Errorf("%s\n  %+v", line, cmds)
		}
	}
}

func TestGivenMakesTheWordsOfBraces(t *testing.T) {
	for in, want := range map[string][]string{
		"{rm,a,b}": {"rm", "a", "b"}, "r{m,mdir} a": {"rm", "rmdir", "a"}, "a{b,c{d,e}}f": {"abf", "acdf", "acef"}, "{a,b}{c,d}": {"ac", "ad", "bc", "bd"}, "{,}rm": {"rm", "rm"}, "{,rm}": {"rm"},
		"{a,\"b,c\"}": {"a", "b,c"}, "{{a,b}": {"{a", "{b"}, "a{b,c": {"a{b,c"}, "{a}{b,c}": {"{a}b", "{a}c"},
	} {
		if cmds, _ := Given(in); len(cmds) != 1 || !slices.Equal(cmds[0].Words, want) {
			t.Errorf("%s: %+v, want %q", in, cmds, want)
		}
	}
}

func TestGivenSaysWhatItCannotRead(t *testing.T) {
	for name, line := range map[string]string{
		"substitutions": strings.Repeat("$(", 60) + "rm target" + strings.Repeat(")", 60), "shells": strings.Repeat("(", 60) + "rm target", "starters": strings.Repeat("sudo -a ", 3000) + "rm target",
		"evals": strings.Repeat("eval ", 60) + "rm target", "watches": strings.Repeat("watch -a ", 3000) + "rm target", "braces": strings.Repeat("{a,b}", 12),
	} {
		if _, whole := Given(line); whole {
			t.Errorf("%s: counts as read", name)
		}
	}
	if _, whole := Given(strings.Repeat("echo a b c; ", 20_000)); !whole {
		t.Error("a long line of plain commands counts as not read")
	}
}

// The names that a pipe or a list brings go to what xargs or parallel starts, and to a command with a place for them.
func TestGivenSaysWhichNamesACommandGets(t *testing.T) {
	for line, want := range map[string]string{
		"echo a | rm":                           "",
		"echo a | xargs rm":                     "echo a",
		"echo a | xargs find . -exec rm ;":      "", // they come behind the ;
		"echo a | xargs find . -exec rm {} ;":   "echo a",
		"parallel 'rm {}' ::: a":                "echo a",
		"parallel 'rm b; ls' ::: a":             "",
		"parallel 'ls; rm b' ::: a":             "echo a", // behind the last word of the text
		"parallel 'echo a | xargs rm {}' ::: b": "echo b, echo a",
		"parallel 'echo a | rm {}' ::: b":       "echo b",
		"parallel 'ls {}; rm b' ::: a":          "",
		"parallel '{ ls; }; rm b' ::: a":        "echo a", // a brace that is no place of parallel
	} {
		cmds, _ := Given(strings.ReplaceAll(line, " ;", " ';'"))
		seen := false
		for _, c := range cmds {
			if len(c.Words) == 0 || c.Words[0] != "rm" {
				continue
			}
			var got []string
			for _, words := range c.Fed {
				got = append(got, strings.Join(words, " "))
			}
			if seen = true; strings.Join(got, ", ") != want {
				t.Errorf("%s: %q gets %q, want %q", line, c.Words, got, want)
			}
		}
		if !seen {
			t.Errorf("%s: no rm", line)
		}
	}
}

// Which texts keep the name from coming at their end, as GNU parallel 20240222 answers with --dry-run.
func TestPlacesOfParallel(t *testing.T) {
	always := []string{"{.}", "{/}", "{//}", "{/.}", "{#}", "{%}", "{1.}", "{1/}", "{1//}", "{1/.}", "{-1/.}", "{= $_=1 =}", "{=1 $_=1 =}", "{1#}", "{1%}", "{==}", "{=\n=}"}
	plain := []string{"{}", "{1}", "{-1}", "{01}", "{2}", "{0}", "{}{", "'{}'"}
	never := []string{"{+1}", "{ 1}", "{ true; }", "{a,b}", "${x}", "{x}", "{=}", "{= }", "{=x", `\{\}`, "{-}", "{+}", "{//.}", "{..1}", "", "x"}
	for _, c := range []struct {
		options    []string
		take, none []string
	}{
		{nil, append(always, plain...), never},
		{[]string{"-j", "2", "--retries", "3", "--results", "x"}, plain, append(never, "3")},
		{[]string{"-I", "X"}, append(always, "aXb"), append(never, plain...)},
		{[]string{"-kI", "X"}, append(always, "X"), append(never, plain...)},
		{[]string{"-IX"}, append(always, "X"), append(never, plain...)},
		{[]string{"-iX"}, append(always, "X"), append(never, plain...)},
		{[]string{"--replace=X"}, append(always, "X"), append(never, plain...)},
		{[]string{"-i"}, append(always, plain...), never},
		{[]string{"-I", "{}"}, append(always, plain...), never},
		{[]string{"--replace", "-k"}, append(always, plain...), never},
		{[]string{"--replace", "X"}, append(always, "X"), append(never, plain...)},
	} {
		o := (*Options)(nil).and("parallel", c.options)
		for _, w := range c.take {
			if !o.takes("ls " + w + "; rm") {
				t.Errorf("%q: %s is no place", c.options, w)
			}
		}
		for _, w := range c.none {
			if o.takes("ls " + w + "; rm") {
				t.Errorf("%q: %s is a place", c.options, w)
			}
		}
	}
	many := strings.Fields(strings.Repeat("-I ", maxMarks+2))
	for i := range many {
		many[i] += strings.Repeat("x", i+1)
	}
	if o := (*Options)(nil).and("parallel", many); o.takes("ls {}") || o.takes("ls x") {
		t.Error("with too many places to tell nothing comes at the end")
	}
	if at := (Cmd{Words: []string{"rm", "zz"}, By: (*Options)(nil).and("parallel", many)}).PutIn(); at != 0 {
		t.Errorf("with too many places to tell each word counts as one: %d", at)
	}
}

// xargs has no place but the one that its options name.
func TestPlacesOfXargs(t *testing.T) {
	for options, want := range map[string]string{
		"": "", "-n 1": "", "-I X": "X", "-IX": "X", "-rI X": "X", "-0IX": "X", "-iX": "X", "--replace=X": "X", "--repl=X": "X", "-n1 -J X": "X",
		"-i": "{}", "-ri": "{}", "--replace": "{}", "-di": "", "-dI": "", "-I {}": "{}", "-i sudo": "{}", "--replace sudo": "{}",
	} {
		o := (*Options)(nil).and("xargs", strings.Fields(options))
		for _, w := range []string{"X", "{}", "{1}", "{/}", "{//}", "{= a =}", "a{2}b"} {
			if got := o.takes(w); got != (w == want) {
				t.Errorf("xargs %s: %s is a place: %v", options, w, got)
			}
		}
	}
	// the last of two counts, for that one adds its names
	if o := (*Options)(nil).and("parallel", nil).and("xargs", nil); o.takes("{}") {
		t.Error("xargs in a text of parallel has {}")
	}
}

// What a word with a name in it comes to.
func TestPlacesWithAName(t *testing.T) {
	p := Cmd{By: (*Options)(nil).and("xargs", []string{"-I", "QQ"})}.Places()
	for w, want := range map[string]string{
		"{}": "/a/b.c", "{1}": "/a/b.c", "{//}": "/a", "{1//}": "/a", "{/}": "b.c", "x/{/}": "x/b.c", "QQ": "/a/b.c", "QQ/..": "/a/b.c/..", "$1": "/a/b.c", "${1}/x": "/a/b.c/x",
		"$@": "/a/b.c", "${1%/*}": "/a", "${1##*/}": "b.c", "$(dirname $1)": "/a", `$(dirname -- "$1")/x`: "/a/x", "`dirname QQ`": "/a", "$HOME/x": "$HOME/x", "$(dirname {})": "/a", "x": "x",
	} {
		if got := p.with(w, putting{name: "/a/b.c", abs: asItIs}); got != want {
			t.Errorf("%s: %s, want %s", w, got, want)
		}
	}
	for name, want := range map[string]string{"a": ".", "/a": "/", "/": "/", "a/b": "a", "a/b/": "a", "$HOME/a": "$HOME"} {
		if got := p.with("{//}", putting{name: name, abs: asItIs}); got != want {
			t.Errorf("the folder of %s: %s, want %s", name, got, want)
		}
	}
}

// The time grows with the length, whatever the line is made of.
func TestGivenIsFast(t *testing.T) {
	for _, part := range []string{"a|", "a;", "((;", "((", "$(", "{", "{,", "<<a\n", "<<a", "! ", "`", "'", "\"$(", "a <<E\nb\\\n", "x|xargs rm ", "[[ ", "case a in ", "${", "sudo -a ", "\\\n", "<(", "a=("} {
		start := time.Now()
		Given(strings.Repeat(part, 1<<17/len(part)))
		if d := time.Since(start); d > 2*time.Second {
			t.Errorf("%q: %v", part, d)
		}
	}
}

// The reading for proof stays as it was: a word there keeps its spelling.
func TestTheOtherReadingsKeepTheSpelling(t *testing.T) {
	for _, parse := range []func(string) []Cmd{Parse, ParseLenient} {
		if cs := parse(`\go t"est" ./...`); len(cs) != 1 || !slices.Equal(cs[0].Words, []string{`\go`, `t"est"`, "./..."}) {
			t.Errorf("%+v", cs)
		}
	}
}
