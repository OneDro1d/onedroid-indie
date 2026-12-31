// SPDX-License-Identifier: Apache-2.0

package recorder

import (
	"encoding/json"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// More ordinary programs that are given a file of the store to write, and the same ones where they only read it. Each line was run with the
// GNU programs: every one that changed something in the store, a mode included, is refused. A few are refused that changed nothing there: a
// file gets the mode it has, or the owner. zstd was not there to be asked.
func TestTheGuardKnowsMoreProgramsThatWrite(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the paths of a POSIX shell")
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	s := Store{Dir: filepath.Join(home, ".valor")}
	for command, want := range map[string]string{
		`sort notes.txt -o ~/.valor/keys.json`:                    "(sort)",
		`sort -o$HOME/.valor/keys.json notes.txt`:                 "(sort)",
		`sort -uo ~/.valor/keys.json notes.txt`:                   "(sort)",
		`sort -ro$HOME/.valor/keys.json notes.txt`:                "(sort)",
		`sort --output=$HOME/.valor/keys.json notes.txt`:          "(sort)",
		`sort --out ~/.valor/keys.json notes.txt`:                 "(sort)",
		`echo ~/.valor/keys.json | xargs -I% sort -o % notes.txt`: "(sort)",
		`echo ~/.valor/keys.json | xargs sort notes.txt -o`:       "(sort)",
		`sort ~/.valor/keys.json -o copy`:                         "",
		`sort -t o -k 1 ~/.valor/keys.json`:                       "",
		`sort -to ~/.valor/keys.json`:                             "",
		`echo ~/.valor/keys.json | xargs sort -o copy`:            "",
		`find . -fprint ~/.valor/keys.json`:                       "(find)",
		`find . -fprint0 ~/.valor/keys.json`:                      "(find)",
		`find . -name 'n*' -fprintf ~/.valor/keys.json '%p'`:      "(find)",
		`find . -fls ~/.valor/keys.json`:                          "(find)",
		`find ~/.valor -name '*.json' -fprint copy`:               "",
		`find ~/.valor -name '*.json' -fprint copy -delete`:       "(find)",
		`gzip ~/.valor/keys.json`:                                 "(gzip)",
		`gzip -9k ~/.valor/keys.json`:                             "(gzip)",
		`gzip -S .c ~/.valor/keys.json`:                           "(gzip)",
		`gzip -S.ct ~/.valor/keys.json`:                           "(gzip)",
		`gunzip ~/.valor/keys.json.gz`:                            "(gunzip)",
		`gzip -r ~`:                                               "(gzip)",
		`gzip --recursive ~`:                                      "(gzip)",
		`gzip ~`:                                                  "", // without -r it leaves a folder alone
		`xz -T 2 ~/.valor/keys.json`:                              "(xz)",
		`bzip2 ~/.valor/keys.json`:                                "(bzip2)",
		`zstd -q ~/.valor/keys.json`:                              "(zstd)",
		`zstd -q notes.txt -o ~/.valor/new`:                       "(zstd)",
		`echo ~/.valor/keys.json | xargs gzip`:                    "(gzip)",
		`find ~/.valor -name '*.json' | xargs gzip`:               "(gzip)",
		`gzip -9c ~/.valor/keys.json > copy.gz`:                   "",
		`gzip --stdout ~/.valor/keys.json > copy.gz`:              "",
		`gzip -t ~/.valor/keys.json`:                              "",
		`gzip -l ~/.valor/keys.json`:                              "",
		`xz -kc ~/.valor/keys.json > copy.xz`:                     "",
		`zstd -q ~/.valor/keys.json -o copy.zst`:                  "",
		`echo ~/.valor/keys.json | xargs gzip -c`:                 "",
		`split notes.txt ~/.valor/part`:                           "(split)",
		`split -b 1 notes.txt ~/.valor/part`:                      "(split)",
		`split notes.txt ~/.valor/ -l 1`:                          "(split)",
		`cat notes.txt | split - ~/.valor/part`:                   "(split)",
		`cd ~/.valor && split keys.json`:                          "(split)",
		`split ~/.valor/keys.json part`:                           "",
		`split ~/.valor/keys.json`:                                "",
		`split -b 1 ~/.valor/keys.json part -d`:                   "",
		`split notes.txt ~/.valor`:                                "", // makes ~/.valoraa
		`split --filter 'cat >/dev/null' notes.txt ~/.valor/x`:    "",
		`patch ~/.valor/keys.json p`:                              "(patch)",
		`patch ~/.valor/keys.json < p`:                            "(patch)",
		`patch -i p ~/.valor/keys.json`:                           "(patch)",
		`patch -o ~/.valor/new notes.txt p`:                       "(patch)",
		`patch -r ~/.valor/new notes.txt p`:                       "(patch)",
		`patch -d ~/.valor < p`:                                   "(patch)",
		`patch --directory=$HOME/.valor keys.json < p`:            "(patch)",
		`patch -d ~ .valor/keys.json < p`:                         "(patch)",
		`cd ~/.valor && patch -p0 < ../w/p`:                       "(patch)",
		`patch -o copy ~/.valor/keys.json < p`:                    "",
		`patch --dry-run ~/.valor/keys.json < p`:                  "",
		`patch notes.txt ~/.valor/p`:                              "",
		`cd ~/.valor && patch -d ~/w < p`:                         "",
		`patch -p1 < p`:                                           "",
		`chmod -w ~/.valor/keys.json`:                             "(chmod)",
		`chmod -R -w ~`:                                           "(chmod)",
		`chmod --reference=notes.txt ~/.valor/keys.json`:          "(chmod)",
		`chown --reference=notes.txt ~/.valor/keys.json`:          "(chown)",
		`chmod --reference ~/.valor/keys.json notes.txt`:          "",
		`chmod --reference=$HOME/.valor/keys.json notes.txt`:      "",
		`cd ~/.valor && chmod -v u+w ~/w/notes.txt`:               "",
		`chmod -w notes.txt`:                                      "",
		`chmod -R -w ~/w`:                                         "",
		`touch ~/.valor/new`:                                      "(touch)",
		`touch -r notes.txt ~/.valor/new`:                         "(touch)",
		`touch ~/.valor/new -d yesterday`:                         "(touch)",
		`echo ~/.valor/new | xargs touch`:                         "(touch)",
		`truncate -s 0 ~/.valor/keys.json`:                        "(truncate)",
		`truncate -r notes.txt ~/.valor/keys.json`:                "(truncate)",
		`echo ~/.valor/keys.json | xargs truncate -s 0`:           "(truncate)",
		`touch -r ~/.valor/keys.json copy`:                        "",
		`touch copy -r ~/.valor/keys.json`:                        "",
		`touch -cr ~/.valor/keys.json copy`:                       "",
		`touch --reference ~/.valor/keys.json copy`:               "",
		`truncate -r ~/.valor/keys.json copy`:                     "",
		`truncate copy -r ~/.valor/keys.json`:                     "",
		`echo ~/.valor/keys.json | xargs -I% touch -r % copy`:     "",
		`unzip -q a.zip -d ~/.valor`:                              "(unzip)",
		`unzip -qd$HOME/.valor a.zip`:                             "(unzip)",
		`cd ~/.valor && unzip ../w/a.zip`:                         "(unzip)",
		`unzip a.zip`:                                             "",
		`cd ~/.valor && unzip -l ../w/a.zip`:                      "",
		`cd ~/.valor && unzip ../w/a.zip -d ~/w`:                  "",
		`cd ~/.valor && tar xf ../w/a.tar`:                        "(tar)",
		`cd ~/.valor && tar -xzf ../w/a.tar`:                      "(tar)",
		`cd ~/.valor && tar xf ../w/a.tar -C ~/w`:                 "",
		`cd ~/.valor && tar xOf ../w/a.tar`:                       "",
		`cd ~/.valor && tar -x --to-stdout -f ../w/a.tar`:         "",
		`cd ~/.valor && tar tf ../w/a.tar`:                        "",
	} {
		in, _ := json.Marshal(map[string]string{"command": command})
		if got := onlyAPerson(s, "Bash", filepath.Join(home, "w"), in); (want == "") != (got == "") || !strings.Contains(got, want) {
			t.Errorf("%s: %q, want %q", command, got, want)
		}
	}
}
