// SPDX-License-Identifier: Apache-2.0

package shellcmd

import (
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

// NamesHaveNoCase: on macOS and Windows RM starts rm, and ~/.VALOR is ~/.valor. A volume can be set up otherwise; there the
// guard takes two folders for one, which refuses too much and lets nothing through.
var NamesHaveNoCase = runtime.GOOS == "darwin" || runtime.GOOS == "windows"

// FileName is a file's name or path in the one spelling that all its spellings share where names have no case.
func FileName(name string) string {
	if !NamesHaveNoCase {
		return name
	}
	if isASCII(name) { // nearly every name, and a long command has very many: the letters below then come to this
		return strings.ToLower(name)
	}
	return strings.Map(func(r rune) rune {
		first := r // of all letters that count as this one: k, K and the Kelvin sign
		for f := unicode.SimpleFold(r); f != r; f = unicode.SimpleFold(f) {
			first = min(first, f)
		}
		return unicode.ToLower(first)
	}, name)
}

func isASCII(s string) bool {
	for i := range len(s) {
		if s[i] >= utf8.RuneSelf {
			return false
		}
	}
	return true
}

// program is a command's words with its program in that spelling. For zsh `=rm` is the rm it finds. The shell looks for its own commands first, and those
// have a case: CD starts a program, which leaves the shell where it is.
func program(words []string) []string {
	if len(words) == 0 {
		return words
	}
	name := FileName(words[0])
	if len(name) > 1 && name[0] == '=' {
		name = name[1:]
	}
	if name == words[0] || slices.Contains([]string{"cd", "pushd", "popd", "eval"}, filepath.Base(name)) {
		return words
	}
	return append([]string{name}, words[1:]...)
}
