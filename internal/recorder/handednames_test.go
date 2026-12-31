// SPDX-License-Identifier: Apache-2.0

package recorder

import (
	"encoding/json"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// Names that a line hands to a command as the command gets them: which one comes last, and what printf makes of them.
func TestTheGuardReadsHandedNamesAsTheyArrive(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the paths of a POSIX shell")
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	s := Store{Dir: filepath.Join(home, ".valor")}
	for command, want := range map[string]string{
		// mv takes every name but the last away, with everything in it
		`echo ~ copies | xargs mv`:                    "(mv)",
		`echo $HOME notes.txt copies | xargs mv`:      "(mv)",
		`echo notes.txt ~ copies | xargs mv -v`:       "(mv)",
		`printf '%s\n' ~ copies | xargs mv`:           "(mv)",
		`printf '%s %s\n' ~ copies | xargs mv`:        "(mv)",
		`echo ~ | { cat; echo copies; } | xargs mv`:   "(mv)",
		`echo copies | { echo ~; cat; } | xargs mv`:   "(mv)",
		`{ echo ~; echo copies; } | xargs mv`:         "(mv)",
		`echo notes.txt ~ | xargs mv`:                 "",
		`{ echo notes.txt; echo ~; } | xargs mv`:      "",
		`echo ~ | xargs mv`:                           "",
		`echo ~/w/notes.txt copies | xargs mv`:        "",
		`printf '%s/w/none-1 %s' ~ copies | xargs mv`: "",
		`echo ~ copies | sed 's,^,x,' | xargs mv`:     "",
		`echo ~ copies | xargs cp`:                    "",
		`echo ~ copies | xargs ls`:                    "",
		`echo ~ copies | xargs -I% mv %`:              "",
		`echo ~ copies | xargs -n1 mv`:                "",
		`echo notes.txt ~ | cat | xargs mv`:           "",

		// printf puts its words into its format
		`printf 'of=%s' ~/.valor/keys.json | xargs dd`:                    "(dd)",
		`printf 'of=%s\n' $HOME/.valor/keys.json | xargs dd if=notes.txt`: "(dd)",
		`printf 'if=%s of=%s\n' notes.txt ~/.valor/keys.json | xargs dd`:  "(dd)",
		`printf 'if=%s\nof=%s\n' notes.txt ~/.valor/keys.json | xargs dd`: "(dd)",
		`printf -- 'of=%s' ~/.valor/keys.json | xargs dd`:                 "(dd)",
		`printf 'of=%-9s' ~/.valor/keys.json | xargs dd`:                  "(dd)",
		`printf 'of=%s/keys.json' ~/.valor | xargs dd`:                    "(dd)",
		`printf '%s/.valor/keys.json' ~ | xargs rm`:                       "(rm)",
		`printf '%s/.valor/%s\n' ~ keys.json ~ prices.json | xargs rm`:    "(rm)",
		`printf -- '-t%s/.valor %s' ~ notes.txt | xargs cp`:               "(cp)",
		`printf 'if=%s of=%s\n' ~/.valor/keys.json copy | xargs dd`:       "",
		`printf -- '%s\n' -t$HOME/.valor notes.txt | xargs cp`:            "(cp)",
		`printf -- '%s\n' notes.txt ~/.valor/keys.json | xargs cp`:        "(cp)",
		`printf -- '%s\n' ~/.valor/keys.json copy | xargs cp`:             "",
		`printf 'if=%s' ~/.valor/keys.json | xargs dd of=copy`:            "",
		`printf 'of=%s' copy | xargs dd if=$HOME/.valor/keys.json`:        "",
		`printf '%s/w/%s\n' ~ none-1 ~ none-2 | xargs rm`:                 "",
		`printf '100%%\n' | xargs echo`:                                   "",
		`printf 'of=%s ' copy ~/.valor/keys.json | xargs dd`:              "(dd)",
		`printf '%5s/.valor/keys.json' ~ | xargs rm`:                      "(rm)",
		`printf 'a%%b %s/.valor/keys.json' ~ | xargs rm`:                  "(rm)",
		`echo -- -t$HOME/.valor notes.txt | xargs cp`:                     "",

		// a group that prints a name before the ones it is given
		`echo ~/.valor/keys.json | { echo notes.txt; cat; } | xargs cp`: "(cp)",
		`echo ~/.valor/keys.json | (echo notes.txt; cat) | xargs cp`:    "(cp)",
		`echo ~/.valor/keys.json | { cat list; cat; } | xargs cp`:       "(cp)",
		`echo ~/.valor/keys.json | cat list - | xargs cp`:               "(cp)",
		`echo ~/.valor/keys.json | { cat; echo copy; } | xargs cp`:      "",
		`echo ~/.valor/keys.json copy | cat | xargs cp`:                 "",
		`echo ~/.valor/keys.json | cat - list | xargs cp`:               "",
		`echo ~/.valor/keys.json | cat -s list - | xargs cp`:            "(cp)",
		`echo ~/.valor/keys.json copy | cat - | xargs cp`:               "",
		`echo ~/.valor/keys.json copy | tee log | xargs cp`:             "",
		`echo ~/.valor/keys.json copy | cat -s | xargs cp`:              "",
	} {
		in, _ := json.Marshal(map[string]string{"command": command})
		if got := onlyAPerson(s, "Bash", filepath.Join(home, "w"), in); (want == "") != (got == "") || !strings.Contains(got, want) {
			t.Errorf("%s: %q, want %q", command, got, want)
		}
	}
}
