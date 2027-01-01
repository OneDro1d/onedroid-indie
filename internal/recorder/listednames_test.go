// SPDX-License-Identifier: Apache-2.0

package recorder

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// Names and texts that a program reads from its input, names that were turned round on the way, and what zip writes and takes away. Each line
// was run with the GNU programs, zip 3.0 and curl.
func TestTheGuardReadsWhatAProgramGetsOnItsInput(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the paths of a POSIX shell")
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	s := Store{Dir: filepath.Join(home, ".valor")}
	for command, want := range map[string]string{
		// tar that takes away what a list names
		`echo ~/.valor/keys.json | tar --remove-files -cf a.tar -T -`:                               "(tar)",
		`find ~/.valor -name '*.json' | tar --remove-files -cf a.tar -T -`:                          "(tar)",
		`find ~ -type f | tar --remove-files -cf a.tar -T -`:                                        "(tar)",
		`find ~ -type f -print0 | tar --remove-files --null -cf a.tar --files-from=-`:               "(tar)",
		`echo ~ | tar --remove-files -cf a.tar -T -`:                                                "(tar)",
		`echo ~/.valor/keys.json | tar --remove-files -cf a.tar -T /dev/stdin`:                      "(tar)",
		`echo keys.json | tar --remove-files -cf a.tar -C ~/.valor -T -`:                            "(tar)",
		`echo keys.json | tar --remove-files -cf a.tar -C ~ -C .valor -T -`:                         "(tar)",
		`echo .valor/keys.json | tar cf w/a.tar --remove-files -C ~ -T -`:                           "(tar)",
		`printf '%s\n' -C ~/.valor keys.json | tar --remove-files -cf a.tar -T -`:                   "(tar)",
		`cd ~/.valor && find . -name '*.json' | tar --remove-files -cf ../a.tar -T -`:               "(tar)",
		`cd ~/.valor && ls | tar --remove-files -cf ../a.tar -T -`:                                  "(tar)",
		`cd ~/.valor && cat ../w/list | tar --remove-files -cf ../a.tar -T -`:                       "(tar)",
		`cd ~/.valor && tar --remove-files -cf ../a.tar -T ../w/list`:                               "(tar)",
		`tar --remove-files -cf a.tar -C ~/.valor -T list`:                                          "(tar)",
		`tar --remove-files -cf a.tar -C ~/.valor -T list -C ~/w -T list`:                           "(tar)",
		`echo ~/.valor/keys.json | sort | tar --remove-files -cf a.tar -T -`:                        "(tar)",
		`echo ~/.valor/keys.json | env LC_ALL=C tar --remove-files -cf a.tar -T -`:                  "(tar)",
		`echo ~/.valor/keys.json | (tar --remove-files -cf a.tar -T -)`:                             "(tar)",
		`{ echo notes.txt; echo ~/.valor/keys.json; } | tar --remove-files -cf a.tar -T -`:          "(tar)",
		`echo keys.json | tar --remove-files -cf a.tar -T - -C ~/.valor`:                            "",
		`find ~ -type d | grep node_modules | tar --remove-files -cf a.tar -T -`:                    "",
		`find ~ -maxdepth 0 | grep . | tar --remove-files -cf a.tar -T -`:                           "(tar)",
		`find ~ -type f | grep w/ | tar --remove-files -cf a.tar -T -`:                              "",
		`echo ~/.valor/keys.json | xargs -I% tar --remove-files -cf a.tar -T - notes.txt`:           "",
		`echo ~/.valor/keys.json | tar --remove-files -cf a.tar -T list`:                            "",
		`printf '%s/w/none\n' ~ | tar --remove-files -cf a.tar -T -`:                                "",
		`echo ~ | grep . | tar --remove-files -cf a.tar -T -`:                                       "(tar)",
		`echo ~/.valor/keys.json | tar -cf a.tar -T -`:                                              "",
		`echo ~/.valor/keys.json | tar --remove-files -cf a.tar notes.txt`:                          "",
		`echo notes.txt | tar --remove-files -cf a.tar -T -`:                                        "",
		`find ~/w -name '*.log' | tar --remove-files -czf old.tgz -T -`:                             "",
		`find . -name '*.log' | tar --remove-files -czf old.tgz -T -`:                               "",
		`find ~ -name '*.log' | grep w/ | tar --remove-files -czf old.tgz -T -`:                     "",
		`tar --remove-files -cf a.tar -T list`:                                                      "",
		`echo ~/.valor/keys.json; echo notes.txt | tar --remove-files -cf a.tar -T -`:               "",
		`cd ~/.valor && find ~/w -name '*.log' | tar --remove-files -cf ../a.tar -T -`:              "",
		`echo ~ | sed 's,$,/w/none,' | tar --remove-files -cf a.tar -T -`:                           "",
		`tar -tf a.tar -T list -C ~/.valor`:                                                         "",
		`find ~/.valor -name '*.json' | xargs -n1 echo | tar --remove-files -cf a.tar -T -`:         "(tar)",
		`echo ~/.valor/keys.json | tee log | cat | tar --remove-files -cf a.tar -T /proc/self/fd/0`: "(tar)",
		`echo ~/.valor/keys.json | tar --remove-files -cf a.tar -T /dev/fd/0`:                       "(tar)",

		// two folders that are longer together than a path can be: there is none, and the last one counts from where tar stands
		`tar --remove-files -cf a.tar -C ` + strings.Repeat("a", 600) + ` -C ` + strings.Repeat("b", 600) + ` -C ../../.valor keys.json`:    "(tar)",
		`tar --remove-files -cf a.tar -C ` + strings.Repeat("a", 600) + ` -C ` + strings.Repeat("b", 600) + ` -C ../../../.valor keys.json`: "",

		// zip: the archive, and what it takes away
		`zip -qm a.zip ~/.valor/keys.json`:                           "(zip)",
		`zip -m a ~/.valor/keys.json notes.txt`:                      "(zip)",
		`zip -qrm a.zip ~`:                                           "(zip)",
		`zip -rqm a.zip ~/.valor`:                                    "(zip)",
		`zip --move a.zip ~/.valor/keys.json`:                        "(zip)",
		`zip -m -b /tmp a.zip ~/.valor/keys.json`:                    "(zip)",
		`zip -m a.zip -x '*.log' @ ~/.valor/keys.json`:               "(zip)",
		`echo ~/.valor/keys.json | zip -m a.zip -@`:                  "(zip)",
		`echo ~/.valor/keys.json | zip -qm@ a.zip`:                   "(zip)",
		`echo ~/.valor/keys.json | xargs zip -m a.zip`:               "(zip)",
		`cd ~/.valor && cat ../w/list | zip -m ../a.zip -@`:          "(zip)",
		`zip ~/.valor/new notes.txt`:                                 "(zip)",
		`zip -q $HOME/.valor/new.zip notes.txt`:                      "(zip)",
		`cd ~/.valor && zip new ../w/notes.txt`:                      "(zip)",
		`zip a.zip notes.txt -O ~/.valor/new.zip`:                    "(zip)",
		`zip a.zip notes.txt --out ~/.valor/new.zip`:                 "(zip)",
		`zip -lf ~/.valor/keys.json a.zip notes.txt`:                 "(zip)",
		`zip -n .log ~/.valor/new notes.txt`:                         "(zip)",
		`zip -P mine ~/.valor/new notes.txt`:                         "(zip)",
		`zip a.zip notes.txt -lf ~/.valor/keys.json`:                 "(zip)",
		`zip -qm a.zip notes.txt -x none -q ~/.valor/keys.json`:      "(zip)",
		`zip -qm a.zip notes.txt -i '*' -q ~/.valor/keys.json`:       "(zip)",
		`zip a.zip notes.txt -la --logfile-path ~/.valor/new.log`:    "(zip)",
		`zip -q --recurse-paths -m a.zip ~`:                          "(zip)",
		`echo ~/.valor/keys.json | zip -qm a.zip --names-stdin`:      "(zip)",
		`zip -q --compression-method store a.zip ~/.valor/keys.json`: "",
		`zip -q --symlinks a.zip ~/.valor/keys.json`:                 "",
		`zip -qPmine a.zip ~/.valor/keys.json`:                       "",
		`zip -qs10m a.zip ~/.valor/keys.json`:                        "",
		`zip -qr a.zip ~/.valor '-x*.md'`:                            "",
		`zip -qnr -m a.zip ~`:                                        "",
		`zip -qmPmine a.zip ~/.valor/keys.json`:                      "(zip)",
		`zip -qmZstore a.zip ~/.valor/keys.json`:                     "(zip)",
		`zip -qTm a.zip ~/.valor/keys.json`:                          "(zip)",
		`echo ~/.valor/keys.json | zip -qm a.zip notes.txt -P@`:      "",
		`zip -qm a.zip ~`:                                            "",
		`zip -qrm ~ notes.txt`:                                       "",
		`zip -q a.zip ~/.valor/keys.json`:                            "",
		`zip -qr a.zip ~/.valor`:                                     "",
		`zip -P mine a.zip ~/.valor/keys.json`:                       "",
		`zip -qm a.zip notes.txt`:                                    "",
		`zip -qrm a.zip notes.txt -x ~/.valor/keys.json`:             "",
		`zip -qrm a.zip notes.txt -x ~/.valor/keys.json -q`:          "",
		`echo ~/.valor/keys.json | zip a.zip -@`:                     "",
		`echo ~/.valor/keys.json | zip -m a.zip notes.txt`:           "",
		`echo notes.txt | zip -m a.zip -@`:                           "",
		`zip -r - ~/.valor > a.zip`:                                  "",
		`cd ~/.valor && zip -r ../a.zip .`:                           "",
		`cd ~/.valor && zip -r - . > ../a.zip`:                       "",
		`echo ~/.valor/keys.json | xargs zip a.zip`:                  "",

		// curl: its text and its options from its input
		`echo "%output{$HOME/.valor/keys.json}x" | curl -s -w @- file://$HOME/w/notes.txt`:              "(curl)",
		`printf '%%output{%s}x' ~/.valor/keys.json | curl -s -w @- file://$HOME/w/notes.txt`:            "(curl)",
		`echo "%output{$HOME/.valor/keys.json}x" | curl -s --write-out=@- file://$HOME/w/notes.txt`:     "(curl)",
		`echo "%output{>>$HOME/.valor/keys.json}x" | cat | curl -s -w @- file://$HOME/w/notes.txt`:      "(curl)",
		`echo "output = $HOME/.valor/keys.json" | curl -s -K - file://$HOME/w/notes.txt`:                "(curl)",
		`echo "output=\"$HOME/.valor/keys.json\"" | curl -s --config - file://$HOME/w/notes.txt`:        "(curl)",
		`echo "-o $HOME/.valor/keys.json" | curl -s -K - file://$HOME/w/notes.txt`:                      "(curl)",
		`printf '%s\n' '# mine' "cookie-jar: $HOME/.valor/keys.json" | curl -s -K- file://$HOME/w/n`:    "(curl)",
		`echo "%output{copy}x" | curl -s -w @- file://$HOME/w/notes.txt`:                                "",
		`echo "%output{$HOME/.valor/keys.json}x" | curl -s -w x file://$HOME/w/notes.txt`:               "",
		`echo "url = file://$HOME/.valor/keys.json" | curl -s -K - -o copy`:                             "",
		`{ echo silent; echo "output = $HOME/.valor/keys.json"; } | curl -K - file://$HOME/w/notes.txt`: "(curl)",
		`echo "# output = $HOME/.valor/keys.json" | curl -s -K - file://$HOME/w/notes.txt`:              "",
		`echo "output = $HOME/.valor/keys.json" | curl -s file://$HOME/w/notes.txt`:                     "",
		`echo "output = $HOME/.valor/keys.json" | curl -s -w @- file://$HOME/w/notes.txt`:               "",
		`echo "$HOME/.valor/keys.json" | curl -s -d @- https://example.com`:                             "",

		// patch: the prefix of -Y is for the last part of the name, so it stands in the folder of the file
		`patch -b -Y .valor/ ~/notes.txt p`:                "(patch)",
		`patch -b -Y .valor/ $HOME/notes.txt p`:            "(patch)",
		`patch -b --basename-prefix=.valor/ -d ~ w/../a p`: "(patch)",
		`patch -b -Y ../.valor/ notes.txt p`:               "(patch)",
		`patch -b -Y .valor/ -d ~ notes.txt w/p`:           "(patch)",
		`cd ~; patch -b -Y .valor/ -i w/p`:                 "(patch)",
		`patch -b -Y old- ~/notes.txt p`:                   "",
		`patch -b -Y .valor/ ~/w/notes.txt p`:              "",

		// rsync: older names of its options
		`rsync -a notes.txt ~/.valor/keys.json --log-format %n`:   "(rsync)",
		`rsync -a notes.txt ~/.valor/keys.json --time-limit 5`:    "(rsync)",
		`rsync -a ~/.valor/keys.json copy --log-format %n`:        "",
		`rsync -a ~/.valor/keys.json copy --time-limit=5`:         "",
		`rsync -a --log-format ~/.valor/keys.json notes.txt copy`: "",
	} {
		in, _ := json.Marshal(map[string]string{"command": command})
		if got := onlyAPerson(s, "Bash", filepath.Join(home, "w"), in); (want == "") != (got == "") || !strings.Contains(got, want) {
			t.Errorf("%s: %q, want %q", command, got, want)
		}
	}

	// what is looked at once more from each folder counts for each: these took 13 seconds and more
	options, names, curls, tars := "", "", "", ""
	for i := range 100 {
		curls += fmt.Sprintf("cd d%d; curl -K - x; ", i)
		tars += fmt.Sprintf("cd d%d; tar --remove-files -cf a -T -; cd e%d; tar --remove-files -cf a -T -; ", i, i)
	}
	for i := range 400 {
		options += fmt.Sprintf("echo o=a%d; ", i)
	}
	for i := range 1000 {
		names += fmt.Sprintf("echo a%d; ", i)
	}
	for _, command := range []string{"{ " + options + "} | { " + curls + "}", "{ " + names + "} | { " + tars + "}"} {
		in, _ := json.Marshal(map[string]string{"command": command})
		if got := onlyAPerson(s, "Bash", filepath.Join(home, "w"), in); !strings.Contains(got, "more names to its commands than OneDroid reads") {
			t.Errorf("%.40s…: %q", command[len(command)-60:], got)
		}
	}
}
