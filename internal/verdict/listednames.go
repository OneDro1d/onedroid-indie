// SPDX-License-Identifier: Apache-2.0

package verdict

import (
	"slices"
	"strings"
)

// nameList is a list of names of files that a program takes away: whether the list comes on its input, else it is a file whose names are not
// known, and the folder that the names are meant from.
type nameList struct {
	dir   string
	input bool
}

// isInput: this name of a file is the input of the program.
func isInput(name string) bool {
	return slices.Contains([]string{"-", "/dev/stdin", "/dev/fd/0", "/proc/self/fd/0"}, name)
}

// printedText is what the echo and printf among these commands of a pipe print.
func printedText(pipe [][]string) string {
	var out strings.Builder
	for _, words := range pipe {
		if len(words) == 0 || out.Len() >= maxFormatted {
			continue
		}
		switch baseName(words[0]) {
		case "echo":
			out.WriteString(strings.Join(printedWords(words), " ") + "\n")
		case "printf":
			out.WriteString(formattedText(words))
		}
	}
	return out.String()
}

// curlWords are these arguments of curl with what it reads from its input among them: a text for its output (-w @-) and its options (-K -).
// looked is how much was looked at for it.
func curlWords(words []string, pipe [][]string) (out []string, looked int) {
	text := slices.ContainsFunc(optionValues(words, 'w', "write-out"), func(v string) bool { return strings.HasPrefix(v, "@") && isInput(v[1:]) })
	config := slices.ContainsFunc(optionValues(words, 'K', "config"), isInput)
	if len(pipe) == 0 || !text && !config {
		return words, 0
	}
	printed := printedText(pipe)
	looked = len(pipe) + 2*len(printed) // each file in it is looked at from each folder
	out = slices.Clip(words)
	if text {
		out = append(out, "-w", printed)
	}
	if !config {
		return out, looked
	}
	for _, line := range strings.Split(printed, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		option, value := line, ""
		if at := strings.IndexAny(line, " \t=:"); at > 0 {
			option, value = line[:at], strings.Trim(line[at:], " \t=:")
		}
		if option[0] != '-' {
			option = "--" + option
		}
		out = append(out, option, value)
		looked += 64 // each option that names a file is looked for among them
	}
	return out, looked
}
