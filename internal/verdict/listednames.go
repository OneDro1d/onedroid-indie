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

// zipLists are the options of zip that take every word up to the next option, or up to an @, and zipValues those that take one word.
var (
	zipLists  = []string{"-x", "-i", "-R", "--exclude", "--include"}
	zipValues = []string{"-b", "-t", "-tt", "-n", "-P", "-s", "-TT", "-UN", "-Z", "-ds", "--temp-path", "--from-date", "--before-date", "--suffixes",
		"--password", "--split-size", "--unzip-command", "--unicode", "--compression-method", "--dot-size"}
)

// zipJoined are the letters behind which the rest of an option of zip is a value, as in -Pmine.
const zipJoined = "binPstxOZ"

// zipped are the files that zip writes, those that it takes away once they are in its archive (-m), and whether with everything below. fed: it
// takes away those that its input names, too.
func zipped(words []string) (hit, taken []string, deep, fed bool) {
	var names []string
	moves, listing := false, false
	for i := 0; i < len(words); i++ {
		w := words[i]
		long := strings.HasPrefix(w, "--")
		switch {
		case w == "@" && listing:
			listing = false
		case w == "-" || w[:min(len(w), 1)] != "-":
			if !listing {
				names = append(names, w)
			}
		case slices.Contains(zipLists, w):
			listing = true
		case slices.Contains(zipValues, w):
			listing = false
			i++
		case w == "-O" || w == "-lf" || w == "--logfile-path" || long && len(w) > 3 && strings.HasPrefix("--output-file", w):
			if listing = false; i+1 < len(words) {
				hit = append(hit, words[i+1])
			}
			i++
		default:
			listing = false
			moves = moves || w == "--move" || hasLetter(w, zipJoined, "m")
			deep = deep || w == "--recurse-paths" || hasLetter(w, zipJoined, "r")
			fed = fed || w == "--names-stdin" || hasLetter(w, zipJoined, "@")
		}
	}
	if len(names) > 0 && names[0] != "-" {
		hit = append(hit, names[0])
	}
	if !moves || len(names) == 0 {
		return hit, nil, false, false
	}
	return hit, names[1:], deep, fed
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
