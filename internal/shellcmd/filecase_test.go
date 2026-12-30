// SPDX-License-Identifier: Apache-2.0

package shellcmd

import (
	"slices"
	"strings"
	"testing"
)

func setNoCase(t *testing.T, on bool) {
	was := NamesHaveNoCase
	t.Cleanup(func() { NamesHaveNoCase = was })
	NamesHaveNoCase = on
}

func TestFileNameTakesAllSpellingsForOne(t *testing.T) {
	setNoCase(t, true)
	for in, want := range map[string]string{"/Users/Me/.VALOR": "/users/me/.valor", "/U\u017fers": "/users", "\u212aeys.json": "keys.json", "\u00c9t\u00e9": "\u00e9t\u00e9", "": ""} {
		if got := FileName(in); got != want {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
	}
	setNoCase(t, false)
	if got := FileName("/Users/Me"); got != "/Users/Me" {
		t.Errorf("a system whose names have a case: %q", got)
	}
}

// The short way for plain names gives what the way for all names gives: a letter alone goes the short way, beside a letter
// that is not ASCII the other one.
func TestFileNameIsTheSameTheShortWay(t *testing.T) {
	setNoCase(t, true)
	for c := range 128 {
		one := string(rune(c))
		if short, long := FileName(one), strings.TrimSuffix(FileName(one+"\u00e9"), "\u00e9"); short != long {
			t.Errorf("%q: %q the short way, %q the other", one, short, long)
		}
	}
}

func TestGivenNamesAProgramInOneSpelling(t *testing.T) {
	setNoCase(t, true)
	find := func(line string, words ...string) {
		t.Helper()
		cmds, _ := Given(line)
		if !slices.ContainsFunc(cmds, func(c Cmd) bool { return slices.Equal(c.Words, words) }) {
			t.Errorf("%s: no %q in %+v", line, words, cmds)
		}
	}
	find("RM -R Dir", "rm", "-R", "Dir") // only the program: what it is given keeps its case
	find("/bin/RM x", "/bin/rm", "x")
	find("ENV A=b RM x", "rm", "x")
	find(`BASH -c "RM x"`, "rm", "x")
	find("sudo Env RM x", "rm", "x")
	find("CD /tmp", "CD", "/tmp") // not the shell's cd
	find("/usr/bin/CD /tmp", "/usr/bin/CD", "/tmp")
	if cs := Parse("RM x"); len(cs) != 1 || cs[0].Words[0] != "RM" {
		t.Errorf("the reading for proof changed: %+v", cs)
	}
	setNoCase(t, false)
	find("RM x", "RM", "x")
}
