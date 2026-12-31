// SPDX-License-Identifier: Apache-2.0

package recorder

import (
	"encoding/json"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// Files that tar, patch and curl write or take away besides the one they are run for, and options whose value looks like another option. Each line
// was run with the GNU programs. Refused although it changed nothing there: a snapshot file for tar that is none, and a prefix for patch without -b.
func TestTheGuardKnowsWhatElseAProgramWrites(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the paths of a POSIX shell")
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	s := Store{Dir: filepath.Join(home, ".valor")}
	for command, want := range map[string]string{
		// tar that takes away what it packs, and the files tar writes beside its archive
		`tar --remove-files -cf a.tar ~/.valor/keys.json`:                           "(tar)",
		`tar -cf a.tar ~/.valor/keys.json --remove-files`:                           "(tar)",
		`tar cf a.tar --remove-files -C ~/.valor keys.json`:                         "(tar)",
		`tar -cf /tmp/none-1/a.tar --remove-files ~`:                                "(tar)",
		`tar --remove-files -cf a.tar notes.txt`:                                    "",
		`tar -cf a.tar -g ~/.valor/keys.json notes.txt`:                             "(tar)",
		`tar -cf a.tar --listed-incremental=$HOME/.valor/keys.json notes.txt`:       "(tar)",
		`tar -cvf a.tar --index-file=$HOME/.valor/keys.json notes.txt`:              "(tar)",
		`tar cf a.tar notes.txt; tar -tf a.tar --index-file=$HOME/.valor/keys.json`: "(tar)",
		`tar -cf a.tar ~/.valor/keys.json`:                                          "",

		// unzip with a password
		`unzip -oPlist a.zip -d ~/.valor`:          "(unzip)",
		`unzip -Ptest -o a.zip -d ~/.valor`:        "(unzip)",
		`cd ~/.valor && unzip -Pabc -l ../w/a.zip`: "",

		// chmod with a dash first
		`chmod -w,u-r ~/.valor/keys.json`: "(chmod)",
		`chmod -r,g+w ~/.valor/keys.json`: "(chmod)",
		`chmod -w,u-r notes.txt`:          "",

		// patch with a prefix for its backups
		`patch -b -B ~/.valor/ notes.txt p`:   "(patch)",
		`patch -B ~/.valor/ notes.txt p`:      "(patch)",
		`patch --prefix=$HOME/.valor/ -b < p`: "(patch)",
		`patch -b -B old- notes.txt p`:        "",

		// curl's text
		`curl -s -w "%output{$HOME/.valor/keys.json}x" file://$HOME/w/notes.txt`:     "(curl)",
		`curl -s -w "%output{>>$HOME/.valor/keys.json}x" file://$HOME/w/notes.txt`:   "(curl)",
		`curl -s --write-out "a%output{$HOME/.valor/new}x" file://$HOME/w/notes.txt`: "(curl)",
		`curl -s -w "%output{copy}x" file://$HOME/w/notes.txt`:                       "",
		`curl -s -w "%{http_code}" file://$HOME/w/notes.txt`:                         "",

		// rsync with a list as the last word
		`rsync -a notes.txt copy --exclude-from ~/.valor/keys.json`:            "",
		`rsync -a ~/.valor/keys.json copy --exclude-from ~/.valor/prices.json`: "",
		`rsync -a notes.txt ~/.valor/keys.json --exclude-from list`:            "(rsync)",
		`rsync -a notes.txt --exclude x ~/.valor/keys.json`:                    "(rsync)",

		// options that no row held
		`touch -d yesterday ~/.valor/keys.json`:                                                "(touch)",
		`touch -d ~/.valor notes.txt`:                                                          "",
		`truncate -s 0 ~/.valor/keys.json`:                                                     "(truncate)",
		`split -l 1 notes.txt ~/.valor/x`:                                                      "(split)",
		`split -l 1 ~/.valor/keys.json part`:                                                   "",
		`rsync -a --backup --backup-dir=$HOME/.valor/old notes.txt copy`:                       "(rsync)",
		`rsync -a --write-batch=$HOME/.valor/batch notes.txt copy`:                             "(rsync)",
		`curl -s --etag-save ~/.valor/etag https://example.com`:                                "(curl)",
		`wget -q --rejected-log=$HOME/.valor/log https://example.com`:                          "(wget)",
		`gzip -- ~/.valor/keys.json`:                                                           "(gzip)",
		`gzip -- -c ~/.valor/keys.json`:                                                        "(gzip)",
		`patch -d w ~/.valor/keys.json p`:                                                      "(patch)",
		`patch -d . $HOME/.valor/keys.json p`:                                                  "(patch)",
		`pigz ~/.valor/keys.json`:                                                              "(pigz)",
		`pigz -c ~/.valor/keys.json`:                                                           "",
		`patch -Y ../.valor/ -b notes.txt p`:                                                   "(patch)",
		`patch -Y old. -b notes.txt p`:                                                         "",
		`cd ~ && patch -Y .valor/ -b notes.txt p`:                                              "(patch)",
		`tar -cf a.tar --volno-file=$HOME/.valor/new notes.txt`:                                "(tar)",
		`chmod -- -w ~/.valor/keys.json`:                                                       "(chmod)",
		`tar -cf a.tar --remove-files -C ~ -C .valor keys.json`:                                "(tar)",
		`tar -cf a.tar --remove-files notes.txt -C ~/.valor`:                                   "",
		`tar -cf a.tar --remove-files -C ~/.valor -C ../w notes.txt`:                           "",
		`tar -cf a.tar --remove-files -C ~/w -- ../.valor/keys.json`:                           "(tar)",
		`cd ~/.valor && chmod -- u+w ~/w/notes.txt`:                                            "",
		`cd ~/.valor && truncate -s 0 ~/w/notes.txt`:                                           "",
		`patch -b -B ~/.valor notes.txt p`:                                                     "",
		`curl -s -w "%output{copy}a%output{$HOME/.valor/keys.json}x" file://$HOME/w/notes.txt`: "(curl)",

		// a password with the letter d is no folder
		`cd ~/.valor && unzip -Pabcd ../w/a.zip`:                               "(unzip)",
		`tar -cf a.tar --remove-files -C ~/.valor $HOME/w/notes.txt`:           "",
		`echo ~/.valor/keys.json | xargs tar --remove-files -cf a.tar`:         "(tar)",
		`tar -xf a.tar --remove-files`:                                         "",
		`tar --rem -cf a.tar ~/.valor/keys.json`:                               "(tar)",
		`tar -r --remove-files --file a.tar --add-file=$HOME/.valor/keys.json`: "(tar)",
	} {
		in, _ := json.Marshal(map[string]string{"command": command})
		if got := onlyAPerson(s, "Bash", filepath.Join(home, "w"), in); (want == "") != (got == "") || !strings.Contains(got, want) {
			t.Errorf("%s: %q, want %q", command, got, want)
		}
	}
}
