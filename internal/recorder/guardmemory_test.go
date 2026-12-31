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

// What the guard remembers of a name holds for one folder and one program only, and a line with too many names says so.
func TestWhatTheGuardRemembersOfANameHoldsForOneFolder(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the paths of a POSIX shell")
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	s := Store{Dir: filepath.Join(home, ".valor")}
	ask := func(command string) string {
		in, _ := json.Marshal(map[string]string{"command": command})
		return onlyAPerson(s, "Bash", "/w", in)
	}
	for command, want := range map[string]string{
		// the same cd with the same name, from two folders
		"parallel 'cd {}; cd ~ && cd {} && rm keys.json' ::: .valor":    "(rm)",
		"parallel 'cd {}; cd /tmp && cd {} && rm keys.json' ::: .valor": "",

		// a place of the outer program is a word like any other for the inner one, which adds its names at the end
		"parallel -I X 'echo ~/.valor/keys.json | xargs cp X' ::: /tmp/a":             "(cp)",
		"parallel --rpl 'X s:a:b:' 'echo ~/.valor/keys.json | xargs cp X' ::: /tmp/a": "(cp)",
		"parallel -I X 'echo ~/.valor/keys.json | xargs cat X' ::: /tmp/a":            "",

		// a folder in backquotes that no name goes into may be the one where the shell stands
		"cd ~ && echo a | xargs env -C `pwd` rm .valor/keys.json": "(rm)",
		"cd ~ && echo a | xargs env -C `pwd` rm notes.txt":        "",
		"cd ~/.valor && echo a | xargs env -C `pwd` rm keys.json": "(rm)",
		"cd /tmp && echo a | xargs env -C `pwd` rm keys.json":     "",
	} {
		if got := ask(command); (want == "") != (got == "") || !strings.Contains(got, want) {
			t.Errorf("%s: %q, want %q", command, got, want)
		}
	}

	text, names := "", ""
	for i := range 4000 {
		text += fmt.Sprintf("cd a%d; rm {}; ", i)
		names += fmt.Sprintf(" ../n%d ../m%d", i, i)
	}
	if got := ask("parallel '" + text + "' :::" + names); !strings.Contains(got, "more names to its commands than OneDroid reads") {
		t.Errorf("too many names: %q", got)
	}
}
