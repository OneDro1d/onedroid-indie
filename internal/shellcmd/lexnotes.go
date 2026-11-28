// SPDX-License-Identifier: Apache-2.0

package shellcmd

import (
	"strings"
	"unicode"
)

// The matcher is an allowlist, and it reaches the tokenizer too: text the tokenizer does not fully understand makes
// the whole script unproven, never plain.

func lexUnproven(what string) string {
	return unproven("the command line holds " + what + ", which this matcher does not read the way the shell does")
}

// dollarForms reports `$'…'` / `$"…"` outside any quote and `${…}` outside single quotes.
func dollarForms(s string) (quoted, expansion bool) {
	rs := []rune(s)
	var state rune
	wordStart := true
	for i := 0; i < len(rs); i++ {
		r := rs[i]
		next := rune(0)
		if i+1 < len(rs) {
			next = rs[i+1]
		}
		switch state {
		case '\'':
			if r == '\'' {
				state = 0
			}
			continue
		case '"':
			switch {
			case r == '\\':
				i++
			case r == '"':
				state = 0
			case r == '$' && next == '{':
				expansion = true
			}
			continue
		}
		switch {
		case r == '\\':
			i++
		case r == '\'' || r == '"':
			state = r
		case r == '$' && (next == '\'' || next == '"'):
			quoted = true
		case r == '$' && next == '{':
			expansion = true
		case r == '#' && wordStart:
			for i+1 < len(rs) && rs[i+1] != '\n' {
				i++
			}
		}
		wordStart = r == ' ' || r == '\t' || r == '\n' || r == ';' || r == '&' || r == '|' || r == '('
	}
	return
}

func oddRune(r rune) bool {
	switch {
	case r == '\n' || r == '\t' || r == '\r':
		return false
	case r < 32 || r == 0x7f:
		return true
	case r > 127:
		return unicode.IsSpace(r) || unicode.IsControl(r) || unicode.Is(unicode.Cf, r)
	}
	return false
}

// lexNotes names what the tokenizer does not understand in a script. orig is the text as given, prepared the text
// after continuation lines are joined and heredoc bodies cut out.
func lexNotes(orig, prepared string) []string {
	var out []string
	if strings.Contains(orig, "\\\n") || strings.Contains(orig, "\\\r\n") {
		out = append(out, lexUnproven("a backslash-newline continuation"))
	}
	for _, r := range prepared {
		if oddRune(r) {
			out = append(out, lexUnproven("a control character or a non-ASCII space (the shell does not split words there)"))
			break
		}
	}
	if q, e := dollarForms(prepared); q || e {
		if q {
			out = append(out, lexUnproven("a $'…' or $\"…\" quote"))
		}
		if e {
			out = append(out, lexUnproven("a ${…} parameter expansion"))
		}
	}
	if !strings.Contains(orig, "\n") {
		for _, m := range reHeredoc.FindAllStringIndex(orig, -1) {
			if m[0] > 0 && orig[m[0]-1] == '<' {
				continue
			}
			out = append(out, unproven("the text has its line breaks folded (the record keeps no line breaks) and holds a heredoc: where the heredoc ends is not known"))
			break
		}
	}
	return out
}

var (
	aliasWords  = map[string]bool{"alias": true, "unalias": true, "shopt": true, "enable": true}
	exportWords = map[string]bool{"export": true, "declare": true, "readonly": true, "typeset": true, "local": true}
)

// scriptNote says why a simple command makes the rest of its script unproven ("" when it does not).
func scriptNote(words, assigns []string) string {
	switch {
	case len(words) == 0 && len(assigns) > 0:
		return lexUnproven("a standalone assignment, which can change what later commands run")
	case len(words) == 0:
		return ""
	case aliasWords[words[0]]:
		return lexUnproven(words[0] + ", which can rename the commands that follow")
	case exportWords[words[0]]:
		return lexUnproven(words[0] + ", which can change what later commands run")
	case words[0] == "set":
		for _, a := range words[1:] {
			if a == "--" {
				return lexUnproven("set --, which changes the positional parameters")
			}
		}
	}
	return ""
}

// noExec: `bash -n` (any short flag holding n, before the script) only checks syntax.
func noExec(words []string) bool {
	if len(words) < 2 || !shells[base(words[0])] {
		return false
	}
	for _, w := range words[1:] {
		if !strings.HasPrefix(w, "-") || strings.HasPrefix(w, "--") {
			return false
		}
		if strings.Contains(w, "n") {
			return true
		}
	}
	return false
}

func addDoubt(list []string, add ...string) []string {
outer:
	for _, a := range add {
		for _, b := range list {
			if a == b {
				continue outer
			}
		}
		list = append(list, a)
	}
	return list
}
