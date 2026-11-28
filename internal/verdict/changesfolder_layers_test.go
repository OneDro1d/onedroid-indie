// SPDX-License-Identifier: Apache-2.0

package verdict

import (
	"strings"
	"testing"
)

// After 17 independent checks, each finding a new way bash can run code in its own shell, ChangesFolder became an
// allowlist of grammar: a call keeps its folder only when it is plain words, quoted text, simple redirections and
// `| || && ;`, and each command word is a program or a builtin that only prints.

// Calls agents run beside each other all the time keep their folder.
func TestChangesFolderKeepsPlainCalls(t *testing.T) {
	for _, c := range []string{"go test ./...", "go test ./... -count=1", "go test ./... 2>&1 | tail -20",
		"git commit -m 'fix: a thing'", "grep -E 'a[0-9]' f.txt", "go test ./... -run 'Test[A-Z]'", "printf '%s\\n' a b",
		"echo a && echo b", "echo a || echo b", "echo a; echo b", "echo a\necho b", "FOO=bar go test ./...",
		"git log --oneline -5", "awk '{print $1}' f", "go test ./...>out.txt", "go vet ./... 2> err.txt", "ls ~/x",
		"jq '.a[]' f.json", "curl -s -o /dev/null -w '%{http_code}' https://x", "echo random", "go version >&2",
		"go build ./... 2>/dev/null", "go test ./... &> log.txt", "go test ./... &>> log.txt", "sort < in.txt > out.txt",
		"/usr/bin/env go version", `echo "hello world"`, "git -C x status", "ls ./x", "echo a.b", "pwd", "true", "false",
		"type go", "which go", "printf 'a\\n'", "gh pr view 11 --json state", "npm run build -- --watch=false",
		"echo 'it''s'", "go test ./... 3>&-", "make -j4 test", "kubectl get pods -n x -o json | jq '.items[0]'",
		// an escape in double quotes, a `#` (bash reads a comment, a shell without comments plain words: both safe),
		// set with only error and trace options
		`curl -s -w "%{http_code}\n" https://x`, `rg -n "foo\(" src`, `echo "a \"b\" c"`, `echo "cost \$5"`,
		`echo "done" # all good`, "go test ./... # run the tests", "echo a#b", "set -e; go build ./...",
		"set -euo pipefail\ngo test ./...", "set -x && go vet ./...", "set +e", "set -o errexit -o nounset"} {
		if ChangesFolder(c) {
			t.Errorf("%q is seen as a call that may change folder", c)
		}
	}
}

// Anything outside the grammar may change folder.
func TestChangesFolderFailsClosedOutsideThePlainGrammar(t *testing.T) {
	for _, c := range []string{
		// expansions, globs, braces, comments, subshells, process substitution, history, background
		"echo $HOME", "echo \"$HOME\"", "echo `pwd`", "echo \\x", "ls *.go", "ls ?.go", "ls [ab].go", "echo {a,b}",
		"(echo a)", "diff <(sort a) <(sort b)", "echo !x", "sleep 1 &", "echo a\\\n; cd x",
		// heredocs and the other redirections outside the grammar
		"cat <<EOF\nx\nEOF", "cat <<<x", "cat <> f", "cat <&3", "echo a >| f", "cat \\<<<EOF\n'\nEOF\n. ./s # '",
		// quotes: unclosed, a `$` `\` backtick or `!` in double quotes, a quoted command word or assignment
		"echo 'a", "echo \"a", `echo "a$b"`, "echo \"a`b`\"", `"go" test`, `g"o" test`,
		"X='a' go test", `X="a" go test`,
		// only assignments or redirections: they run in the shell itself
		"FOO=bar", "RANDOM=x", ">f", "< f", "2>&1",
		// control characters and non-ASCII bytes
		"echo a\rb", "echo \x01", "echo \x7f", "echo caf\xc3\xa9", "echo a\u00a0b",
		// a job spec, printf -v, a redirection with no target, an operator in a bad place
		"%1", "printf -v x %s a", "printf -vx %s a", "print -v x a", "echo a >", "echo a &&", "echo a | ", "echo a >&",
		// a comment is read as words, so what bash would hide is checked too; set with any other option
		"echo a # ; cd x", "echo a #; . ./s", "echo a # $HOME", "echo a # it's", "set -o vi", "set -T", "set -- a b",
		"set x", "set -o history", `echo "a\\$(cd x)"`, `echo "a\\"; cd x`, "echo a # 'x\ncd y\n'",
		"echo a # \"x\ncd y\n\"", "echo a # \\\ncd y",
		// the 17th check (48fa46d)
		"read -r v < data\n[[ -n x && v -eq 1 ]]", "read -r v < data; compgen -W '$[v]'", "[[ ( v -eq 1 ) ]]",
		// the 18th check (455571d): bash reads `>&2x` as `>& 2x`, so the word after it is the command word
		">&2x cd sub", ">&2@ cd sub", ">&12x cd sub", ">&2% cd sub", ">&2~ cd sub", ">&-x cd sub", "A=1 >&2x cd sub",
		"echo a; >&2x cd sub", ">&2x cd sub; echo a", "2>&1x cd sub", ">&2x eval 'cd sub'", ">&2- cd sub",
	} {
		if !ChangesFolder(c) {
			t.Errorf("%q is not seen as a call that may change folder", c)
		}
	}
}

// Every builtin and reserved word of bash and zsh, as a command word, may change folder, except those that only print.
func TestChangesFolderFailsClosedOnEveryShellName(t *testing.T) {
	if len(shellNames) < 120 {
		t.Fatalf("shellNames holds %d names; the bash 5.3 and zsh lists are longer", len(shellNames))
	}
	for name := range shellNames {
		c := name + " x"
		if safeShellNames[name] {
			if ChangesFolder(c) {
				t.Errorf("%q (a builtin that only prints) is seen as a call that may change folder", c)
			}
			continue
		}
		if strings.IndexFunc(name, func(r rune) bool { return !strings.ContainsRune(plainWordChars, r) }) >= 0 {
			continue // not a plain word: the grammar fails it already ([, {, !, [[, ...)
		}
		for _, form := range []string{c, "echo a; " + c, "echo a && " + c, "FOO=1 " + c, ">f " + c, "echo a | " + c} {
			if !ChangesFolder(form) {
				t.Errorf("%q is not seen as a call that may change folder", form)
			}
		}
	}
	for _, name := range []string{"cd", ".", "source", "eval", "exec", "builtin", "command", "let", "declare", "read",
		"test", "compgen", "mapfile", "trap", "alias", "pushd", "popd", "chdir", "r", "fc", "set", "shopt", "enable"} {
		if !shellNames[name] {
			t.Errorf("shellNames is missing %q", name)
		}
	}
}
