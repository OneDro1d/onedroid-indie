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

// depths are how deep below its paths a find with these tests gives something: from, and down to, -1 for no end. The last of each counts.
func depths(tests []string) (least, most int) {
	most = -1
	for i, w := range tests[:max(len(tests)-1, 0)] {
		if n, err := strconv.Atoi(tests[i+1]); err != nil {
			continue
		} else if w == "-maxdepth" {
			most = n
		} else if w == "-mindepth" {
			least = n
		}
	}
	return least, most
}

// printedRoot is how a find prints what it begins at, in front of what is below it: root as the line has it (~/.. is /home/me/..), or its path at
// when the shell makes something of the word that is not known.
func printedRoot(root, at string) string {
	if root == "" || strings.IndexByte("~$\"'", root[0]) >= 0 {
		return at
	}
	return strings.TrimSuffix(root, "/")
}

// theRoot is the name that the tests of a find see of what it begins at, and how it prints that alone: ~/.. has the name .. and /home/me/ keeps its /.
func theRoot(root, at string) (name, printed string) {
	name, printed = filepath.Base(at), printedRoot(root, at)
	if last := filepath.Base(root); last == "." || last == ".." {
		name = last
	}
	if strings.HasSuffix(root, "/") {
		printed += "/"
	}
	return name, printed
}

// what is asked of a find: what it prints, what it hands to an rm -r or an mv, and what it changes, or hands to a program that may change it.
type asking int

const (
	prints asking = iota
	hands
	changes
)

// givesAbove are the folders above ours that a find with these tests, begun at root whose path is at, prints or hands on, as it prints them: at
// itself, and those on the way down to folder. Of a test that is not known, nothing is asked where the find may only give what it begins at
// (-maxdepth 0); elsewhere it keeps such a folder out.
func givesAbove(tests []string, root, at, folder string, what asking) (out []string) {
	at = strings.TrimSuffix(at, "/")
	down := strings.Split(folder[len(at)+1:], "/")
	least, most := depths(tests)
	alone, late := most == 0, slices.Contains(tests, "-depth")
	if most < 0 || most > len(down)-1 {
		most = len(down) - 1
	}
	for depth := least; depth <= most; depth++ {
		name, printed := theRoot(root, at)
		if depth > 0 {
			name, printed = down[depth-1], printedRoot(root, at)+"/"+strings.Join(down[:depth], "/")
		}
		e := evaluation{tests: tests, name: name, path: printed, kind: "d", alone: alone, late: late, what: what}
		if e.gives() {
			out = append(out, printed)
		}
		if e.pruned {
			break
		}
	}
	return out
}

// givesOurs are the lines with our folder and the files in it that a find with these tests, begun at root above it, may print, hand on or change.
func givesOurs(tests []string, root, at, folder string, files []string, what asking) (out []string) {
	at = strings.TrimSuffix(at, "/")
	begins, rest := printedRoot(root, at), folder[len(at):]
	depth, late := strings.Count(rest, "/"), slices.Contains(tests, "-depth")
	least, most := depths(tests)
	for i := least; i < depth; i++ { // a folder on the way that it does not go into
		path := strings.TrimSuffix(at+strings.Join(strings.SplitAfterN(rest, "/", i+2)[:i+1], ""), "/")
		e := evaluation{tests: tests, name: filepath.Base(path), path: begins + path[len(at):], kind: "d", late: late, what: what}
		if i == 0 {
			e.name, e.path = theRoot(root, at)
		}
		if e.gives(); e.pruned {
			return nil
		}
	}
	for i, f := range append([]string{""}, files...) {
		kind, below := "d", 0
		if i > 0 {
			kind, below, f = "f", 1, "/"+f
		}
		if depth+below < least || most >= 0 && depth+below > most {
			continue
		}
		line := begins + rest + f
		e := evaluation{tests: tests, name: filepath.Base(line), path: line, kind: kind, alone: true, late: late, what: what}
		if e.gives() {
			out = append(out, line)
		}
		if e.pruned && i == 0 {
			break
		}
	}
	return out
}

// answer is what a find makes of its tests for one file.
type answer int

const (
	no answer = iota
	maybe
	yes
	out // a test that is not known, and is taken to keep the file out, with a ! in front of it too
)

func (a answer) passes() bool { return a == maybe || a == yes }

// or is what a -o b comes to, and and is what a -a b does.
func (a answer) or(b answer) answer {
	for _, c := range []answer{yes, maybe, out} {
		if a == c || b == c {
			return c
		}
	}
	return no
}

func (a answer) and(b answer) answer {
	if a.passes() && (!b.passes() || b == maybe) {
		return b
	}
	return a
}

// evaluation goes through the tests of a find for one file, in its order: a, -a b, -o c, ! and ( ), and what one test decides is not asked of the next.
type evaluation struct {
	tests      []string
	i          int
	name, path string // path: as the find prints it
	kind       string // d for a folder, f for a file
	alone      bool   // what is not known may pass
	late       bool   // -depth: what is in a folder comes before it, so -prune keeps nothing out
	what       asking
	given      bool
	pruned     bool // it does not go into this folder
}

// gives: the file comes out of the find.
func (e *evaluation) gives() bool {
	acts := e.what != prints || slices.ContainsFunc(e.tests, func(w string) bool {
		return strings.HasPrefix(w, "-print") || strings.HasPrefix(w, "-exec") || strings.HasPrefix(w, "-ok") || strings.HasPrefix(w, "-fprint") || w == "-ls" || w == "-fls" || w == "-delete"
	})
	for {
		if a := e.list(true); a.passes() && !acts {
			e.given = true
		}
		if e.i++; e.i >= len(e.tests) { // else behind a ) that closes nothing
			return e.given
		}
	}
}

// list reads tests with -o between them. run: the find comes there.
func (e *evaluation) list(run bool) answer {
	a := e.both(run)
	for e.i < len(e.tests) {
		switch e.tests[e.i] {
		case "-o", "-or":
			e.i++
			a = a.or(e.both(run && a != yes))
		case ",":
			e.i++
			a = e.both(run)
		default:
			return a
		}
	}
	return a
}

// both reads tests that all have to pass.
func (e *evaluation) both(run bool) answer {
	a := yes
	for e.i < len(e.tests) {
		switch e.tests[e.i] {
		case "-o", "-or", ",", ")":
			return a
		case "-a", "-and":
			e.i++
			continue
		}
		a = a.and(e.one(run && a.passes()))
	}
	return a
}

// one reads one test, or a list in ( ).
func (e *evaluation) one(run bool) answer {
	not := false
	for e.i < len(e.tests) && (e.tests[e.i] == "!" || e.tests[e.i] == "-not") {
		not = !not
		e.i++
	}
	if e.i >= len(e.tests) {
		return no
	}
	var a answer
	if e.tests[e.i] == "(" {
		e.i++
		a = e.list(run)
		e.i++ // the )
	} else {
		a = e.test(run)
	}
	if not && (a == yes || a == no) {
		return yes - a
	}
	return a
}

// test reads one test or action with its value.
func (e *evaluation) test(run bool) answer {
	w, value := e.tests[e.i], ""
	if e.i++; e.i < len(e.tests) {
		value = e.tests[e.i]
	}
	is := func(passes bool) answer { // of a test with a value
		e.i++
		if passes {
			return yes
		}
		return no
	}
	switch {
	case w == "-maxdepth" || w == "-mindepth" || w == "-fprint" || w == "-fprint0" || w == "-fls" || slices.Contains(findPassesWith, w):
		return is(true)
	case w == "-fprintf":
		e.i++
		return is(true)
	case w == "-print" || w == "-print0":
		e.given = e.given || run && e.what == prints
		return yes
	case w == "-printf":
		e.given = e.given || run && e.what == prints && strings.Contains(value, "%p")
		return is(true)
	case w == "-prune":
		e.pruned = e.pruned || run && !e.late // GNU's find does nothing with a -delete and no -depth
		return yes
	case w == "-delete":
		e.given = e.given || run && e.what == changes
		return yes
	case w == "-empty": // each folder here has something in it, and so has each file
		return no
	case w == "-quit" || w == "-ls" || slices.Contains(findPasses, w):
		return yes
	case w == "-false":
		return no
	case strings.HasPrefix(w, "-exec") || strings.HasPrefix(w, "-ok"):
		command := execWords(e.tests[e.i:])
		e.i += len(command) + 1
		switch {
		case !run:
		case e.what == hands:
			e.given = e.given || takesWhole(command)
		case e.what == changes:
			e.given = e.given || len(command) > 0 && !readOnlyCommand(command)
		default:
			e.given = e.given || len(command) > 1 && slices.Contains(command, "{}") && printsItself(command)
		}
		return maybe // how it ends is not known
	case w == "-type" || w == "-xtype":
		return is(strings.Contains(value, e.kind))
	case w == "-name":
		return is(matchesName(value, e.name))
	case w == "-iname":
		return is(matchesName(strings.ToLower(value), strings.ToLower(e.name)))
	case w == "-path" || w == "-wholename":
		return is(matchesPath(value, e.path))
	case w == "-ipath" || w == "-iwholename":
		return is(matchesPath(strings.ToLower(value), strings.ToLower(e.path)))
	case w == "-regex" || w == "-iregex":
		return is(strings.Trim(value, ".*/^$") == "" || strings.HasSuffix(strings.TrimRight(value, "$*."), e.name))
	case e.alone: // or the value of one
		return maybe
	}
	return out
}

func matchesName(pattern, name string) bool {
	is, _ := filepath.Match(pattern, name)
	return is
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

// rule is which lines a grep gives on.
type rule struct {
	patterns []*regexp.Regexp
	not      bool // -v
	ours     bool // it names our folder in a way that is not worked out: it gives on what stands there
}

func (r *rule) keeps(line string) bool {
	return r.ours || r.not != slices.ContainsFunc(r.patterns, func(p *regexp.Regexp) bool { return p.MatchString(line) })
}

// rePutIn is what the shell works out in a pattern.
var rePutIn = regexp.MustCompile("[$][A-Za-z_{(@*0-9]|`")

// ruleOf is the rule of this grep, nil when it is not known, or for another command. own is the name of our folder.
func ruleOf(words []string, own string) *rule {
	if !leavesOut(words) {
		return nil
	}
	const valued = "efmABCdD"
	program := baseName(words[0])
	var patterns, plain []string
	fixed, extended, anyCase, word, line := program == "fgrep", program == "egrep", false, false, false
	r := &rule{}
	for i := 1; i < len(words); i++ {
		w := words[i]
		long, value, joined := strings.Cut(w, "=")
		switch {
		case w == "--" && i+1 < len(words):
			plain = append(plain, words[i+1])
			i = len(words)
		case long == "--regexp" && joined:
			patterns = append(patterns, value)
		case long == "--file" || long == "--regexp":
			return nil
		case strings.HasPrefix(w, "--"):
			r.not = r.not || strings.HasPrefix(w, "--inv")
			fixed, extended = fixed || w == "--fixed-strings", extended || w == "--extended-regexp" || w == "--perl-regexp"
			anyCase, word, line = anyCase || w == "--ignore-case", word || w == "--word-regexp", line || w == "--line-regexp"
		case len(w) > 1 && w[0] == '-':
			r.not = r.not || hasLetter(w, valued, "v")
			fixed, extended = fixed || hasLetter(w, valued, "F"), extended || hasLetter(w, valued, "EP")
			anyCase, word, line = anyCase || hasLetter(w, valued, "iy"), word || hasLetter(w, valued, "w"), line || hasLetter(w, valued, "x")
			at := strings.IndexAny(w, valued)
			if at < 1 {
				continue
			}
			value := w[at+1:]
			if value == "" && i+1 < len(words) {
				i++
				value = words[i]
			}
			if w[at] == 'f' {
				return nil
			} else if w[at] == 'e' {
				patterns = append(patterns, value)
			}
		default:
			plain = append(plain, w)
		}
	}
	if patterns == nil && len(plain) > 0 {
		patterns = plain[:1]
	}
	if patterns == nil {
		return nil
	}
	for _, p := range patterns {
		if len(p) > 200 || !fixed && strings.Contains(p, "{") || rePutIn.MatchString(p) { // not worked out
			if own = strings.ToLower(strings.TrimLeft(own, ".")); r.not || own == "" || !strings.Contains(strings.ToLower(p), own) {
				return nil
			}
			r.ours = true
			continue
		}
		switch {
		case fixed:
			p = regexp.QuoteMeta(p)
		case !extended:
			p = basicPattern(p)
		}
		switch {
		case line:
			p = "^(?:" + p + ")$"
		case word:
			p = `(?:^|\W)(?:` + p + `)(?:\W|$)`
		}
		if anyCase {
			p = "(?i)" + p
		}
		re, err := regexp.Compile(p)
		if err != nil {
			return nil
		}
		r.patterns = append(r.patterns, re)
	}
	return r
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
