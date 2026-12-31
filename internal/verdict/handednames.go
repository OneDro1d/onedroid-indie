// SPDX-License-Identifier: Apache-2.0

package verdict

import (
	"slices"
	"strconv"
	"strings"
)

// maxFormatted is how many bytes of what a printf prints are worked out.
const maxFormatted = 1 << 20

// formatted are the names that this printf prints when they are not the words it is given: its format puts more around a word than spaces, or
// nothing between two of them. nil when it does not, or for another command.
func formatted(words []string) []string {
	if len(words) < 2 || baseName(words[0]) != "printf" {
		return nil
	}
	args := printedWords(words)
	if len(args) == 0 {
		return nil
	}
	format, _ := unescaped(args[0], false)
	parts := strings.Fields(format)
	if !slices.ContainsFunc(parts, func(w string) bool { return strings.Contains(w, "%") && w != "%s" }) {
		apart := strings.TrimSpace(format) != format // what one turn of the format prints, from the next
		if places := strings.Count(format, "%s"); apart || places == 0 || len(args)-1 <= places {
			return nil
		}
	}
	return strings.Fields(formattedText(words))
}

// joinedNames are the names that two or more of these commands print together, when one does not end its line: { printf %s ~/; echo a; }
// says gives what a printf prints.
func joinedNames(pipe [][]string, says func(words []string) string) (out [][]string) {
	var texts []string // what the commands print that share a line
	size := 0
	ends := func() {
		if len(texts) > 1 {
			out = append(out, strings.Fields(strings.Join(texts, "")))
		}
		texts, size = nil, 0
	}
	for _, words := range pipe {
		if len(words) == 0 {
			continue
		}
		said, open := "", false
		switch baseName(words[0]) {
		case "echo":
			args := words[1:]
			for len(args) > 0 && hasLetter(args[0], "", "n") && strings.Trim(args[0], "-neE") == "" {
				args, open = args[1:], true
			}
			if !open && len(texts) == 0 {
				continue
			}
			said = strings.Join(args, " ")
		case "printf":
			said = says(words)
			if open = said != "" && !strings.ContainsAny(said[len(said)-1:], " \t\n"); !open && len(texts) == 0 {
				continue
			}
		default:
			ends()
			continue
		}
		if size += len(said); size > maxFormatted {
			ends()
			return out
		}
		if texts = append(texts, said); !open {
			ends()
		}
	}
	ends()
	return out
}

// formattedText is what this printf prints, as far as maxFormatted.
func formattedText(words []string) string {
	args := printedWords(words)
	if len(args) == 0 {
		return ""
	}
	format, args := args[0], args[1:]
	next := func() (w string) {
		if len(args) > 0 {
			w, args = args[0], args[1:]
		}
		return w
	}
	var out strings.Builder
	for {
		took := false
		for i := 0; i < len(format) && out.Len() < maxFormatted; i++ {
			switch format[i] {
			case '\\':
				text, n := escape(format[i:], false)
				out.WriteString(text)
				i += n - 1
				continue
			case '%':
			default:
				out.WriteByte(format[i])
				continue
			}
			most, part := -1, false // how much of a word is printed: behind the point
			for i++; i < len(format) && strings.IndexByte("-+ #0123456789.*'hlLjzt", format[i]) >= 0; i++ {
				switch c := format[i]; {
				case c == '.':
					most, part = 0, true
				case c == '*': // the width, or that part, is a word of its own
					took = true
					if n, err := strconv.Atoi(next()); part && err == nil {
						most = n
					}
				case part && c >= '0' && c <= '9':
					most = min(most*10+int(c-'0'), maxFormatted)
				}
			}
			switch {
			case i == len(format):
			case format[i] == '%':
				out.WriteByte('%')
			default:
				took = true
				w, ended := next(), false
				if format[i] == 'b' {
					w, ended = unescaped(w, true)
				}
				if format[i] == 'c' {
					most = 1
				}
				if most >= 0 && most < len(w) && strings.IndexByte("sbc", format[i]) >= 0 {
					w = w[:most]
				}
				if out.WriteString(w); ended {
					return out.String()
				}
			}
		}
		if !took || len(args) == 0 || out.Len() >= maxFormatted {
			return out.String()
		}
	}
}

// unescaped is this text with what its backslashes stand for, and whether a \c ends it. ends: it does, as in a word for %b. In a format it is two
// letters to bash.
func unescaped(s string, ends bool) (text string, ended bool) {
	var out strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] != '\\' {
			out.WriteByte(s[i])
			continue
		}
		if ends && strings.HasPrefix(s[i:], `\c`) {
			return out.String(), true
		}
		text, n := escape(s[i:], ends)
		out.WriteString(text)
		i += n - 1
	}
	return out.String(), false
}

// escape is what the backslash that s begins with stands for, and how long it is. A zero byte ends a name, as a line does. word: it stands in a
// word for %b, where three digits may come behind a \0.
func escape(s string, word bool) (text string, n int) {
	if len(s) < 2 {
		return s, len(s)
	}
	digits, base, most := s[1:], 8, 3
	switch s[1] {
	case 'a', 'b', 'e', 'E', 'f', 'n', 'r', 't', 'v':
		return map[byte]string{'a': "\a", 'b': "\b", 'e': "\x1b", 'E': "\x1b", 'f': "\f", 'n': "\n", 'r': "\r", 't': "\t", 'v': "\v"}[s[1]], 2
	case '\\', '"', '\'':
		return s[1:2], 2
	case '0':
		if word {
			most = 4
		}
	case '1', '2', '3', '4', '5', '6', '7':
	case 'x':
		digits, base, most = s[2:], 16, 2
	case 'u':
		digits, base, most = s[2:], 16, 4
	case 'U':
		digits, base, most = s[2:], 16, 8
	default:
		return s[:2], 2
	}
	value, read := 0, 0
	for ; read < min(len(digits), most); read++ {
		d := strings.Index("0123456789abcdef"[:base], strings.ToLower(digits[read:read+1]))
		if d < 0 {
			break
		}
		value = value*base + d
	}
	n = len(s) - len(digits) + read
	switch {
	case read == 0:
		return s[:2], 2
	case value == 0:
		return "\n", n
	case s[1] == 'u' || s[1] == 'U':
		return string(rune(value)), n
	}
	return string([]byte{byte(value)}), n
}

// printedWords are the words that this echo or printf prints: printf's own -- is none of them, echo prints it.
func printedWords(words []string) []string {
	if len(words) > 1 && words[1] == "--" && baseName(words[0]) == "printf" {
		return words[2:]
	}
	return words[1:]
}

// allButLast are the names that these commands print themselves, in their order, less the one that comes last of all. Where a cat or a grep puts the names
// it is given is not known when more than one command prints some, so then none is left out.
func allButLast(fed [][]string, gives func(roots, find []string) []string) (out []string) {
	known, printers, lines := true, 0, false
	less := len(fed) - 1 // the last grep
	for less >= 0 && (len(fed[less]) == 0 || !leavesOut(fed[less])) {
		less--
	}
	for i, words := range fed {
		if len(words) == 0 {
			continue
		}
		names, find := printsNames(words)
		switch {
		case find != nil: // it may print the paths that it begins at
			if i > less || !goesDeeper(words) {
				out = append(out, gives(names, find)...)
			}
			if printers, lines = printers+1, true; goesDeeper(words) {
				out = append(out, "") // a name that is not known comes behind them
			}
		case apart[baseName(words[0])] && !printsItself(words):
			if name := baseName(words[0]); name == "ls" || name == "fd" || name == "pwd" || name == "du" || name == "stat" {
				out, printers, lines = append(out, ""), printers+1, true
			}
		case rewrites(words):
			out, known, printers, lines = nil, true, 1, false // what it prints is not known
		case turns(words):
			known = known && printers < 2 && !lines
		case printsItself(words):
			printers++
			lines = lines || baseName(words[0]) != "echo" || slices.ContainsFunc(words, func(w string) bool { return strings.Contains(w, `\n`) }) // more than one, or not known how many
			if made := formatted(words); made != nil {
				names = made
			}
			out = append(out, names...)
		case passesOn(words), leavesOut(words):
			known = known && printers < 2
		}
	}
	if len(out) == 0 || !known {
		return out
	}
	return out[:len(out)-1]
}

// leavesOut: this grep gives on some of the lines it gets, as they are.
func leavesOut(words []string) bool {
	switch baseName(words[0]) {
	case "grep", "egrep", "fgrep":
		named, _ := printsNames(words) // of the files it looks into
		return named == nil && !slices.ContainsFunc(words[1:], func(w string) bool {
			return hasLetter(w, "efmABC", "oc") || strings.HasPrefix(w, "--o") || strings.HasPrefix(w, "--cou")
		})
	}
	return false
}

// turns: this command of a pipe may give the lines it gets on in another order.
func turns(words []string) bool {
	switch baseName(words[0]) {
	case "sort", "tac", "shuf":
		return true
	case "tail": // BSD's -r
		return slices.ContainsFunc(words[1:], func(w string) bool { return hasLetter(w, "bcn", "r") })
	}
	return false
}

// passesOn: this command of a pipe prints what it is given.
func passesOn(words []string) bool {
	return len(words) > 0 && (baseName(words[0]) == "cat" || baseName(words[0]) == "tee")
}

// readsFiles: this cat prints a file, and what it is given not before it.
func readsFiles(words []string) bool {
	at := slices.IndexFunc(words, func(w string) bool { return w == "-" || !isOption(w) && w != words[0] })
	return baseName(words[0]) == "cat" && at > 0 && words[at] != "-"
}
