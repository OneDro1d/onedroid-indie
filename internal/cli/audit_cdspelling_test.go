// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/OneDro1d/onedroid-indie/internal/verdict"
)

// The 11th independent check (20 Nov, head 562d54a) and what it found, each as a test.

// bash runs `cd` spelled many ways: quoted, escaped, through a variable, glued to an expansion. Each must be read as a
// call that may change folder, or a call beside it in one message is 🟢 in a folder it did not run in.
func TestChangesFolderSeesEverySpellingOfCd(t *testing.T) {
	for _, c := range []string{
		`\cd sub`, `"cd" sub`, `'cd' sub`, `c""d sub`, `c\d sub`, `x=cd; $x sub`, `cd$IFS sub`, `cd${IFS}sub`,
		`{cd,} sub`, "`printf c`d sub", `$(printf c)d sub`, `c$()d sub`, `command $x sub`, `if true; then $x sub; fi`,
		`"$(printf cd)" sub`, "c\\\nd sub", `FOO=1 $x sub`, `time -p $x sub`, `c?d sub`, `ec[h]o a; cd sub`,
	} {
		if !verdict.ChangesFolder(c) {
			t.Errorf("%q is not seen as a call that may change folder", c)
		}
	}
	// the 12th check (3cc6801): a redirect or a spaced assignment before a run-time word, `function`, cd glued to a
	// redirect, an alias defined in the call, a command inside trap's argument
	for _, c := range []string{
		`y=cd; >x $y sub`, `y=cd; 2>&1 $y sub`, `y=cd; 2>/dev/null $y sub`, `y=cd; 3>&1 $y sub`, `y=cd; <<<x $y sub`,
		`y=cd; </dev/null $y sub`, `y=cd; x="a b" $y sub`, `y=cd; x='a b' $y sub`, `y=cd; x=a\ b $y sub`,
		`y=cd; function f { $y sub; }; f`, "y=cd; function f { $y sub; }\nf", `cd>/dev/null sub`, `cd</dev/null sub`,
		`pushd>/dev/null sub`, `cd<<<sub`, `cd>/dev/null`, "shopt -s expand_aliases\nalias z='cd sub'\nz",
		"shopt -s expand_aliases\nalias z=cd\nz sub", `x=cd; trap "$x sub" DEBUG; true`,
		`. x.sh`, `'.' x.sh`, `>x . x.sh`, `2>&1 . x.sh`, `x="a b" . x.sh`, `{ . x.sh; }`, `if true; then . x.sh; fi`,
		`{c,}d sub`, `c{,}d sub`, `c[d] sub`,
		// the 13th check (041dbb8): a quote left open by a heredoc body, `>|`, a quoted `>` before a real `&`, `!#`
		"cat <<EOF >/dev/null\nit's\nEOF\n. ./mv.sh", "cat <<EOF >/dev/null\nsay \"hi\nEOF\n. ./mv.sh",
		"cat <<'EOF' | wc -l\ncan't\nEOF\n. ./mv.sh", "cat <<'EOF' >/dev/null\ndon't\nEOF\nx=c; ${x}d sub",
		"cat <<-EOF\n\tit's\n\tEOF\n. ./mv.sh", `>| /dev/null . ./mv.sh`, `>|/dev/null . ./mv.sh`,
		`echo ">"& . ./mv.sh`, `echo \>& . ./mv.sh`, `echo '<'& . ./mv.sh`, `echo !#x; . ./mv.sh`,
		`x=a!# ; . ./mv.sh`, `echo !# ; . ./mv.sh`, `! . ./mv.sh`,
		// and the two paths no test held: a `$` inside double quotes, a redirect with its target as the next word
		`y=c; "${y}d" sub`, `> x . x.sh`, `2> x . x.sh`,
		// the 14th check (030b107): `.` with a redirect glued to it, in every place a command word can stand;
		// mapfile/readarray -C (a callback run in this shell); an extglob pattern that expands to a command word
		`.>/dev/null ./mv.sh`, `.</dev/null ./mv.sh`, `.&>/dev/null ./mv.sh`, `.>|/dev/null ./mv.sh`,
		`.>&2 ./mv.sh 2>/dev/null`, `.<<<x ./mv.sh`, `A=1 .>/dev/null ./mv.sh`, `>/dev/null .>/dev/null ./mv.sh`,
		`>"/dev/null" .>/dev/null ./mv.sh`, `command .>/dev/null ./mv.sh`, `time .>/dev/null ./mv.sh`,
		`! .>/dev/null ./mv.sh`, `{ .>/dev/null ./mv.sh; }`, `if .>/dev/null ./mv.sh; then :; fi`,
		`case x in x) .>/dev/null ./mv.sh;; esac`, `f() { .>/dev/null ./mv.sh; }; f`,
		`while .>/dev/null ./mv.sh; do break; done`, `until .>/dev/null ./mv.sh; do break; done`,
		`for i in 1; do .>/dev/null ./mv.sh; done`, `(( 1 )) && .>/dev/null ./mv.sh`, `{ :; } && .>/dev/null ./mv.sh`,
		"echo a # x\n.>/dev/null ./mv.sh", "echo a \\\n; .>/dev/null ./mv.sh", `coproc X { :; }; .>/dev/null ./mv.sh`,
		"printf 'x' > s2\n.>/dev/null ./s2", `.2>/dev/null>/dev/null ./mv.sh; . ./mv.sh`,
		`mapfile -C '. ./mv.sh' -c 1 -t a <<< x`, `readarray -C '. ./mv.sh' -c 1 -t a <<< x`,
		"shopt -s extglob\n@(c)d sub", "shopt -s extglob\n+(c)d sub", `@(e)val x`, `!(x)`, `+(x)y`,
		// the 15th check (87a9eb6): a carriage return before `#` (bash reads it as a word character, so no comment
		// starts); fc replaying a history line; an alias set through BASH_ALIASES (Claude Code's shell has
		// expand_aliases on); trap on its own; any other control character fails closed too
		"echo a \r#;. ./mv.sh", "echo a\r# ;. ./mv.sh", ": \r#;. ./mv.sh", "\r#;. ./mv.sh", "echo\r#;. ./mv.sh",
		"false \r#||. ./mv.sh", "echo a \r#;{ . ./mv.sh; }", "echo a \r#;>/dev/null . ./mv.sh", "echo a \v#;. ./mv.sh",
		"echo a \f#;. ./mv.sh", "echo a \x00#;. ./mv.sh",
		`history -s 'xd sub'; fc -s x=c`, "history -s 'xd sub'\nfc -s x=c", `fc -s x=c`,
		`printf -v 'BASH_ALIASES[x]' '\x63d sub'` + "\nx", `read 'BASH_ALIASES[x]' < f` + "\nx",
		`trap 'true' EXIT`,
		// the 16th check (bd85ec9): bash 5.3 runs `${ cmd; }` and `${| cmd; }` in this shell, and bash reads text as
		// code again wherever it evaluates arithmetic or an array subscript, so a funsub inside single quotes, or in a
		// variable's value read from a file or built by printf, runs there. Fail closed on `${`, on every arithmetic
		// context (`((`, let, declare/typeset/local, `[[ … -eq … ]]`, RANDOM/SRANDOM/OPTIND/HISTCMD), on a
		// subscript in a word given to a builtin that takes a variable name, and on PS4
		`let 'a[${ . ./mv.sh; }]'`, `x='a[${ . ./mv.sh; }]'; (( x ))`, `(( 'a[${ . ./mv.sh; }]' ))`,
		`printf -v 'a[${ . ./mv.sh; }]' x`, `test -v 'a[${ . ./mv.sh; }]'`, `[[ -v 'a[${ . ./mv.sh; }]' ]]`,
		`let 'a[${| . ./mv.sh; }]'`, `compgen -W '${ . ./mv.sh; }' x`, `PS4='${ . ./mv.sh; }'; set -x; true`,
		`let 'a[${ x=c; y=d; ${x}${y} ..; }]'`,
		`printf -v x 'a[\x24{ . ./mv.sh; }]'; (( x ))`, "printf 'a[\\x24{ . ./mv.sh; }]' > f\nread -r x < f; (( x ))",
		`read -r x < f; let x`, `read -r x < f; [[ x -eq 0 ]]`, `read -r x < f; [[ x -lt 1 ]]`,
		`read -r x < f; declare -i y=x`, `read -r x < f; for (( x; 0; )); do :; done`, `read -r PS4 < p; set -x; true`,
		`read -r x < f; read 'b[x]' <<< 1`, `read -r x < f; printf -v 'b[x]' 1`, `read -r x < f; [ -v 'q[x]' ]`,
		`read -r x < f; test -v 'q[x]'`, `read -r x < f; [[ -v 'q[x]' ]]`, `read -r RANDOM < f`, `RANDOM=x`,
		`read -r SRANDOM < f`, `read -r OPTIND < f`, `OPTIND=x`, `read -r HISTCMD < f`, `typeset -n r; read -r r < f; r=1`,
		`local -n r`,
	} {
		if !verdict.ChangesFolder(c) {
			t.Errorf("%q is not seen as a call that may change folder", c)
		}
	}
	// ordinary calls still keep their folder (since the 17th check, `[ … ]`, `[[ … ]]` and `{ …; }` do not: they run
	// in the shell itself, and a sibling call beside them gets an honest 🟠)
	for _, c := range []string{
		"go test ./...", "echo a.b", "ls ./x", "git -C x status", `grep "a b" f.txt`,
		`FOO=1 go test ./...`, `echo "x" > y`, `git log --format=%H`, `echo "hi!"`, `git add .`, `grep -rn foo .`,
		`find . -name '*.go'`, `ls -la . ..`, `cp x .`, `du -sh .`, `tar czf x.tgz .`, `jq . f.json`,
		`awk '{print $1}' f`, `sed -n '1,20p' f`, `find . -type f -delete`, `go vet ./internal/...`,
		`git diff --stat HEAD~1`, `npm run build`, `gh pr view 11 --json state`, `jq '.a' f.json`,
	} {
		if verdict.ChangesFolder(c) {
			t.Errorf("%q is seen as a call that may change folder", c)
		}
	}
}

// One spelling end to end: `"cd" sub` beside `echo a` in one message gives `echo a` no folder.
func TestQuotedCdBesideACallProvesNoFolder(t *testing.T) {
	dir, tp := auditSession(t, []auditCall{
		{id: "toolu_c", cmd: `"cd" sub`, out: ""},
		{id: "toolu_e", cmd: "echo a", out: "a\n"},
	})
	sub := filepath.Join(dir, "sub")
	os.MkdirAll(sub, 0o700)
	editCallLines(t, tp, []string{"toolu_c", "toolu_e"}, func(id string, l map[string]any) {
		l["cwd"] = sub
		l["message"].(map[string]any)["id"] = "msg_same"
	})
	chdirTest(t, sub)
	var o, e bytes.Buffer
	if code := run([]string{"claims", "hash", "echo a"}, nil, &o, &e); code == 0 {
		t.Errorf("claims hash for a call beside a quoted cd in one message: %q", o.String())
	}
	a := stopWith(t, sub, tp, block(`{"id":"C-001","text":"a","kind":"process","evidence":[{"command":"echo a","output_sha256":"`+sha("a\n")+`"}]}`))
	if strings.Contains(a["systemMessage"], "🟢 C-001") {
		t.Errorf("a call beside a quoted cd in one message is 🟢: %v", a)
	}
}

// The cd need not be the message's first call: [echo, cd] and [echo, cd, echo] prove no folder either.
func TestCdLaterInTheMessageProvesNoFolder(t *testing.T) {
	for _, calls := range [][]auditCall{
		{{id: "toolu_e", cmd: "echo a", out: "a\n"}, {id: "toolu_c", cmd: "cd sub", out: ""}},
		{{id: "toolu_b", cmd: "echo b", out: "b\n"}, {id: "toolu_c", cmd: "cd sub", out: ""}, {id: "toolu_e", cmd: "echo a", out: "a\n"}},
	} {
		dir, tp := auditSession(t, calls)
		sub := filepath.Join(dir, "sub")
		os.MkdirAll(sub, 0o700)
		var ids []string
		for _, c := range calls {
			ids = append(ids, c.id)
		}
		editCallLines(t, tp, ids, func(id string, l map[string]any) {
			l["cwd"] = sub
			l["message"].(map[string]any)["id"] = "msg_same"
		})
		a := stopWith(t, sub, tp, block(`{"id":"C-001","text":"a","kind":"process","evidence":[{"command":"echo a","output_sha256":"`+sha("a\n")+`"}]}`))
		if strings.Contains(a["systemMessage"], "🟢 C-001") {
			t.Errorf("%d calls, cd not first: a call beside it is 🟢: %v", len(calls), a)
		}
	}
}
