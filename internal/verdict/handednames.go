// SPDX-License-Identifier: Apache-2.0

package verdict

import (
	"slices"
	"strings"
)

// maxFormatted is how many bytes of what a printf prints are worked out.
const maxFormatted = 1 << 20

// formatted are the names that this printf prints when its format puts more around a word than spaces; nil when it does not, or for another command.
func formatted(words []string) []string {
	if len(words) < 2 || baseName(words[0]) != "printf" {
		return nil
	}
	args := printedWords(words)
	if len(args) == 0 || strings.HasPrefix(args[0], "-v") {
		return nil
	}
	format, args := strings.NewReplacer(`\n`, "\n", `\t`, "\t", `\0`, "\n", `\r`, "\r").Replace(args[0]), args[1:]
	if !slices.ContainsFunc(strings.Fields(format), func(w string) bool { return strings.Contains(w, "%") && w != "%s" }) {
		return nil
	}
	var out strings.Builder
	for {
		took := false
		for i := 0; i < len(format) && out.Len() < maxFormatted; i++ {
			if format[i] != '%' {
				out.WriteByte(format[i])
				continue
			}
			for i++; i < len(format) && strings.IndexByte("-+ #0123456789.", format[i]) >= 0; i++ {
			}
			switch {
			case i == len(format):
			case format[i] == '%':
				out.WriteByte('%')
			default:
				took = true
				if len(args) > 0 {
					out.WriteString(args[0])
					args = args[1:]
				}
			}
		}
		if !took || len(args) == 0 || out.Len() >= maxFormatted {
			return strings.Fields(out.String())
		}
	}
}

// printedWords are the words that this echo or printf prints: printf's own -- is none of them, echo prints it.
func printedWords(words []string) []string {
	if len(words) > 1 && words[1] == "--" && baseName(words[0]) == "printf" {
		return words[2:]
	}
	return words[1:]
}

// allButLast are the names that these commands print themselves, in their order, less the one that comes last of all. Where a cat puts the names
// it is given is not known when more than one command prints some, so then none is left out.
func allButLast(fed [][]string) (out []string) {
	known, printers := true, 0
	for _, words := range fed {
		switch {
		case len(words) == 0:
		case rewrites(words):
			out, known, printers = nil, true, 0
		case printsItself(words):
			printers++
			names := formatted(words)
			if names == nil {
				names, _ = printsNames(words)
			}
			out = append(out, names...)
		case passesOn(words):
			known = known && printers < 2
		}
	}
	if len(out) == 0 || !known {
		return out
	}
	return out[:len(out)-1]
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
