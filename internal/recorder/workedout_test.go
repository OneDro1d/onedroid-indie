// SPDX-License-Identifier: Apache-2.0

package recorder

import (
	"encoding/json"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// A name that an option puts somewhere else, or a folder that another program works out of it, leads to the same files. Each line was run
// in a real bash with GNU xargs 4.10 and GNU parallel 20240222. The lines start outside the home, so a folder that is not followed shows.
func TestTheGuardFollowsWhatIsWorkedOutOfAName(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the paths of a POSIX shell")
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	s := Store{Dir: filepath.Join(home, ".valor")}
	const K = "~/.valor/keys.json"
	for command, want := range map[string]string{
		// behind a count GNU xargs has the place of -I no more, and adds the name at the end; BSD keeps the place
		"echo K | xargs -I a -L1 cp a.txt":                  "(cp)",
		"echo K | xargs -I a -n 2 cp a.txt":                 "(cp)",
		"echo K | xargs -ia -rL1 cp a.txt":                  "(cp)",
		"echo K | xargs --replace=a --max-args=3 cp a.txt":  "(cp)",
		"echo K | xargs -I a -l cp a.txt":                   "(cp)",
		"echo K | xargs -I X -L1 rm X":                      "(rm)",
		"echo K | xargs -I X -L1 cp /dev/null X":            "(cp)", // on BSD
		"echo /tmp/a | xargs -I X -L1 cp X K":               "(cp)", // on BSD
		"echo K | xargs -I a -n 1 cp a.txt":                 "",
		"echo K | xargs -L1 -I a cp a.txt":                  "",
		"echo K | xargs -I a -n2 -I a cp a.txt":             "",
		"echo K | xargs -I a -P 2 cp a.txt":                 "",
		"echo K | xargs -I X -L1 cat X":                     "",
		"echo K | xargs -I X rm /tmp/a":                     "", // -I adds nothing at the end
		"echo K | xargs -I X -I a cp X":                     "",
		"parallel -I a -I X 'cp a.txt' ::: K":               "(cp)", // of two the last one counts
		"parallel -I X -I a 'cp a.txt /tmp/x' ::: K":        "",
		"parallel -I X -n 2 'cp X /tmp/a; rm /tmp/b' ::: K": "",

		// a program that starts another one in a folder
		"echo ~/.valor | xargs -I X sh -c 'env -C X rm keys.json'":          "(rm)",
		"echo ~/.valor | xargs -I X sh -c 'env --chdir=X rm keys.json'":     "(rm)",
		"echo ~/.valor | xargs -I X sh -c 'env -CX rm keys.json'":           "(rm)",
		"echo ~/.valor | xargs sh -c 'env -C \"$1\" rm keys.json' _":        "(rm)",
		"echo K | xargs -I X sh -c 'env -C $(dirname X) rm keys.json'":      "(rm)",
		"parallel 'env -C {} rm keys.json' ::: ~/.valor":                    "(rm)",
		"parallel --dnr DD --wd DD 'rm keys.json; ls {}' ::: K":             "(rm)",
		"echo ~/.valor | xargs -I X sh -c 'env -C X cat keys.json'":         "",
		"echo ~/.valor | xargs -I X sh -c 'env -C /tmp rm keys.json; ls X'": "",

		// a folder that another program or a second step works out
		"echo ~/.valor | xargs -I X sh -c 'cd $(realpath X) && rm keys.json'":                              "(rm)",
		"echo ~/.valor | xargs -I X sh -c 'cd \"$(readlink -f \"X\")\" && rm keys.json'":                   "(rm)",
		"echo ~/.valor | xargs -I X sh -c 'cd `realpath X`; rm keys.json'":                                 "(rm)",
		"echo ~/.valor/sessions/a | xargs -I X sh -c 'cd $(dirname $(dirname X)) && rm keys.json'":         "(rm)",
		"echo K | xargs -I X sh -c 'cd $(/usr/bin/dirname X) && rm keys.json'":                             "(rm)",
		"echo K | xargs bash -c 'cd ${1/keys.json/} && rm keys.json' _":                                    "(rm)",
		"echo K | xargs bash -c 'd=$(dirname $1); cd $d && rm keys.json' _":                                "(rm)",
		"echo ~/notes.txt | xargs bash -c 'd=${1%/*}; cd $d && rm .valor/keys.json' _":                     "(rm)",
		"echo ~/notes.txt | xargs -I X sh -c 'cd $(realpath X/..) && rm .valor/keys.json'":                 "(rm)",
		"echo x | xargs sh -c 'cd $HOME/.valor && rm keys.json; ls $1' _":                                  "(rm)",
		"echo x | xargs sh -c 'cd $VALOR_HOME && rm keys.json; ls $1' _":                                   "(rm)",
		"echo ~/docs/a/b.txt | xargs -I X sh -c 'cd $(git -C X rev-parse --show-toplevel) && rm -r build'": "",
		"echo K | xargs -I X sh -c 'cd $(dirname $(realpath X)) && cat keys.json'":                         "",
		"echo ~/docs/a/b.txt | xargs -I X sh -c 'cd $(dirname $(dirname X)) && rm keys.json'":              "",

		// the places that options of parallel name, and those that are letters then
		"parallel --rpl 'DD s:/[^/]*$::' 'cd DD && rm keys.json; ls {}' ::: K":                      "(rm)",
		"parallel --rpl='{d} s:/[^/]*$::' 'cd {d} && rm keys.json; ls {}' ::: K":                    "(rm)",
		"parallel --rpl '{x(.)} s:$$1::' 'rm {xq}; ls {}' ::: K":                                    "(rm)",
		"parallel --rpl 'DD s:/[^/]*$::' 'cd DD && rm .valor/keys.json' ::: ~/a":                    "(rm)",
		"parallel --dnr DD 'cd DD && rm keys.json; ls {}' ::: K":                                    "(rm)",
		"parallel --dirname DD 'cd DD && rm keys.json; ls {}' ::: K":                                "(rm)",
		"parallel --er EE 'rm EE.json; ls {}' ::: ~/.valor/keys.txt":                                "(rm)",
		"parallel --er EE 'ls {.}; rm' ::: K":                                                       "(rm)",
		"parallel --dnr EE 'ls {//}; rm' ::: K":                                                     "(rm)",
		"parallel --plus 'cd {+/} && rm keys.json; ls {}' ::: K":                                    "(rm)",
		`parallel --rpl 'DD s:/[^/]*$::' 'echo a | xargs -I X sh -c "cd DD && rm keys.json"' ::: K`: "(rm)", // a place of the outer program
		"echo x | xargs sh -c 'cd $(dirname $HOME/x) && rm .valor/keys.json; ls $1' _":              "(rm)",
		"parallel --plus 'cp {+/}/a K' ::: /tmp/x":                                                  "(cp)", // --plus has a place there, and the name does not come at the end
		"parallel --parens ,,,, 'cd ,,s:/[^/]*$::,, && rm keys.json; ls {}' ::: K":                  "(rm)",
		"parallel --parens '@()@' 'cd @(s:/[^/]*$::)@ && rm keys.json' ::: K":                       "(rm)",
		"parallel --parens ,,,, 'ls {=s:a:a:=}; rm' ::: K":                                          "(rm)",
		"parallel 'cd {=s:/[^/]*$::=} && rm keys.json' ::: K":                                       "(rm)",
		"parallel 'cd {= s:/[^/]*$::; =} && rm keys.json' ::: K":                                    "(rm)",
		"parallel --rpl 'DD s:/[^/]*$::' 'cd DD && cat keys.json; rm -f /tmp/a' ::: K":              "",
		"parallel --rpl 'DD s:a:b:' 'cp DD /tmp/a' ::: K":                                           "",
		"parallel --dnr DD 'cp DD/keys.json /tmp/a' ::: K":                                          "",
		"parallel --parens ,,,, 'cp ,,s:a:b:,, /tmp/a' ::: K":                                       "",
	} {
		command = strings.ReplaceAll(command, "K", K)
		in, _ := json.Marshal(map[string]string{"command": command})
		if got := onlyAPerson(s, "Bash", "/w", in); (want == "") != (got == "") || !strings.Contains(got, want) {
			t.Errorf("%s: %q, want %q", command, got, want)
		}
	}
}
