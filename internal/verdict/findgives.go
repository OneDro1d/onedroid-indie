// SPDX-License-Identifier: Apache-2.0

package verdict

import (
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/OneDro1d/onedroid-indie/internal/shellcmd"
)

// reFindFront are the options that stand in front of the paths of a find: those of GNU's and those of BSD's.
var reFindFront = regexp.MustCompile(`^-(?:[HLPEXdsx]+|O\d*)$`)

// findParts are the paths that a find with these arguments begins at, none when it names none, and what comes behind them.
func findParts(args []string) (roots, tests []string) {
	for i := 0; i < len(args); i++ {
		switch w := args[i]; {
		case w == "-D": // GNU's, with a word
			i++
		case w == "-f" && i+1 < len(args): // BSD's: a path
			i++
			roots = append(roots, args[i])
		case reFindFront.MatchString(w):
		case strings.HasPrefix(w, "-") || w == "!" || w == "(":
			return roots, args[i:]
		default:
			roots = append(roots, w)
		}
	}
	return roots, nil
}

// findRoots are the paths that find begins at.
func findRoots(args []string) []string {
	if roots, _ := findParts(args); roots != nil {
		return roots
	}
	return []string{"."}
}

// findTests are what a find is asked to look for and to do.
func findTests(args []string) []string {
	_, tests := findParts(args)
	return tests
}

// The tests of find that a folder like the home folder passes, without a value and with one.
var (
	findPasses = []string{"-xdev", "-mount", "-depth", "-d", "-follow", "-daystart", "-noleaf", "-warn", "-nowarn", "-ignore_readdir_race", "-noignore_readdir_race",
		"-readable", "-writable", "-executable", "-true", "-a", "-and", "-H", "-L", "-P"}
	findPassesWith = []string{"-user", "-group", "-uid", "-gid", "-regextype", "-fstype"}
)

// givesAbove: a find with these tests, begun at root whose path is at, gives a folder above ours: at itself, or one on the way down to folder.
// Of a test that is not known, nothing is asked where the find may only give what it begins at (-maxdepth 0); elsewhere it keeps such a folder out.
func givesAbove(tests []string, root, at, folder string) bool {
	at = strings.TrimSuffix(at, "/")
	down := strings.Split(folder[len(at)+1:], "/")
	least, most := 0, len(down)-1
	for i, w := range tests[:max(len(tests)-1, 0)] {
		if n, err := strconv.Atoi(tests[i+1]); err != nil {
			continue
		} else if w == "-maxdepth" {
			most = min(most, n)
		} else if w == "-mindepth" {
			least = max(least, n)
		}
	}
	for depth := least; depth <= most; depth++ {
		name, path := filepath.Base(at), at
		if last := filepath.Base(root); depth == 0 && (last == "." || last == "..") {
			name = last
		}
		if depth > 0 {
			name, path = down[depth-1], at+"/"+strings.Join(down[:depth], "/")
		}
		if givesFolder(tests, name, path, most == 0) {
			return true
		}
	}
	return false
}

// givesFolder: a find with these tests prints this folder, or gives it to what follows them. alone: nothing else can come out of it.
func givesFolder(tests []string, name, path string, alone bool) bool {
	acts, given := false, false // it says itself what it prints; a list of tests joined by -o lets the folder through
	passes, not, prints := true, false, false
	ends := func() {
		given = given || passes && (prints || !acts)
		passes, not, prints = true, false, false
	}
	brackets := slices.Contains(tests, "(")
	for _, w := range tests { // known before the first list, which may be the one that is not printed
		acts = acts || strings.HasPrefix(w, "-print") || strings.HasPrefix(w, "-exec") || strings.HasPrefix(w, "-ok") || strings.HasPrefix(w, "-fprint") ||
			w == "-ls" || w == "-fls" || w == "-delete"
	}
	for i := 0; i < len(tests); i++ {
		value := ""
		if i+1 < len(tests) {
			value = tests[i+1]
		}
		var is bool
		switch w := tests[i]; {
		case w == "-o" || w == "-or" || w == ",":
			ends()
			continue
		case w == "!" || w == "-not":
			not = !not
			continue
		case w == "(":
			continue
		case w == ")":
			not = false
			continue
		case w == "-maxdepth" || w == "-mindepth" || w == "-fprint" || w == "-fprint0" || w == "-fls":
			i++
			continue
		case w == "-fprintf":
			i += 2
			continue
		case w == "-print" || w == "-print0":
			prints = true
			continue
		case w == "-printf":
			i++
			prints = prints || strings.Contains(value, "%p")
			continue
		case w == "-prune" || w == "-quit" || w == "-ls" || w == "-delete":
			continue
		case strings.HasPrefix(w, "-exec") || strings.HasPrefix(w, "-ok"):
			run := execWords(tests[i+1:])
			i += len(run) + 1
			prints = prints || len(run) > 1 && slices.Contains(run, "{}") && printsItself(run)
			continue
		case w == "-type" || w == "-xtype":
			i++
			if is = strings.Contains(value, "d"); !is && !not && brackets { // it may stand behind a list in ( )
				return false
			}
		case w == "-name":
			i++
			is, _ = filepath.Match(value, name)
		case w == "-iname":
			i++
			is, _ = filepath.Match(strings.ToLower(value), strings.ToLower(name))
		case w == "-path" || w == "-wholename":
			i++
			is = matchesPath(value, path)
		case w == "-ipath" || w == "-iwholename":
			i++
			is = matchesPath(strings.ToLower(value), strings.ToLower(path))
		case w == "-regex" || w == "-iregex":
			i++
			is = strings.Trim(value, ".*/^$") == "" || strings.HasSuffix(strings.TrimRight(value, "$*."), name)
		case slices.Contains(findPasses, w):
			is = true
		case slices.Contains(findPassesWith, w):
			i++
			is = true
		case w == "-false":
		default:
			if value != "" && value[0] != '(' && value != "!" && (value[0] != '-' || len(value) > 1 && value[1] >= '0' && value[1] <= '9') {
				i++
			}
			passes, not = passes && alone, false
			continue
		}
		passes, not = passes && is != not, false
	}
	ends()
	return given
}

// matchesPath: path is like this pattern of find's -path, whose * and ? stand for a / too. A pattern with a [ in it is taken to fit.
func matchesPath(pattern, path string) bool {
	if strings.Contains(pattern, "[") {
		return true
	}
	star, from, p, s := -1, 0, 0, 0
	for s < len(path) {
		switch {
		case p < len(pattern) && pattern[p] == '*':
			star, from = p, s
			p++
		case p < len(pattern) && (pattern[p] == '?' || pattern[p] == path[s]):
			p++
			s++
		case star >= 0:
			from++
			p, s = star+1, from
		default:
			return false
		}
	}
	return strings.Trim(pattern[p:], "*") == ""
}

// execWords are the words of the command behind an -exec, up to its end.
func execWords(words []string) []string {
	if end := slices.IndexFunc(words, func(w string) bool { return w == "+" || strings.HasSuffix(w, ";") }); end >= 0 {
		return words[:end]
	}
	return words
}

// handsOn are, for each command of a find that takes away what it is given with everything in it, the tests that stand in front of it.
func handsOn(tests []string) (out [][]string) {
	var depths, before []string
	for i, w := range tests[:max(len(tests)-1, 0)] { // these count wherever they stand
		if w == "-maxdepth" || w == "-mindepth" {
			depths = append(depths, w, tests[i+1])
		}
	}
	for i := 0; i < len(tests); i++ {
		if w := tests[i]; w != "-exec" && w != "-execdir" && w != "-ok" && w != "-okdir" {
			before = append(before, w)
			continue
		}
		run := execWords(tests[i+1:])
		i += len(run) + 1
		if len(out) >= maxHanded || !takesWhole(run) {
			continue
		}
		from, open := len(before), 0 // behind the last -o around it
		for from > 0 && (open > 0 || before[from-1] != "-o" && before[from-1] != "-or" && before[from-1] != ",") {
			switch from--; before[from] {
			case ")":
				open++
			case "(":
				open = max(open-1, 0)
			}
		}
		out = append(out, slices.Concat(depths, before[from:]))
	}
	return out
}

// maxHanded is how many commands of one find are looked at.
const maxHanded = 16

// reWholeName is a word that a find or a shell makes of the name it is given, and of nothing else.
var reWholeName = regexp.MustCompile(`^(?:\{\}|\$[\w@*]+|\$\{\w+\})/?$`)

// takesWhole: this command, run by a find, takes away what it is given with everything in it.
func takesWhole(run []string) bool {
	at := slices.IndexFunc(run, func(w string) bool { return baseName(w) == "rm" || baseName(w) == "mv" })
	if at >= 0 {
		args := run[at+1:]
		if baseName(run[at]) == "rm" {
			return removesFolders(args)
		}
		_, values := given("mv", args)
		return len(args) > 0 && args[len(args)-1] != "{}" || len(values["target-directory"]) > 0
	}
	shell := slices.IndexFunc(run, func(w string) bool { return slices.Contains([]string{"sh", "bash", "zsh", "dash", "ksh"}, baseName(w)) })
	if shell < 0 {
		return false
	}
	args := run[shell+1:]
	text := slices.IndexFunc(args, func(w string) bool { return !strings.HasPrefix(w, "-") })
	if text < 1 || !slices.ContainsFunc(args[:text], func(w string) bool { return hasLetter(w, "", "c") }) {
		return false
	}
	cmds, _ := shellcmd.Given(args[text])
	return slices.ContainsFunc(cmds, func(c shellcmd.Cmd) bool {
		if len(c.Words) == 0 || c.Op == ">" {
			return false
		}
		switch args := c.Words[1:]; baseName(c.Words[0]) {
		case "rm":
			return removesFolders(args) && slices.ContainsFunc(args, reWholeName.MatchString)
		case "mv":
			names, values := given("mv", args)
			if len(values["target-directory"]) == 0 && len(names) > 0 {
				names = names[:len(names)-1]
			}
			return slices.ContainsFunc(names, reWholeName.MatchString)
		}
		return false
	})
}

// removesFolders: these arguments have rm take folders too.
func removesFolders(args []string) bool {
	return slices.ContainsFunc(args, func(w string) bool { return hasLetter(w, "", "rR") || strings.HasPrefix(w, "--r") })
}

// asksFor: this grep asks for lines with the name of folder, so what a find comes to there may be among those it gives on.
func asksFor(words []string, folder string, files func() []string) bool {
	program := baseName(words[0])
	if program != "grep" && program != "egrep" && program != "fgrep" {
		return false
	}
	own := strings.TrimLeft(filepath.Base(folder), ".")
	var patterns, plain []string
	fixed, extended, anyCase := program == "fgrep", program == "egrep", false
	for i := 1; i < len(words); i++ {
		w := words[i]
		if pattern, ok := strings.CutPrefix(w, "--regexp="); ok {
			patterns = append(patterns, pattern)
			continue
		}
		switch {
		case w == "--" && i+1 < len(words):
			plain = append(plain, words[i+1])
			i = len(words)
		case strings.HasPrefix(w, "--inv"), hasLetter(w, "efmABCdD", "v"):
			return false
		case strings.HasPrefix(w, "--"):
			fixed, extended, anyCase = fixed || w == "--fixed-strings", extended || w == "--extended-regexp" || w == "--perl-regexp", anyCase || w == "--ignore-case"
		case len(w) > 1 && w[0] == '-':
			fixed, extended, anyCase = fixed || hasLetter(w, "efmABCdD", "F"), extended || hasLetter(w, "efmABCdD", "EP"), anyCase || hasLetter(w, "efmABCdD", "iy")
			if at := strings.IndexAny(w, "efmABCdD"); at > 0 {
				value := w[at+1:]
				if value == "" && i+1 < len(words) {
					i++
					value = words[i]
				}
				if w[at] == 'e' {
					patterns = append(patterns, value)
				}
			}
		default:
			plain = append(plain, w)
		}
	}
	if patterns == nil && len(plain) > 0 {
		patterns = plain[:1]
	}
	for _, p := range patterns {
		literal := strings.ReplaceAll(p, `\`, "")
		if anyCase {
			literal, own = strings.ToLower(literal), strings.ToLower(own)
		}
		if own == "" || !strings.Contains(literal, own) {
			continue
		}
		if len(p) > 100 || strings.Contains(p, "{") { // not worth working out
			return true
		}
		switch {
		case fixed:
			p = regexp.QuoteMeta(p)
		case !extended:
			p = basicPattern(p)
		}
		if anyCase {
			p = "(?i)" + p
		}
		re, err := regexp.Compile(p)
		if err != nil || re.MatchString(folder) || slices.ContainsFunc(files(), func(f string) bool { return re.MatchString(folder + "/" + f) }) {
			return true
		}
	}
	return false
}

// basicPattern is this pattern of grep as one of grep -E: there the signs that stand for more than themselves have no backslash.
func basicPattern(p string) string {
	var out strings.Builder
	for i := 0; i < len(p); i++ {
		switch {
		case p[i] == '\\' && i+1 < len(p):
			if i++; strings.IndexByte("|+?()", p[i]) < 0 {
				out.WriteByte('\\')
			}
		case strings.IndexByte("|+?()", p[i]) >= 0:
			out.WriteByte('\\')
		}
		out.WriteByte(p[i])
	}
	return out.String()
}
