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

		// turned round on the way, or behind names of its own
		`{ echo copies; echo ~; } | tac | xargs mv`:                                      "(mv)",
		`printf '%s\n' copies ~ | sort -r | xargs mv`:                                    "(mv)",
		`printf '%s\n' copies ~ | shuf | xargs mv`:                                       "(mv)",
		`printf '%s\n' copies ~ | tail -r | xargs mv`:                                    "(mv)",
		`for f in copies ~; do echo $f; done | tac | xargs mv`:                           "(mv)",
		`printf '%s\n' copies ~ | tac | cat | xargs mv`:                                  "(mv)",
		`echo ~ copies | xargs mv notes.txt`:                                             "(mv)",
		`echo ~ copies | xargs mv -v notes.txt list`:                                     "(mv)",
		`echo ~ copies | tee log | xargs mv`:                                             "(mv)",
		"printf '%s\\t%s\\n' ~ copies | xargs mv":                                        "(mv)",
		"printf '%s\\0' ~ copies | xargs -0 mv":                                          "(mv)",
		`echo notes.txt copies | xargs mv; echo ~ x | xargs mv`:                          "(mv)",
		`echo ~ x | xargs mv; echo notes.txt copies | xargs mv`:                          "(mv)",
		`echo x | sed s,x,copies, | { echo notes.txt ~; cat; } | xargs mv`:               "(mv)",
		`echo x | sed s,x,copies, | { cat; echo notes.txt ~; } | tac | xargs mv`:         "(mv)",
		`echo x | sed s,x,copies, | xargs mv; echo notes.txt ~ | cat | xargs mv`:         "",
		`echo ~ copies | grep . | xargs mv`:                                              "(mv)",
		`printf '%s\n' ~ copies x | grep -v x | xargs mv`:                                "(mv)",
		`echo ~ | grep h | xargs mv -t copies`:                                           "(mv)",
		`echo ~ | grep -v tmp | xargs rm -rf`:                                            "(rm)",
		`echo ~ | grep -o h | xargs rm -rf`:                                              "",
		`echo ~ | grep -c h | xargs rm -rf`:                                              "",
		`echo ~ | grep -l h list | xargs rm -rf`:                                         "",
		`echo notes.txt ~ | grep . | xargs mv`:                                           "",
		`find ~ -name '*.log' | grep w/ | xargs rm -rf`:                                  "",
		`printf '%s/w/none\n' ~ | xargs rm -rf`:                                          "",
		`printf '%s/w/..\n' ~ | xargs rm -rf`:                                            "(rm)",
		`printf '%s\n' ~ | xargs rm -rf`:                                                 "(rm)",
		`find ~ -maxdepth 0 | xargs mv -t copies`:                                        "(mv)",
		`find ~ -maxdepth 0 | xargs rm -rf`:                                              "(rm)",
		`find -H $HOME -maxdepth 0 -type d -print0 | xargs -0 rm -rf`:                    "(rm)",
		`find ~ -maxdepth 0 | { cat; echo copies; } | xargs mv`:                          "(mv)",
		`find ~ -maxdepth 0 | grep . | xargs rm -rf`:                                     "(rm)",
		`find ~ -maxdepth 0 | sed 's,$,/w/none,' | xargs rm -rf`:                         "",
		`find ~ -maxdepth 1 -name '*.log' | xargs rm -rf`:                                "",
		`find ~ -maxdepth 1 -mindepth 1 -name 'x*' | xargs rm -rf`:                       "",
		`find ~ -maxdepth 0 -type f | xargs rm -rf`:                                      "",
		`find ~/w -maxdepth 0 | xargs rm -rf`:                                            "",
		`find ~ -maxdepth 0 | xargs ls`:                                                  "",
		`echo copies | { echo ~; tee log; } | xargs mv`:                                  "(mv)",
		`echo ~ copies | tail -n 1 | xargs mv`:                                           "(mv)",
		`printf '%s\n' copies ~ | tail -n 2 | xargs mv`:                                  "",
		`{ echo notes.txt; echo ~; } | sort | sed 's,^,x,' | cat | xargs mv`:             "",
		`printf '%s\n' x y | tac | sed 's,x,y,' | { cat; echo notes.txt ~; } | xargs mv`: "",
		`echo notes.txt ~ | tac | xargs mv`:                                              "",
		`echo notes.txt ~ | sort | xargs mv`:                                             "",
		`echo notes.txt ~ | tee log | xargs mv`:                                          "",
		`echo notes.txt ~ | xargs mv list`:                                               "",
		`echo ~ | xargs mv notes.txt`:                                                    "",
		`echo ~ | xargs mv -t copies; echo a ~ | xargs mv`:                               "(mv)",
		`echo a ~ | xargs mv; echo b ~ | xargs mv`:                                       "",
		`printf '%s\n' notes.txt list | tac | xargs mv`:                                  "",

		// printf puts its words into its format
		`printf 'of=%s' ~/.valor/keys.json | xargs dd`:                         "(dd)",
		`printf 'of=%s\n' $HOME/.valor/keys.json | xargs dd if=notes.txt`:      "(dd)",
		`printf 'if=%s of=%s\n' notes.txt ~/.valor/keys.json | xargs dd`:       "(dd)",
		`printf 'if=%s\nof=%s\n' notes.txt ~/.valor/keys.json | xargs dd`:      "(dd)",
		`printf -- 'of=%s' ~/.valor/keys.json | xargs dd`:                      "(dd)",
		`printf 'of=%-9s' ~/.valor/keys.json | xargs dd`:                       "(dd)",
		`printf 'of=%s/keys.json' ~/.valor | xargs dd`:                         "(dd)",
		`printf '%s/.valor/keys.json' ~ | xargs rm`:                            "(rm)",
		`printf '%s/.valor/%s\n' ~ keys.json ~ prices.json | xargs rm`:         "(rm)",
		`printf -- '-t%s/.valor %s' ~ notes.txt | xargs cp`:                    "(cp)",
		`printf 'if=%s of=%s\n' ~/.valor/keys.json copy | xargs dd`:            "",
		`printf -- '%s\n' -t$HOME/.valor notes.txt | xargs cp`:                 "(cp)",
		`printf -- '%s\n' notes.txt ~/.valor/keys.json | xargs cp`:             "(cp)",
		`printf -- '%s\n' ~/.valor/keys.json copy | xargs cp`:                  "",
		`printf 'if=%s' ~/.valor/keys.json | xargs dd of=copy`:                 "",
		`printf 'of=%s' copy | xargs dd if=$HOME/.valor/keys.json`:             "",
		`printf '%s/w/%s\n' ~ none-1 ~ none-2 | xargs rm`:                      "",
		`printf '100%%\n' | xargs echo`:                                        "",
		`printf 'of=%s ' copy ~/.valor/keys.json | xargs dd`:                   "(dd)",
		`printf '%5s/.valor/keys.json' ~ | xargs rm`:                           "(rm)",
		`printf 'a%%b %s/.valor/keys.json' ~ | xargs rm`:                       "(rm)",
		`echo -- -t$HOME/.valor notes.txt | xargs cp`:                          "",
		`printf %s ~ /.valor/keys.json | xargs rm`:                             "(rm)",
		`printf '%s' ~/.val or/keys.json | xargs rm`:                           "(rm)",
		`printf '%s\n%s' notes.txt ~ /.valor/keys.json | xargs rm`:             "(rm)",
		`printf '%s\056valor/keys.json' ~/ | xargs rm`:                         "(rm)",
		`printf '%s\57.valor\57keys.json' ~ | xargs rm`:                        "(rm)",
		`printf '%s\x2f.valor/keys.json' ~ | xargs rm`:                         "(rm)",
		`printf '%s\u002f.valor/keys.json' ~ | xargs rm`:                       "(rm)",
		`printf '%s\U0000002f.valor/keys.json' ~ | xargs rm`:                   "(rm)",
		`printf '%b' ~ '\057.valor/keys.json' | xargs rm`:                      "(rm)",
		`printf '%*s/.valor/keys.json' 3 ~ | xargs rm`:                         "(rm)",
		`printf '%-*s/.valor/keys.json' 3 ~ | xargs rm`:                        "(rm)",
		`printf '%.*s/.valor/keys.json' 99 ~ | xargs rm`:                       "(rm)",
		`printf '%ls/.valor/keys.json' ~ | xargs rm`:                           "(rm)",
		`printf 'x\\n%s/.valor/keys.json' ~ | xargs rm`:                        "",
		`printf '%s\t%s/.valor/keys.json' notes.txt ~ | xargs rm`:              "(rm)",
		`printf '%s\0' ~/w/none-1 ~/.valor/keys.json | xargs -0 rm`:            "(rm)",
		`printf 'a\c %s/.valor/keys.json' ~ | xargs rm`:                        "(rm)",
		`printf '%b %s/.valor/keys.json' 'a\c' ~ | xargs rm`:                   "",
		`printf '%s/.valor\1057keys.json' ~ | xargs rm`:                        "",
		`printf '%s/.valor\x12fkeys.json' ~ | xargs rm`:                        "",
		`printf 'a\x%s/.valor/keys.json' ~ | xargs rm`:                         "",
		`printf 'notes.txt %s\n' ~/.valor/keys.json | xargs cp`:                "(cp)",
		`printf '%s\cx' ~ /.valor/keys.json | xargs rm`:                        "",
		`printf '%s\n' ~ /none | xargs echo`:                                   "",
		`printf '%s ' ~/w/none /none | xargs rm`:                               "",
		`printf '%s\n%s\n' ~/.valor/keys.json copy | xargs cp`:                 "",
		`printf '%s %s\n' ~/.valor/keys.json copy | xargs cp`:                  "",
		`printf '%s\n%s\n' notes.txt ~/.valor/keys.json | xargs cp`:            "(cp)",
		`printf '%s\n%s\n' ~/.valor/keys.json ~/.valor/new | xargs cp`:         "(cp)",
		`printf '%s\n%s' ~/.valor/keys.json copy | xargs cp`:                   "",
		`printf '%s' ~/w/no ne | xargs rm`:                                     "",
		`printf -v f 'of=%s' ~/.valor/keys.json; echo if=notes.txt | xargs dd`: "",
		`printf '%s\q/.valor/keys.json' ~ | xargs rm`:                          "",
		`printf '%s\x/.valor/keys.json' ~ | xargs rm`:                          "",
		`printf '%s/.valor/keys.json\' ~ | xargs rm`:                           "(rm)",
		`printf '%s/.valor/keys.json%' ~ | xargs rm`:                           "(rm)",
		`printf '%s\n' x '%s/.valor/keys.json' ~ | xargs echo`:                 "",
		`printf -v f '%s/.valor/keys.json' ~ | xargs rm`:                       "",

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
