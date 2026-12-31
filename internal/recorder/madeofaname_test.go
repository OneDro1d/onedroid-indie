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

		// a variable with more texts than are kept
		`echo ~/.valor/keys.json | xargs bash -c 'case x in a) d=/a;; b) d=/b;; c) d=/c;; e) d=/e;; f) d=/f;; *) d=$(dirname "$1");; esac; cd "$d" && rm keys.json' _`:                 "(rm)",
		`echo ~/.valor/keys.json | xargs bash -c 'case x in x) d=$(dirname "$1");; a) d=/a;; b) d=/b;; c) d=/c;; e) d=/e;; esac; cd "$d" && rm keys.json' _`:                           "(rm)",
		`echo ~/.valor/keys.json | xargs bash -c 'if true; then d=$(dirname "$1"); elif a; then d=/a; elif b; then d=/b; elif c; then d=/c; else d=/e; fi; cd "$d" && rm keys.json' _`: "(rm)",
		`echo ~/.valor/keys.json | xargs bash -c 'd=$(dirname "$1"); false && d=/a; false && d=/b; false && d=/c; false && d=/e; cd "$d" && rm keys.json' _`:                           "(rm)",
		`echo ~/.valor/keys.json | xargs bash -c 'a=$(dirname "$1"); false && a=/a; false && a=/b; b=.; false && b=x; false && b=y; cd "$a/$b" && rm keys.json' _`:                     "(rm)",

		// a variable that something else sets
		`echo ~/.valor/keys.json | xargs bash -c 'd=/tmp; printf -v d %s "$(dirname "$1")"; cd "$d" && rm keys.json' _`:                                "(rm)",
		`echo ~/.valor/keys.json | xargs bash -c 'd=/tmp; printf -vd %s "$(dirname "$1")"; cd "$d" && rm keys.json' _`:                                 "(rm)",
		`echo ~/.valor/keys.json | xargs bash -c 'd=/tmp; d[0]=$(dirname "$1"); cd "$d" && rm keys.json' _`:                                            "(rm)",
		`echo ~/.valor/keys.json | xargs bash -c 'd=/tmp; d=("$(dirname "$1")" x); cd "$d" && rm keys.json' _`:                                         "(rm)",
		`echo ~/.valor/keys.json | xargs bash -c 'd=/tmp; declare -n r=d; r=$(dirname "$1"); cd "$d" && rm keys.json' _`:                               "(rm)",
		`echo ~/.valor/keys.json | xargs bash -c 'declare -n r=d; d=/tmp; r=$(dirname "$1"); cd "$d" && rm keys.json' _`:                               "(rm)",
		`echo ~/.valor/keys.json | xargs bash -c 'd=/tmp; unset d; : "${d:=$(dirname "$1")}"; cd "$d" && rm keys.json' _`:                              "(rm)",
		`echo ~/.valor/keys.json | xargs bash -c 'd=; echo ${d:=$(dirname "$1")}; cd "$d" && rm keys.json' _`:                                          "(rm)",
		`echo ~/.valor/keys.json | xargs bash -c 'd=; x=(${d:=$(dirname "$1")}); cd "$d" && rm keys.json' _`:                                           "(rm)",
		`echo ~/.valor/keys.json | xargs bash -c 'd=/tmp; dirname "$1" >f; IFS= read -r -t 5 -n 200 -u 0 -d X -e d <f; cd "${d%?}" && rm keys.json' _`: "(rm)",
		`echo ~/.valor/keys.json | xargs bash -c 'd=/tmp; dirname "$1" >f; IFS= read -r -t 5 -u 0 -n 200 -p a d <f; cd "$d" && rm keys.json' _`:        "(rm)",
		`echo ~/.valor/keys.json | xargs bash -c 'dirname "$1" >f; read -r d <f || d=/tmp; cd "$d" && rm keys.json' _`:                                 "(rm)",
		`echo ~/.valor/keys.json | xargs bash -c 'd=/tmp; dirname "$1" >f; mapfile -t d <f; cd "$d" && rm keys.json' _`:                                "(rm)",
		`echo ~/.valor/keys.json | xargs bash -c 'd=/tmp; dirname "$1" >f; read -ad <f; cd "$d" && rm keys.json' _`:                                    "(rm)",
		`echo ~/.valor/keys.json | xargs bash -c 'REPLY=/tmp; dirname "$1" >f; read <f; cd "$REPLY" && rm keys.json' _`:                                "(rm)",
		`echo ~/.valor/keys.json | xargs bash -c 'n=d; d=/tmp; declare "$n=$(dirname "$1")"; cd "$d" && rm keys.json' _`:                               "(rm)",
		`echo ~/.valor/keys.json | xargs bash -c 'n=d; d=/tmp; printf -v "$n" %s "$(dirname "$1")"; cd "$d" && rm keys.json' _`:                        "(rm)",
		`echo ~/.valor/keys.json | xargs bash -c 'n=d; d=/tmp; eval "$n=\$(dirname \"\$1\")"; cd "$d" && rm keys.json' _`:                              "(rm)",
		`echo ~/.valor/keys.json | xargs bash -c 'to() { printf -v "$1" %s "$2"; }; d=/tmp; to d "$(dirname "$1")"; cd "$d" && rm keys.json' _`:        "(rm)",
		`echo ~/.valor/keys.json | xargs bash -c 'd=/tmp; d=$(dirname "$1") bash -c "cd \"\$d\" && rm keys.json"' _`:                                   "(rm)",
		`echo ~/.valor/keys.json | xargs bash -c 'd=$(dirname "$1") bash -c "false && d=/tmp; cd \"\$d\" && rm keys.json"' _`:                          "(rm)",
		`echo ~/.valor/keys.json | xargs bash -c 'd=/tmp; export d; env d="$(dirname "$1")" bash -c "cd \"\$d\" && rm keys.json"' _`:                   "(rm)",
		`echo ~/.valor/keys.json | xargs bash -c 'd=/tmp; echo "d=$(dirname "$1")" >f; source ./f; cd "$d" && rm keys.json' _`:                         "(rm)",
		`echo ~/.valor/keys.json | xargs bash -c 'd=/tmp; echo "d=$(dirname "$1")" >f; . ./f; cd "$d" && rm keys.json' _`:                              "(rm)",
		`echo ~/.valor/keys.json | xargs bash -c 'd=/tmp; eval "$(printf "d=%s" "$(dirname "$1")")"; cd "$d" && rm keys.json' _`:                       "(rm)",
		`echo ~/.valor/keys.json | xargs bash -c 'd=/tmp; x="d=$(dirname "$1")"; eval "$x"; cd "$d" && rm keys.json' _`:                                "(rm)",

		// a variable that is set further back in the line than it is used
		`echo ~/.valor/keys.json | xargs bash -c 'd=/tmp; for i in 1 2; do cd "$d" && rm -f keys.json; d=$(dirname "$1"); done' _`:                                 "(rm)",
		`echo ~/.valor/keys.json | xargs bash -c 'd=/tmp; f() { cd "$d" && rm keys.json; }; d=$(dirname "$1"); f' _`:                                               "(rm)",
		`echo ~/.valor/keys.json | xargs bash -c 'd=/tmp; trap "cd \"\$d\" && rm keys.json" EXIT; d=$(dirname "$1")' _`:                                            "(rm)",
		`echo ~/.valor/sessions/a/b/c/x | xargs bash -c 'd=$1; while [ ! -e "$d/keys.json" ]; do d=$(dirname "$d"); done; cd "$d" && rm keys.json' _`:              "(rm)",
		`echo ~/.valor/sessions/a/b/c/x | xargs bash -c 'd=$1; until [ -e "$d/keys.json" ]; do e=$(dirname "$d"); d=$e; done; cd "$d" && rm keys.json' _`:          "(rm)",
		`echo ~/.valor/keys.json | xargs bash -c 'a=/tmp; b=/tmp; c=/tmp; for i in 1 2 3 4; do cd "$a" && rm -f keys.json; a=$b; b=$c; c=$(dirname "$1"); done' _`: "(rm)",

		// a variable whose text is known
		`echo ~/docs/a.txt | xargs bash -c 'local d; d=$(dirname "$1"); export d; cd "$d" && rm -f ./*' _`:     "",
		`echo ~/docs/a.txt | xargs bash -c 'for i in 1 2; do d=$(dirname "$1"); cd "$d" && rm -f ./*; done' _`: "",
		`echo ~/docs/a.txt | xargs bash -c 'd=$(dirname "$1"); [ -d "$d" ] && cd "$d" && rm -f ./*' _`:         "",

		// one command that gets two names or more: each but the first may be what it writes to
		`parallel cp ::: notes.txt ::: ~/.valor/keys.json`:                     "(cp)",
		`parallel cp -f ::: notes.txt ::: ~/.valor/keys.json`:                  "(cp)",
		`parallel cp -- ::: notes.txt ::: ~/.valor/keys.json`:                  "(cp)",
		`parallel cp {} ::: notes.txt ::: ~/.valor/keys.json`:                  "(cp)",
		`parallel 'cp {}' ::: notes.txt ::: ~/.valor/keys.json`:                "(cp)",
		`parallel 'cp' ::: notes.txt ::: ~/.valor/keys.json`:                   "(cp)",
		`parallel -I X cp X ::: notes.txt ::: ~/.valor/keys.json`:              "(cp)",
		`parallel -n 2 cp ::: notes.txt ~/.valor/keys.json`:                    "(cp)",
		`parallel -n2 cp ::: notes.txt ~/.valor/keys.json`:                     "(cp)",
		`parallel -N 2 cp ::: notes.txt ~/.valor/keys.json`:                    "(cp)",
		`parallel -N2 cp {} ::: notes.txt ~/.valor/keys.json`:                  "(cp)",
		`parallel --max-args 2 cp ::: notes.txt ~/.valor/keys.json`:            "(cp)",
		`parallel --max-args=2 cp ::: notes.txt ~/.valor/keys.json`:            "(cp)",
		`parallel -X cp ::: notes.txt ~/.valor/keys.json`:                      "(cp)",
		`parallel -j1 -m cp ::: notes.txt ~/.valor/keys.json`:                  "(cp)",
		`parallel -j1 -kX cp ::: notes.txt ~/.valor/keys.json`:                 "(cp)",
		`parallel -q cp ::: notes.txt ::: ~/.valor/keys.json`:                  "(cp)",
		`parallel -q -n2 cp ::: notes.txt ~/.valor/keys.json`:                  "(cp)",
		`parallel -n2 cp ::: notes.txt ~/.valor/keys.json notes.txt x`:         "(cp)",
		`parallel cp ::: notes.txt :::+ ~/.valor/keys.json`:                    "(cp)",
		`parallel --link cp ::: notes.txt ::: ~/.valor/keys.json`:              "(cp)",
		`parallel --xapply cp ::: notes.txt ::: ~/.valor/keys.json`:            "(cp)",
		`echo notes.txt >l; parallel cp :::: l ::: ~/.valor/keys.json`:         "(cp)",
		`echo notes.txt >l; parallel -a l cp ::: ~/.valor/keys.json`:           "(cp)",
		`echo notes.txt | parallel cp :::: - ::: ~/.valor/keys.json`:           "(cp)",
		`parallel ln -sf ::: notes.txt ::: ~/.valor/keys.json`:                 "(ln)",
		`parallel ln -f ::: notes.txt ::: ~/.valor/keys.json`:                  "(ln)",
		`parallel install ::: notes.txt ::: ~/.valor/keys.json`:                "(install)",
		`parallel install -m 600 ::: notes.txt ::: ~/.valor/keys.json`:         "(install)",
		`parallel rsync --inplace ::: notes.txt ::: ~/.valor/keys.json`:        "(rsync)",
		`parallel sed -i ::: s/.*/x/ ::: ~/.valor/keys.json`:                   "(sed)",
		`parallel -n2 sed -i ::: s/.*/x/ ~/.valor/keys.json`:                   "(sed)",
		`parallel sed -i {} ::: s/.*/x/ ::: ~/.valor/keys.json`:                "(sed)",
		`parallel perl -pi -e ::: 's/.*/x/' ::: ~/.valor/keys.json`:            "(perl)",
		`parallel nice cp ::: notes.txt ::: ~/.valor/keys.json`:                "(cp)",
		`parallel env cp ::: notes.txt ::: ~/.valor/keys.json`:                 "(cp)",
		`parallel sh -c "'cp \"\$@\"'" _ ::: notes.txt ::: ~/.valor/keys.json`: "(cp)",
		`echo notes.txt ~/.valor/keys.json | xargs cp`:                         "(cp)",
		`echo notes.txt ~/.valor/keys.json | xargs -n2 cp`:                     "(cp)",
		`echo notes.txt ~/.valor/keys.json | xargs -n 2 cp -f`:                 "(cp)",
		`echo notes.txt ~/.valor/keys.json | xargs cp --`:                      "(cp)",
		`echo notes.txt ~/.valor/keys.json | xargs -L1 cp`:                     "(cp)",
		`echo notes.txt ~/.valor/keys.json | xargs ln -sf`:                     "(ln)",
		`echo notes.txt ~/.valor/keys.json | xargs install`:                    "(install)",
		`echo notes.txt ~/.valor/keys.json | xargs sh -c 'cp "$@"' _`:          "(cp)",
		`echo notes.txt ~/.valor/keys.json | xargs sh -c 'cp $*' _`:            "(cp)",
		`echo _ notes.txt ~/.valor/keys.json | xargs sh -c 'cp "$@"'`:          "(cp)",
		`echo notes.txt ~/.valor/keys.json | xargs sh -c 'exec cp "$@"' _`:     "(cp)",
		`printf '%s\n' notes.txt ~/.valor/keys.json | xargs cp`:                "(cp)",
		`printf '%s\n' notes.txt ~/.valor/keys.json | parallel -n 2 cp`:        "(cp)",
		`printf '%s\n' notes.txt ~/.valor/keys.json | parallel -X cp`:          "(cp)",
		`(echo notes.txt; echo ~/.valor/keys.json) | xargs cp`:                 "(cp)",
		`echo notes.txt >l; (cat l; echo ~/.valor/keys.json) | xargs cp`:       "(cp)",
		`(ls notes.txt; echo ~/.valor/keys.json) | xargs cp`:                   "(cp)",
		`echo notes.txt ~/.valor/keys.json | xargs xargs -n1 cp`:               "(cp)",
		`echo notes.txt ~/.valor/keys.json | xargs -n1 -n2 cp`:                 "(cp)",
		`echo notes.txt ~/.valor/keys.json | xargs -n1 -L1 cp`:                 "(cp)",
		`echo notes.txt ~/.valor/keys.json | xargs -n1 -rl cp`:                 "(cp)",
		`echo notes.txt ~/.valor/keys.json | xargs -n1 --max-lines=1 cp`:       "(cp)",
		`echo notes.txt ~/.valor/keys.json | xargs -n1 --max-a=2 cp`:           "(cp)",
		`echo notes.txt ~/.valor/keys.json | xargs -n1 --max-a 2 cp`:           "(cp)",
		`echo notes.txt ~/.valor/keys.json | xargs -En1 cp`:                    "(cp)",
		`echo notes.txt ~/.valor/keys.json | xargs -E -n1 cp`:                  "(cp)",
		`for f in notes.txt ~/.valor/keys.json; do echo $f; done | xargs cp`:   "(cp)",
		`printf '%s\n' ~/.valor/keys.json notes.txt | tac | xargs cp`:          "(cp)",
		`echo ~/.valor/keys.json | xargs echo notes.txt | xargs cp`:            "(cp)",
		`echo 's/.*/x/' ~/.valor/keys.json | xargs sed -i`:                     "(sed)",

		// what a list behind ::: says to a program
		`parallel dd ::: if=notes.txt ::: of=$HOME/.valor/keys.json`:         "(dd)",
		`parallel dd {} ::: if=notes.txt ::: of=$HOME/.valor/keys.json`:      "(dd)",
		`parallel dd {1} {2} ::: if=notes.txt ::: of=$HOME/.valor/keys.json`: "(dd)",
		`parallel -X dd ::: if=notes.txt of=$HOME/.valor/keys.json`:          "(dd)",
		`parallel find ::: ~/.valor ::: -delete`:                             "(find)",
		`parallel find {} ::: ~/.valor ::: -delete`:                          "(find)",
		`parallel -X find ::: ~/.valor -type f -delete`:                      "(find)",
		`parallel sed ::: -i ::: s/.*/x/ ::: ~/.valor/keys.json`:             "(sed)",
		`parallel ::: rm ::: ~/.valor/keys.json`:                             "(rm)",
		`parallel ::: ls rm ::: ~/.valor/keys.json`:                          "(rm)",
		`parallel ::: 'cp notes.txt' ::: ~/.valor/keys.json`:                 "(cp)",
		`parallel ::: rm ::: -f ::: ~/.valor/keys.json`:                      "(rm)",

		`echo if=notes.txt of=$HOME/.valor/keys.json | xargs dd`:                         "(dd)",
		`echo of=$HOME/.valor/keys.json | xargs -n1 dd if=notes.txt`:                     "(dd)",
		`echo if=notes.txt of=$HOME/.valor/keys.json | xargs sh -c 'cp "$@"; dd "$@"' _`: "(dd)",
		`echo if=a of=$HOME/.valor/keys.json | xargs sh -c 'dd $1 $2' _`:                 "(dd)",
		`parallel ::: ls dd ::: if=notes.txt ::: of=$HOME/.valor/keys.json`:              "(dd)",
		`echo if=$HOME/.valor/keys.json of=copy | xargs dd`:                              "",
		`echo $HOME/.valor/keys.json of=copy | xargs sh -c 'cp $1; dd $2' _`:             "",
		`echo of=$HOME/.valor/keys.json | xargs -n1 cat`:                                 "",

		// a copy to elsewhere has the file of the folder first
		`parallel cp ::: ~/.valor/keys.json ::: /tmp/none-1`:                   "",
		`parallel cp ::: ~/.valor/keys.json ~/.valor/b.json ::: ../copy`:       "",
		`parallel cp -f {} ::: ~/.valor/keys.json ::: copy`:                    "",
		`parallel -n2 cp ::: ~/.valor/keys.json copy`:                          "",
		`parallel cp {} copy ::: ~/.valor/keys.json`:                           "",
		`parallel -X cp ::: ~/.valor/keys.json copy`:                           "",
		`parallel ln -sf ::: ~/.valor/keys.json ::: copy`:                      "",
		`echo ~/.valor/keys.json copy | xargs cp`:                              "",
		`echo -n ~/.valor/keys.json copy | xargs -n2 cp`:                       "",
		`echo ~/.valor/keys.json copy | xargs -n2 cp -f`:                       "",
		`printf '%s\n' ~/.valor/keys.json copy | xargs cp`:                     "",
		`printf '%s\n' ~/.valor/keys.json copy | parallel -n 2 cp`:             "",
		`echo ~/.valor/keys.json copy | xargs sh -c 'cp "$@"' _`:               "",
		`(echo ~/.valor/keys.json; echo copy) | xargs cp`:                      "",
		`parallel dd ::: if=$HOME/.valor/keys.json ::: of=copy`:                "",
		`parallel cat ::: ~/.valor/keys.json ::: ~/.valor/b.json`:              "",
		`parallel grep x ::: ~/.valor/keys.json`:                               "",
		`parallel sed ::: s/.*/x/ ::: ~/.valor/keys.json`:                      "",
		`echo 's/.*/x/' ~/.valor/keys.json | xargs sed -n`:                     "",
		`printf '%s\n' /tmp/none-1 ~/.valor/keys.json | parallel ln -sf`:       "",
		`echo /tmp/none-1 ~/.valor/keys.json | xargs -n 1 ln -sf`:              "",
		`echo /tmp/none-1 ~/.valor/keys.json | xargs --max-args=1 ln -sf`:      "",
		`echo /tmp/none-1 ~/.valor/keys.json | xargs -L1 -rn1 ln -sf`:          "",
		`echo /tmp/none-1 ~/.valor/keys.json | xargs -n1 --max-procs=2 ln -sf`: "",
		`parallel 'ls {}; rm -f copy' ::: ~/.valor/keys.json`:                  "",
		`parallel ::: 'cat ~/.valor/keys.json' touch ::: copy`:                 "",
		`parallel ::: echo ::: rm ::: ~/.valor/keys.json`:                      "",
		`parallel find ::: ~/.valor ::: -type`:                                 "",
		`parallel ::: cat ::: ~/.valor/keys.json`:                              "",
		`find ~/.valor -name '*.jsonl' | xargs -n1 ln -sf`:                     "",
		`find ~/.valor -name '*.jsonl' | xargs cp -t .`:                        "",
		`ls ~/.valor/keys.json | xargs -I{} cp {} copy`:                        "",
	} {
		in, _ := json.Marshal(map[string]string{"command": command})
		if got := onlyAPerson(s, "Bash", filepath.Join(home, "w"), in); (want == "") != (got == "") || !strings.Contains(got, want) {
			t.Errorf("%s: %q, want %q", command, got, want)
		}
	}
}
