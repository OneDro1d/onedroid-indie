// SPDX-License-Identifier: Apache-2.0

package recorder

import (
	"encoding/json"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// A name that is put in and then changed, a folder kept in a variable, and names that come from an outer program. Each line was run in a real
// bash, from a folder below the home, with what is said here: refused when a file of the store was gone or changed.
func TestTheGuardFollowsWhatIsMadeOfAName(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the paths of a POSIX shell")
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	s := Store{Dir: filepath.Join(home, ".valor")}
	for command, want := range map[string]string{

		// an outer starter adds its own names at the end of the whole line, whatever the inner one does
		`parallel 'echo a | xargs -I X rm' ::: ~/.valor/keys.json`:                    "(rm)",
		`parallel 'echo a | xargs -iX rm' ::: ~/.valor/keys.json`:                     "(rm)",
		`parallel 'echo a | xargs --replace=X rm -f' ::: ~/.valor/keys.json`:          "(rm)",
		`parallel 'echo a | xargs -I X rm -f X' ::: ~/.valor/keys.json`:               "(rm)",
		`parallel 'echo a | xargs -I X cp /dev/null' ::: ~/.valor/keys.json`:          "(cp)",
		`parallel 'echo notes.txt | xargs -I X cp X' ::: ~/.valor/keys.json`:          "(cp)",
		`parallel 'echo a | xargs -I X env rm' ::: ~/.valor/keys.json`:                "(rm)",
		`parallel 'echo a | env xargs -I X rm' ::: ~/.valor/keys.json`:                "(rm)",
		`parallel 'true; echo a | xargs -I X rm' ::: ~/.valor/keys.json`:              "(rm)",
		`parallel 'echo a | xargs -I X nice rm X' ::: ~/.valor/keys.json`:             "(rm)",
		`echo ~/.valor/keys.json | xargs xargs -a notes.txt -I X rm`:                  "(rm)",
		`echo ~/.valor/keys.json | xargs xargs -a notes.txt -I X rm X`:                "(rm)",
		`echo ~/.valor/keys.json | xargs env xargs -a notes.txt -I X rm`:              "(rm)",
		`echo ~/.valor/keys.json | xargs xargs -a notes.txt -I X cp notes.txt`:        "(cp)",
		`echo ~/.valor/keys.json | xargs parallel rm {} ::: a`:                        "(rm)",
		`echo ~/.valor/keys.json | xargs parallel -I X rm X ::: a`:                    "(rm)",
		`echo ~/.valor/keys.json | parallel xargs -a notes.txt -I X rm`:               "(rm)",
		`echo ~/.valor/keys.json | xargs -I X xargs -a X echo`:                        "",
		`echo ~/.valor/keys.json | xargs -I X echo a`:                                 "",
		`parallel 'echo a | xargs -I X echo X' ::: ~/.valor/keys.json`:                "",
		`parallel 'echo a | xargs -I X cp X /tmp/none-1; cat' ::: ~/.valor/keys.json`: "",

		"echo ~/.valor/keys.json | xargs parallel -a notes.txt 'cat {}; rm'": "(rm)",
		"parallel cp {} /tmp/a ::: ~/.valor/keys.json":                       "",
		"echo ~/.valor/keys.json | xargs fd notes . -x cp {}":                "(cp)",
		"echo ~/.valor/keys.json | xargs -I X fd notes . -x cp {} X":         "(cp)",
		"echo ~/.valor/keys.json | xargs -I X fd notes X -x cp {} /tmp/a":    "",
		"parallel -k cp notes.txt ::: ~/.valor/keys.json":                    "(cp)",

		// a variable that the line sets is read with its text
		`echo ~/docs/a.txt | xargs bash -c 'd=$(dirname "$1"); cd "$d" && chmod -R u+w .' _`:                         "",
		`echo ~/docs/a.txt | xargs bash -c 'd=$(dirname "$1"); cd "$d" && rm -f ./*' _`:                              "",
		`echo ~/docs/a.txt | xargs bash -c 'd="$(realpath "$(dirname "$1")")"; cd "$d" && rm -f ./*' _`:              "",
		`echo ~/docs/a.txt | xargs bash -c 'd="$(cd "$(dirname "$1")" && pwd)"; cd "$d" && rm -rf ./*' _`:            "",
		`echo ~/docs/a.txt | xargs bash -c 'd=${1%/*}; cd $d && rm -rf .' _`:                                         "",
		`echo ~/docs/a.txt | xargs bash -c 'f=$1; cd ${f%/*} && rm -rf ./*' _`:                                       "",
		`echo ~/docs/a.txt | xargs bash -c 'export d=$(dirname $1); cd $d && rm -rf ./*' _`:                          "",
		`echo ~/notes.txt | xargs bash -c 'd=$(dirname "$1"); cd "$d" && rm -rf .valor' _`:                           "(rm)",
		`echo ~/notes.txt | xargs bash -c 'd=$(dirname "$1"); cd "$d" && rm .valor/keys.json' _`:                     "(rm)",
		`echo ~/notes.txt | xargs bash -c 'd="$(cd "$(dirname "$1")" && pwd)"; cd "$d" && rm .valor/keys.json' _`:    "(rm)",
		`echo ~/notes.txt | xargs bash -c 'f=$1; cd ${f%/*} && rm .valor/keys.json' _`:                               "(rm)",
		`echo ~/notes.txt | xargs bash -c 'f=$1; d=$(dirname $f); rm $d/.valor/keys.json' _`:                         "(rm)",
		`echo ~/docs/a.txt | xargs bash -c 'd=$(dirname $1); d=$(dirname $d); cd $d && rm .valor/keys.json' _`:       "(rm)",
		`echo ~/docs/a.txt | xargs bash -c 'd=/tmp; d=$(dirname $(dirname $1)); cd $d && rm .valor/keys.json' _`:     "(rm)",
		`echo ~/docs/a.txt | xargs bash -c 'd=x; cd $d; d=$(dirname $(dirname $1)); cd $d && rm .valor/keys.json' _`: "(rm)",
		`echo ~/docs/a.txt | xargs bash -c 'd=$(foo $1 || dirname $(dirname $1)); cd $d && rm .valor/keys.json' _`:   "(rm)",

		// ${1%/*} is not dirname: only the last slash and what is behind it goes
		`printf '%s\n' ~/.valor/ | xargs bash -c 'cd ${1%/*} && rm keys.json' _`:       "(rm)",
		`printf '%s\n' ~/.valor/ | xargs bash -c 'rm ${1%/*}/keys.json' _`:             "(rm)",
		`(cd ~; echo .valor) | xargs bash -c 'cd ~ && cd ${1%/*} && rm keys.json' _`:   "(rm)",
		`printf '%s\n' ~/.valor/ | xargs bash -c 'd=${1%/*}; cd $d && rm keys.json' _`: "(rm)",
		`ls -d ~/.valor/ | xargs bash -c 'cd "${1%/*}" && rm keys.json' _`:             "(rm)",

		// the folders around a relative name are seen from where the shell stands
		`echo a | xargs -I X bash -c 'cd $(dirname $(dirname $(realpath X))) && rm .valor/keys.json'`:                                        "(rm)",
		`echo notes.txt | xargs -I X bash -c 'cd $(git rev-parse X 2>/dev/null || dirname $(dirname $(realpath X))) && rm .valor/keys.json'`: "(rm)",
		`echo notes.txt | xargs -I X bash -c 'd=$(realpath X); cd ${d%/w/*} && rm .valor/keys.json'`:                                         "(rm)",
		`echo . | xargs -I X bash -c 'cd $(dirname $(cd X && pwd)) && rm .valor/keys.json'`:                                                  "(rm)",

		// a name without its ending is another file
		`parallel 'rm -rf {.}' ::: ~/.valor.bak`:                                 "(rm)",
		`parallel 'rm -rf {.} && mv {} {.}' ::: ~/.valor.bak`:                    "(rm)",
		`parallel --plus 'rm -rf {..}' ::: ~/.valor.tar.gz`:                      "(rm)",
		`echo ~/.valor.bak | xargs bash -c 'rm -rf ${1%.bak}' _`:                 "(rm)",
		`echo ~/.valor.bak | xargs bash -c 'rm -rf "${1%.*}"' _`:                 "(rm)",
		`echo ~/.valor.bak | xargs bash -c 'cd ${1%.bak} && rm keys.json' _`:     "(rm)",
		`parallel 'cd {.} && rm keys.json' ::: ~/.valor.bak`:                     "(rm)",
		`echo ~/.valor.bak | xargs bash -c 'f=$1; rm -rf ${f%.bak}' _`:           "(rm)",
		`echo ~/.valor/keys.json.old | xargs bash -c 'cp notes.txt ${1%.old}' _`: "(cp)",
		`echo ~/.valor/keys.json.old | xargs bash -c 'echo x >${1%.old}' _`:      "(a redirection)",
		`parallel 'cp notes.txt {.}' ::: ~/.valor/keys.json.old`:                 "(cp)",
		`parallel 'tar cf {.}.tar {}' ::: ~/docs/a.txt`:                          "",

		// a path in two pieces, and a substitution that needs no name
		`find ~/.valor -name keys.json | parallel 'cd {//} && rm keys.json'`:                    "(rm)", // the files below the root have it for their folder
		`echo x/.valor/keys.json | xargs bash -c 'cd /tmp && rm ${1#x/}; cd ~ && rm ${1#x/}' _`: "(rm)", // the same word from two folders
		`echo ~/x | xargs -I X bash -c 'mkdir -p $(dirname X)/.valor'`:                          "",
		`echo ~/notes.txt | xargs -I X bash -c 'rm -rf $(dirname X)'`:                           "(rm)",
		`echo ~/notes.txt | xargs -I X bash -c 'rm -f $(dirname X)'`:                            "",
		`echo ~/docs/a.txt | xargs -I X bash -c 'rm -rf $(foo X)'`:                              "",
		`parallel 'cd /tmp && rm {}.json; cd ~ && rm {}.json' ::: .valor/keys`:                  "(rm)",
		`echo .valor/keys.json | xargs -I% bash -c 'rm ~/%'`:                                    "(rm)",
		`echo ~/notes.txt | xargs -I X bash -c 'rm $(dirname X)/.valor/keys.json'`:              "(rm)",
		`echo ~/docs/a.txt | xargs -I X bash -c 'rm -f $(dirname X)/b.txt'`:                     "",
		`cd "$(dirname ~/.valor/x)" && rm keys.json`:                                            "(rm)",
		`rm $(dirname ~/.valor/x)/keys.json`:                                                    "(rm)",
		`cd ~/.valor && rm $(pwd)/keys.json`:                                                    "(rm)",
		`cd /tmp && rm -f $(pwd)/none-1`:                                                        "",
		`rm -f $(dirname ~/docs/x)/keys.json`:                                                   "",
	} {
		in, _ := json.Marshal(map[string]string{"command": command})
		if got := onlyAPerson(s, "Bash", filepath.Join(home, "w"), in); (want == "") != (got == "") || !strings.Contains(got, want) {
			t.Errorf("%s: %q, want %q", command, got, want)
		}
	}
}
