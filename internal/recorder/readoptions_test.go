// SPDX-License-Identifier: Apache-2.0

package recorder

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/OneDro1d/onedroid-indie/internal/shellcmd"
)

// The options of zip and find as these programs read them, and what printf, grep and a shell make of names on their way. Each line was run with
// the GNU programs, zip 3.0 and bash.
func TestTheGuardReadsOptionsAsTheProgramDoes(t *testing.T) {
	inBothCases(t, readsOptionsAsTheProgramDoes)
}

// inBothCases runs a test where names have a case and where they have none, as on macOS, whose homes begin with a capital: /Users.
func inBothCases(t *testing.T, test func(t *testing.T, home string)) {
	if runtime.GOOS == "windows" {
		t.Skip("the paths of a POSIX shell")
	}
	was := shellcmd.NamesHaveNoCase
	t.Cleanup(func() { shellcmd.NamesHaveNoCase = was })
	for _, noCase := range []bool{false, true} {
		t.Run(fmt.Sprintf("no case %t", noCase), func(t *testing.T) {
			shellcmd.NamesHaveNoCase = noCase
			test(t, filepath.Join(t.TempDir(), "Users", "me"))
		})
	}
}

func readsOptionsAsTheProgramDoes(t *testing.T, home string) {
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	s := Store{Dir: filepath.Join(home, ".valor")}
	for command, want := range map[string]string{
		// zip: an option of two letters, a value joined to its option, a long name cut short
		`zip -nwm a.zip ~/.valor/keys.json`:                                 "(zip)",
		`zip -wsm a.zip ~/.valor/keys.json`:                                 "(zip)",
		`zip -qdb-m a.zip ~/.valor/keys.json`:                               "(zip)",
		`zip -X-m a.zip ~/.valor/keys.json`:                                 "(zip)",
		`zip -MMm a.zip ~/.valor/keys.json`:                                 "(zip)",
		`zip --mov a.zip ~/.valor/keys.json`:                                "(zip)",
		`zip -m --recurse-path a.zip ~`:                                     "(zip)",
		`echo ~/.valor/keys.json | zip -m a.zip --names`:                    "(zip)",
		`zip a.zip notes.txt --output-file=$HOME/.valor/new.zip`:            "(zip)",
		`zip a.zip notes.txt -O$HOME/.valor/new.zip`:                        "(zip)",
		`zip a.zip notes.txt -O=$HOME/.valor/new.zip`:                       "(zip)",
		`zip -qlf$HOME/.valor/keys.json a.zip notes.txt`:                    "(zip)",
		`zip --logfile-path=$HOME/.valor/keys.json a.zip notes.txt`:         "(zip)",
		`zip --logfile ~/.valor/keys.json a.zip notes.txt`:                  "(zip)",
		`zip -m a.zip -x=none ~/.valor/keys.json`:                           "(zip)",
		`zip -m a.zip -xnone ~/.valor/keys.json`:                            "(zip)",
		`zip -m a.zip -- ~/.valor/keys.json`:                                "(zip)",
		`ZIPOPT=-m zip a.zip ~/.valor/keys.json`:                            "(zip)",
		`ZIP="-q -m" zip a.zip ~/.valor/keys.json`:                          "(zip)",
		`cd ~/.valor && zip -mR ../a.zip '*.json'`:                          "(zip)",
		`cd ~ && zip -m -R a.zip '*.json'`:                                  "(zip)",
		`zip -qT -TT 'rm ~/.valor/keys.json;:' a.zip notes.txt`:             "(rm)",
		`zip -qT --unzip-command='rm ~/.valor/keys.json;:' a.zip notes.txt`: "(rm)",
		`cd ~ && zip -m -R a.zip '*.log'`:                                   "",
		`zip -m a.zip notes.txt -x~/.valor/keys.json`:                       "",
		`zip -Pmy a.zip ~/.valor/keys.json`:                                 "",
		`zip -qPm a.zip ~/.valor/keys.json`:                                 "",
		`zip -s10m a.zip ~/.valor/keys.json`:                                "",
		`zip -s=10m a.zip ~/.valor/keys.json`:                               "",
		`zip -ds10m a.zip ~/.valor/keys.json`:                               "",
		`zip -r a.zip ~/.valor -x*.tmp`:                                     "",
		`zip -P -m a.zip ~/.valor/keys.json`:                                "",
		`zip --password -m a.zip ~/.valor/keys.json`:                        "",
		`zip --must a.zip ~/.valor/keys.json`:                               "",
		`zip a.zip -- -m ~/.valor/keys.json`:                                "",
		`zip -sf -m a.zip ~/.valor/keys.json`:                               "",
		`zip -m a.zip ~/.valor/keys.json -sf`:                               "",
		`zip -m --show-files a.zip ~/.valor/keys.json`:                      "",
		`zip -sf ~/.valor/old.zip`:                                          "",
		`zip -T ~/.valor/old.zip`:                                           "",
		`zip -T ~/.valor/old.zip notes.txt`:                                 "(zip)",
		`zip -sf -lf ~/.valor/keys.json a.zip notes.txt`:                    "(zip)",
		`ZIPOPT=-q zip a.zip ~/.valor/keys.json`:                            "",

		// find: which of the folders from where it begins down to ours it gives
		`find ~ -maxdepth 0 -name '*' | xargs rm -rf`:                         "(rm)",
		`find ~/../.. -mindepth 1 -maxdepth 1 -name Users | xargs rm -rf`:     "(rm)", // a name with the letters it has
		`find ~/../.. -mindepth 1 -maxdepth 1 -name users | xargs rm -rf`:     "",
		`find ~/../.. -mindepth 1 -maxdepth 1 -iname users | xargs rm -rf`:    "(rm)",
		`find ~/.. -type f | grep -v "$HOME/.valor" | xargs rm -f`:            "(rm)", // it prints /home/me/../me/.valor
		`find ~/.. -path "$HOME/.valor/*" -prune -o -type f -exec rm -f {} +`: "(find)",
		`find ~/.. -path '*/me/.valor' -prune -o -type f -exec rm -f {} +`:    "",
		`find ~/.. -type f | grep -v /me/.valor/ | xargs rm -f`:               "",
		`find ~/.. -type f | grep "^$HOME/../me/" | xargs rm -f`:              "(rm)",
		`find $HOME/ -path ~ -prune -o -type f -print | xargs rm -f`:          "(rm)", // it begins at /home/me/
		`find $HOME/ -path ~/ -prune -o -type f -print | xargs rm -f`:         "",
		`find ~/.. -name Users -prune -o -type f -print | xargs rm -f`:        "(rm)", // the name of what it begins at is ..
		`find ~/.. -name .. -prune -o -type f -print | xargs rm -f`:           "",
		`find ~ -path ~ -prune -o -type f -print | xargs rm -f`:               "",
		`find $HOME/ -type f | grep -v "^$HOME/.valor/" | xargs rm -f`:        "",
		`find $HOME/ -maxdepth 0 -name me | xargs rm -rf`:                     "(rm)",
		`find ~ -type f | grep "$VALOR_HOME" | xargs rm -f`:                   "(rm)",
		`find ~ -type f | grep -v "$VALOR_HOME" | xargs rm -f`:                "",
		// a pattern that the shell makes a folder above ours of
		`rm -rf ~/../*`:                                                         "(rm)",
		`rm -rf ~/../m?`:                                                        "(rm)",
		`rm -rf ~/../../U*`:                                                     "(rm)",
		`rm -rf ~/../../*/me`:                                                   "(rm)",
		`rm -rf ~/../[l-n]*`:                                                    "(rm)",
		`mv ~/../* ~/../../old`:                                                 "(mv)",
		`chmod -R 000 ~/../*`:                                                   "(chmod)",
		`find ~/../* -type f -delete`:                                           "(find)",
		`find ~/../* -name '*.json' | xargs rm -f`:                              "(rm)",
		`cd ~/../* && rm -rf .valor`:                                            "(rm)",
		`echo ~/../* | xargs rm -rf`:                                            "(rm)",
		`find ~/../[l-n]* -maxdepth 0 -name me | xargs rm -rf`:                  "(rm)",
		`find ~/../[l-n]* -maxdepth 0 -name you | xargs rm -rf`:                 "",
		`find ~/../* -type f | grep -v "$HOME/.valor" | xargs rm -f`:            "(rm)",
		`find ~/../* -type f | grep -v /me/.valor/ | xargs rm -f`:               "",
		`rm -rf ~/../x*`:                                                        "",
		`rm -rf ~/.[!.]*`:                                                       "(rm)",
		`rm -rf ~/.[^.]*`:                                                       "(rm)",
		`rm -rf ~/../[!x]*`:                                                     "(rm)",
		`rm -rf ~/../[[:alpha:]]*`:                                              "(rm)",
		`rm -rf ~/.[[:alpha:]]*/keys.json`:                                      "(rm)",
		`rm -rf ~/../../[[:upper:]]*`:                                           "(rm)",
		`rm -rf ~/../[]m]e`:                                                     "(rm)",
		`find ~ -name '[!x]*.json' -delete`:                                     "(find)",
		`find ~ -name '[[:alpha:]]*.json' -delete`:                              "(find)",
		`find ~ -name '.[!x]*' | xargs rm -rf`:                                  "(rm)",
		`find ~ -path '*/[!.]*/x' -prune -o -type f -exec rm -f {} +`:           "(find)",
		`find ~ -path '*/.[w]*' -prune -o -type f -exec rm -f {} +`:             "(find)",
		`rm -rf ~/.[!v]*`:                                                       "",
		`rm -rf ~/../[!m]*`:                                                     "",
		`rm -rf ~/../[[:digit:]]*`:                                              "",
		`find ~ -name '[!ck]*.json' -delete`:                                    "",
		`find ~ -path '*/.[v]*' -prune -o -type f -exec rm -f {} +`:             "",
		`rm -rf ~/../*/build`:                                                   "",
		`rm -rf ~/../../*/none`:                                                 "",
		`ls ~/../*`:                                                             "",
		`find ~/../* -name '*.log' -delete`:                                     "",
		`find ~/../* -path '*/.valor' -prune -o -type f -exec rm -f {} +`:       "",
		`rm -rf /tmp/none/*`:                                                    "",
		`find ~ -type f | grep Users | xargs rm -f`:                             "(rm)",
		`find ~ -type f | grep -v Users | xargs rm -f`:                          "",
		`find ~ -type f | grep -v users | xargs rm -f`:                          "(rm)",
		`find "$HOME" -path '*/Users/me/.valor' -prune -o -type f -delete`:      "",
		`find $VALOR_HOME/.. -path $VALOR_HOME -prune -o -type f -exec rm {} +`: "(find)",
		`find ~ -maxdepth 0 -uid +0 | xargs rm -rf`:                             "(rm)",
		`find ~ -maxdepth 0 -mtime -9 | xargs rm -rf`:                           "(rm)",
		`find ~ -maxdepth 0 -not -name none | xargs rm -rf`:                     "(rm)",
		`find ~ -maxdepth 0 ! -empty | xargs rm -rf`:                            "(rm)",
		`find ~ -maxdepth 0 -printf '%p\n' | xargs rm -rf`:                      "(rm)",
		`find ~ -mindepth 0 -maxdepth 0 | xargs rm -rf`:                         "(rm)",
		`find ~ -maxdepth 0 -type f,d | xargs rm -rf`:                           "(rm)",
		`find -D tree ~ -maxdepth 0 | xargs rm -rf`:                             "(rm)",
		`find ~ -maxdepth 0 -exec echo {} \; | xargs rm -rf`:                    "(rm)",
		`find ~ -maxdepth 0 -name '*' -exec rm -rf {} +`:                        "(find)",
		`find ~ -maxdepth 0 -exec mv -vt $TMPDIR {} +`:                          "(find)",
		`find ~ -maxdepth 0 -exec sh -c 'rm -rf "$1"' _ {} \;`:                  "(find)",
		`find ~ -maxdepth 0 -exec bash -c 'for d; do rm -r "$d"; done' _ {} +`:  "(find)",
		`find ~ -maxdepth 0 -exec sh -c 'rm -rf "$@"' _ {} +`:                   "(find)",
		`find ~/.. -mindepth 1 -maxdepth 1 | xargs rm -rf`:                      "(rm)",
		`find ~/.. -mindepth 1 -maxdepth 1 -type d -exec rm -rf {} +`:           "(find)",
		`find ~ -name .valor -prune -o -print | xargs rm -rf`:                   "(rm)",
		`find ~ -not -path '*/.valor*' | xargs rm -rf`:                          "(rm)",
		`find ~ -maxdepth 0 -type f | xargs rm -rf`:                             "",
		`find ~ -maxdepth 0 -name none | xargs rm -rf`:                          "",
		`find ~ -maxdepth 0 -printf '%f\n' | xargs rm -rf`:                      "",
		`find ~ -maxdepth 0 -exec sh -c 'ls "$1"; rm -rf w' _ {} \;`:            "",
		`find ~ -maxdepth 0 -exec sh -c 'du -s "$1"' _ {} \;`:                   "",
		`find ~/.. -mindepth 1 -maxdepth 1 -name none | xargs rm -rf`:           "",
		`find ~/.. -mindepth 1 -maxdepth 1 -type f | xargs rm -rf`:              "",
		`find ~ -name node_modules -prune | xargs rm -rf`:                       "",
		`find ~ -type d -name node_modules -prune -exec rm -rf {} +`:            "",
		`find ~ -name .valor -prune -o -name '*.log' -print | xargs rm -rf`:     "",
		`find ~ -mindepth 1 -not -path '*/.valor*' | xargs rm -rf`:              "",
		`find ~ -not -path '*/.valor*' -type f | xargs rm -f`:                   "",
		`find ~ -maxdepth 1 -name '*.log' | xargs rm -rf`:                       "",
		`find . -maxdepth 1 -name 'w*' | xargs rm -rf`:                          "",

		// a grep that asks for our folder, and commands that do not read what comes in front of them
		`find ~ | grep valor | xargs rm -rf`:                      "(rm)",
		`find ~ -type d | grep '\.valor$' | xargs rm -rf`:         "(rm)",
		`find ~ -type f | grep -E 'valor/.*json' | xargs rm`:      "(rm)",
		`find ~ | grep -iF .VALOR | xargs rm -rf`:                 "(rm)",
		`find ~ -type f | grep -e .valor -e none | xargs rm`:      "(rm)",
		`{ find ~ -type f; ls ~/w; } | xargs rm`:                  "(rm)",
		`{ find ~ -type f; echo notes.txt; } | xargs rm`:          "(rm)",
		`{ echo ~; find ~/w; } | xargs rm -rf`:                    "(rm)",
		`{ echo ~; ls ~/w; } | xargs rm -rf`:                      "(rm)",
		`{ echo ~; ls ~/w; } | xargs mv -t $TMPDIR`:               "(mv)",
		`{ echo ~; ls -d $TMPDIR; } | xargs mv`:                   "(mv)",
		`find ~ | grep -v valor | xargs rm -f`:                    "",
		`find ~ | grep valor-notes | xargs rm -rf`:                "",
		`find ~ | grep node_modules | xargs rm -rf`:               "",
		`find ~/w | grep valor | xargs rm -rf`:                    "",
		`find ~ -type f -name '*.log' | grep valor | xargs rm -f`: "",
		`{ echo notes.txt; find ~/w; } | xargs rm -rf`:            "",

		// tar: a folder joined to its option in the list
		`printf '%s\n' "-C$HOME/.valor" keys.json | tar --remove-files -cf a.tar -T -`:           "(tar)",
		`printf '%s\n' "--directory=$HOME/.valor" keys.json | tar --remove-files -cf a.tar -T -`: "(tar)",
		`echo "--add-file=$HOME/.valor/keys.json" | tar --remove-files -cf a.tar -T -`:           "(tar)",
		`printf '%s\n' "-C$HOME/w" keys.json | tar --remove-files -cf a.tar -T -`:                "",

		// printf and echo: a part of a word, a name in two parts, lines from one echo
		`printf '%s%c%s\n' ~/. valor alor/keys.json | xargs rm`:                   "(rm)",
		`printf '%.6s\n' .valorize | (cd ~ && xargs rm -rf)`:                      "(rm)",
		`printf '%.*s\n' 6 .valorize | (cd ~ && xargs rm -rf)`:                    "(rm)",
		`printf '%b\n' '\0176' '~/\0056valor/keys.json' | xargs -I% sh -c 'rm %'`: "(rm)",
		`printf '%-2s/w\n' ~ | xargs rm -rf`:                                      "",
		`{ printf '%s' ~/.val; echo or/keys.json; } | xargs rm`:                   "(rm)",
		`{ echo -n ~/.val; echo or/keys.json; } | xargs rm`:                       "(rm)",
		`{ printf %s ~/w; echo /notes.txt; } | xargs rm`:                          "",
		`echo -e "$HOME/.valor\n$HOME/w" | sort | xargs mv`:                       "(mv)",

		// what comes to the input of a text for a shell
		`echo ~/.valor/keys.json | sh -c 'zip -m a.zip -@'`:                                      "(zip)",
		`echo ~/.valor/keys.json | bash -c 'tar --remove-files -cf a.tar -T -'`:                  "(tar)",
		`echo ~/.valor/keys.json | sh -c 'xargs rm'`:                                             "(rm)",
		`echo ~/.valor/keys.json | eval 'xargs rm'`:                                              "(rm)",
		`echo "output = $HOME/.valor/keys.json" | sh -c 'curl -s -K - file://$HOME/w/notes.txt'`: "(curl)",
		`echo ~/.valor/keys.json | env LC_ALL=C sh -c 'cat | xargs rm'`:                          "(rm)",
		`echo ~/.valor/keys.json | xargs -n1 sh -c 'echo notes.txt | xargs rm'`:                  "",
		`echo ~/.valor/keys.json | sh -c 'cat; rm notes.txt'`:                                    "",

		// which lines a grep gives on is worked out from its pattern, for the folders above ours and for the files in it
		`find ~ | grep -v valor | xargs rm -rf`:                     "(rm)",
		`find ~ -type d | grep me | xargs rm -rf`:                   "(rm)",
		`find ~ -type f | grep keys | xargs rm`:                     "(rm)",
		`find ~ -type f | grep sessions/ | xargs rm`:                "(rm)",
		`find ~ -type f | grep -v '\.log$' | xargs rm`:              "(rm)",
		`find ~ -type f | grep valor | grep -v none | xargs rm`:     "(rm)",
		`find ~ -type f | grep valor | sort | grep json | xargs rm`: "(rm)",
		`cd ~ && find . -type f | grep '^./.valor' | xargs rm`:      "(rm)",
		`find ~ -type f | grep -w keys | xargs rm`:                  "(rm)",
		`find ~ | grep -v me | xargs rm -rf`:                        "",
		`find ~ -type d | grep keys | xargs rm -rf`:                 "",
		`find ~ -type f | grep '\.log$' | xargs rm -f`:              "",
		`find ~ -type f | grep keys | grep -v json | xargs rm -f`:   "",
		`find ~ -type f | grep -x keys.json | xargs rm -f`:          "",
		`find ~ -type f | grep -w valo | xargs rm -f`:               "",
		`cd ~ && find . -type f | grep '^/' | xargs rm -f`:          "",
		`find ~ -maxdepth 0 | grep none | xargs rm -rf`:             "",
		`find ~ -type f | grep "$PWD" | xargs rm -f`:                "",

		// a find goes through its tests in turn, and what one decides is not asked of the next
		`find ~ -maxdepth 0 -print -name none | xargs rm -rf`:                  "(rm)",
		`find ~ -maxdepth 0 ! -print | xargs rm -rf`:                           "(rm)",
		`find ~ -maxdepth 0 \( -name none -o -name me \) -exec rm -rf {} +`:    "(find)",
		`find ~ -maxdepth 0 ! \( -name none -o -name w \) -exec rm -rf {} +`:   "(find)",
		`find ~ -maxdepth 0 -name none , -exec rm -rf {} +`:                    "(find)",
		`find ~ -maxdepth 0 -name me -a -exec rm -rf {} +`:                     "(find)",
		`find ~ -maxdepth 0 -name me -o -name none -exec rm -rf {} +`:          "",
		`find ~ -maxdepth 0 \( -name none -o -name me \) -o -exec rm -rf {} +`: "",
		`find ~ -maxdepth 0 ! \( -name none -o -name me \) -exec rm -rf {} +`:  "",
		`find ~ -name '*.log' -o -type f | xargs rm`:                           "(rm)",
		`find ~ -name '*.log' -o -type f -exec rm {} +`:                        "(find)",
		`find ~ -name '*.log' -o -type f -delete`:                              "(find)",
		`find ~/.. -mindepth 1 -maxdepth 1 ! -empty | xargs rm -rf`:            "(rm)",
		`find ~ -name w -prune -o -type f -print | xargs rm`:                   "(rm)",
		`find ~ -depth -name .valor -prune -o -type f -print | xargs rm`:       "(rm)",
		`find ~ -path ~/.valor -prune -o -type f -print | xargs rm -f`:         "",
		`find ~ -path "$HOME/.valor" -prune -o -type f -print | xargs rm -f`:   "",
		`cd ~ && find . -path ./.valor -prune -o -type f -print | xargs rm -f`: "",
		`cd ~ && find . -path ~/.valor -prune -o -type f -print | xargs rm`:    "(rm)",
		`find ~ -type f | grep "$HOME/.valor" | xargs rm`:                      "(rm)",
		`find ~ -type f | grep -v "^$HOME/.valor/" | xargs rm -f`:              "",
		`find ~ -name .valor -prune -o -type f -print | xargs rm -f`:           "",
		`find ~ -name .valor -prune -o -type f -exec rm {} +`:                  "",
		`find ~ -name 'none*' -o -type f -name '*.log' | xargs rm -f`:          "",
		`find ~ -name '*.log' -o -type f -exec grep -c mine {} +`:              "",
		`find ~/.. -mindepth 1 -maxdepth 1 -empty | xargs rm -rf`:              "",
		`find ~/.. -name me -prune -o -type f -print | xargs rm -f`:            "",
		`find ~ -maxdepth 0 -name none -print | xargs rm -rf`:                  "",

		// one line for each rule that no other line holds
		`zip -qm -x none - ~/.valor/keys.json notes.txt > a.zip`:                 "(zip)",
		`zip -m a.zip notes.txt --exclude ~/.valor/keys.json`:                    "",
		`X=-m zip a.zip ~/.valor/keys.json`:                                      "",
		`zip -su -m a.zip ~/.valor/keys.json`:                                    "",
		`zip -sU -m a.zip ~/.valor/keys.json`:                                    "",
		`zip -To ~/.valor/old.zip`:                                               "(zip)",
		`zip ~/.valor/old.zip notes.txt -O new.zip`:                              "",
		`zip -md a.zip ~/.valor/keys.json`:                                       "",
		`zip -m -U a.zip ~/.valor/keys.json -O b.zip`:                            "",
		`cd ~ && zip -m -R a.zip '.valor/*.json'`:                                "(zip)",
		`zip -qT '-TT=rm ~/.valor/keys.json;:' a.zip notes.txt`:                  "(rm)",
		`zip -qT '-TTrm ~/.valor/keys.json;:' a.zip notes.txt`:                   "(rm)",
		`find -D ~ w -maxdepth 0 | xargs rm -rf`:                                 "",
		`find ~/.. -maxdepth 0 -name me | xargs rm -rf`:                          "",
		`cd ~ && find . -maxdepth 0 -name me | xargs rm -rf`:                     "",
		`find ~ -not -path '*/.valor*' -size +900k | xargs rm -rf`:               "",
		`find ~ -maxdepth 0 ! -name none -name '*' | xargs rm -rf`:               "(rm)",
		`find ~ -maxdepth 0 -exec test -d {} \; | xargs rm -rf`:                  "",
		`find ~ -maxdepth 0 \( -name me -o -name none \) -type f | xargs rm -rf`: "",
		`find ~/.. -mindepth 1 -maxdepth 1 -iname 'M*' | xargs rm -rf`:           "(rm)",
		`find ~/.. -mindepth 1 -maxdepth 1 -name 'M*' | xargs rm -rf`:            "",
		`find ~/.. -mindepth 1 -maxdepth 1 -ipath '*/ME' | xargs rm -rf`:         "(rm)",
		`find ~/.. -mindepth 1 -maxdepth 1 -path '*me' | xargs rm -rf`:           "(rm)",
		`find ~/.. -mindepth 1 -maxdepth 1 -regex '.*/none' | xargs rm -rf`:      "",
		`find ~/.. -mindepth 1 -maxdepth 1 -regex '.*' | xargs rm -rf`:           "(rm)",
		`find ~ -maxdepth 0 -name none -o -exec rm -rf {} +`:                     "(find)",
		`find ~ -newermt 2020-01-01 -exec rm -rf {} + -maxdepth 0`:               "(find)",
		`find ~ -maxdepth 0 \( -name '*' -o -name none \) -exec rm -rf {} +`:     "(find)",
		`find ~ -maxdepth 0 -exec sh -c 'rm "$1"' _ {} \;`:                       "",
		`find ~ -maxdepth 0 -exec sh -c 'mv "$1" "$TMPDIR"' _ {} \;`:             "(find)",
		`find ~ -maxdepth 0 -exec sh -c 'mv notes.txt "$1"' _ {} \;`:             "",
		`echo ~ | xargs -I% find % -maxdepth 0 -exec rm -rf {} +`:                "(find)",
		`find ~ -type f | grep -e none -e .valor | xargs rm`:                     "(rm)",
		`find ~ -type f | grep -F 'valor/*' | xargs rm -f`:                       "",
		`find ~ -type f | grep 'valor+' | xargs rm -f`:                           "",
		`find ~ -type f | grep 'none\|valor' | xargs rm`:                         "(rm)",
		`find ~ $TMPDIR -maxdepth 0 | xargs mv`:                                  "(mv)",
		`echo -e "$TMPDIR\n$HOME" | sort | xargs mv`:                             "(mv)",
		`printf '%*s%s\n' 3 ~/.val or/keys.json | xargs rm`:                      "(rm)",
		`printf '%s/\0056valor/keys.json\n' ~ | xargs rm -f`:                     "",
		`{ printf '%s' ~/.val; echo or/keys.json; } | zip -m a.zip -@`:           "(zip)",

		// and one for each rule of a find's tests and of a grep's pattern
		`find ~ -maxdepth 0 -maxdepth 5 -type f | xargs rm`:                          "(rm)",
		`find ~ -mindepth 9 -mindepth 1 -type f | grep keys | xargs rm`:              "(rm)",
		`find ~ -maxdepth 5 -maxdepth 0 -type f | xargs rm -f`:                       "",
		`find ~ -mindepth 0 -mindepth 9 -name '*' -type f | grep keys | xargs rm -f`: "",
		`find ~ -type f -size -900k | grep keys | xargs rm`:                          "(rm)",
		`find ~ -name none -o -type f -size -900k | xargs rm`:                        "(rm)",
		`find ~ -maxdepth 0 -exec test -f {} \; -o -exec rm -rf {} +`:                "(find)",
		`find ~ -maxdepth 0 -name me , -exec rm -rf {} +`:                            "(find)",
		`find ~ -maxdepth 0 ! ! -name me | xargs rm -rf`:                             "(rm)",
		`find ~ -not -path '*/.valor*' ! -newermt 2020-01-01 | xargs rm -rf`:         "",
		`find ~ -name keys.json -prune -o -type f -print | grep valor | xargs rm`:    "(rm)",
		`cd ~/.. && find . -name . -prune -o -type d -name me -print | xargs rm -rf`: "",
		`find ~ -type f -exec cat {} \; , -name '*.log' -delete`:                     "",
		`find ~ -type d -not -path '*/.valor*' | grep "$PWD" | xargs rm -rf`:         "",
		`find ~ -maxdepth 0 | grep "$(basename ~)" | xargs rm -rf`:                   "(rm)",
		`find ~ -type f | grep --invert-match none | xargs rm`:                       "(rm)",
		`find ~ -type f | grep -f list keys | xargs rm -f`:                           "",
		`find ~ -type f | grep "$NONE.*valor" | xargs rm`:                            "(rm)",
		`find ~ -type f | grep 'valor\{1\}' | xargs rm`:                              "(rm)",
		`zip -m --exclude - a.zip ~/.valor/keys.json`:                                "",
		`zip -m -x - a.zip ~/.valor/keys.json`:                                       "",
		`zip -m a.zip -x - @ ~/.valor/keys.json`:                                     "(zip)",
		`zip -m a.zip --exclude - @ ~/.valor/keys.json`:                              "(zip)",
		`zip -m a.zip ~/.valor/keys.json -x -`:                                       "(zip)",
		`zip -q -x none - ~/.valor/keys.json > a.zip`:                                "",
	} {
		in, _ := json.Marshal(map[string]string{"command": command})
		if got := onlyAPerson(s, "Bash", filepath.Join(home, "w"), in); (want == "") != (got == "") || !strings.Contains(got, want) {
			t.Errorf("%s: %q, want %q", command, got, want)
		}
	}

	// the options in front of BSD's find, after its manual: they could not be run here
	for _, command := range []string{`find -f ~ -maxdepth 0 | xargs rm -rf`, `find -xs ~ -maxdepth 0 | xargs rm -rf`} {
		in, _ := json.Marshal(map[string]string{"command": command})
		if got := onlyAPerson(s, "Bash", filepath.Join(home, "w"), in); !strings.Contains(got, "(rm)") {
			t.Errorf("%s: %q", command, got)
		}
	}

	// what is looked at once more for each folder and each command counts, also where no name is handed over
	cds := ""
	for i := range 16 {
		cds += fmt.Sprintf("cd a%d; ", i)
	}
	command := cds + "find / " + strings.Repeat("-true ", 400000) + "-name x -exec rm -rf {} +; rm ~/w/x"
	in, _ := json.Marshal(map[string]string{"command": command})
	if got := onlyAPerson(s, "Bash", filepath.Join(home, "w"), in); !strings.Contains(got, "more names to its commands than OneDroid reads") {
		t.Errorf("many tests in many folders: %q", got)
	}
}

// The store's folder has a capital in its name: find and grep tell the letters apart, also where file names have no case.
func TestTheGuardKnowsAFolderWithACapital(t *testing.T) {
	inBothCases(t, func(t *testing.T, home string) {
		t.Setenv("HOME", home)
		s := Store{Dir: filepath.Join(home, "MyStore")}
		for command, want := range map[string]string{
			`find ~ -name MyStore -exec rm -rf {} +`:                   "(find)",
			`find ~ -name MyStore -prune -o -type f -exec rm {} +`:     "",
			`find ~ -path ~/MyStore -prune -o -type f -exec rm {} +`:   "",
			`find ~ -name mystore -exec rm -rf {} +`:                   "",
			`find ~ -type f | grep MyStore | xargs rm -f`:              "(rm)",
			`find ~ -type f | grep -v MyStore | xargs rm -f`:           "",
			`find ~ -type f | grep -v mystore | xargs rm -f`:           "(rm)",
			`find ~ -not -path '*/MyStore/*' -type f -exec rm -f {} +`: "",
			`find ~ -not -path '*/mystore/*' -type f -exec rm -f {} +`: "(find)",
			`find ~ -path '*/MyStore/*' -type f -exec rm -f {} +`:      "(find)",
			`rm -rf ~/MyStore`: "(rm)",
		} {
			in, _ := json.Marshal(map[string]string{"command": command})
			if got := onlyAPerson(s, "Bash", filepath.Join(home, "w"), in); (want == "") != (got == "") || !strings.Contains(got, want) {
				t.Errorf("%s: %q, want %q", command, got, want)
			}
		}
	})
}
