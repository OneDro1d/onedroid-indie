// SPDX-License-Identifier: Apache-2.0

package shellcmd

import (
	"path"
	"regexp"
	"slices"
	"strings"
)

// What a word comes to when a name is put into it: exactly, where only the name's own text or a program that is known works it out.

// maxWorkedOut is how long a word and a name are at most, maxAround how many folders around a name are listed, and maxInside how deep
// substitutions stand in each other, when what comes out of the two is looked for.
const maxWorkedOut, maxAround, maxInside = 4096, 128, 8

// Worked stands in a word for what is worked out of a name in a way that is not known.
const Worked = "\x01"

const worked = Worked

// putting is a name that is put into words, and where the shell stands then: abs is a path as seen from there.
type putting struct {
	name  string
	abs   func(string) string
	depth int
}

// Folders is what w may be with the name put in. What another program, parallel or the shell works out of the name in a way that is not known
// may be the name itself, a folder around it, or the last part of one of these; exact is false then. abs is a path as seen from where the
// shell stands.
func (p Places) Folders(w, name string, abs func(string) string) (out []string, exact bool) {
	if len(w) > maxWorkedOut || len(name) > maxWorkedOut {
		w = worked
	} else {
		w = p.with(w, putting{name: name, abs: abs})
	}
	if !strings.Contains(w, worked) {
		return []string{w}, true
	}
	for _, n := range around(name, abs) {
		out = append(out, strings.ReplaceAll(w, worked, n))
	}
	return out, false
}

// around are a name, the folders around it, and the last part of each.
func around(name string, abs func(string) string) []string {
	out := []string{name}
	if len(name) > maxWorkedOut {
		return out
	}
	full := strings.TrimRight(name, "/")
	if full != "" {
		full = abs(full)
		out = append(out, full)
	}
	for n := full; n != "" && n != "/" && n != "." && len(out) < maxAround; {
		if at := strings.LastIndexByte(n, '/'); at >= 0 && at < len(n)-1 {
			out = append(out, n[at+1:])
		}
		n = dirname(n)
		out = append(out, n)
	}
	return out
}

// Whole: w is nothing but a place for a whole name.
func (p Places) Whole(w string) bool {
	return slices.Contains(p.own, w) || reWholeName.MatchString(w) || strings.HasPrefix(w, "{") && rePlainPlace.FindString(w) == w
}

// Has: w has a place, also one for the last part of a name.
func (p Places) Has(w string) bool {
	return p.holds(w, strings.Contains) || strings.ContainsAny(w, "{$`")
}

// Literal is w when no name is needed to know it: `$(dirname /a/b)` is /a. ok is false when it is not known, or when w is as it was.
func Literal(w string, abs func(string) string) (known string, ok bool) {
	if len(w) > maxWorkedOut || !strings.Contains(w, "$(") && !strings.Contains(w, "`") {
		return w, false
	}
	known = Places{}.with(w, putting{name: worked, abs: abs})
	return known, known != w && !strings.Contains(known, worked)
}

// with is w with the name put in, and with worked where something is made of the name that is not known.
func (p Places) with(w string, in putting) string {
	for _, m := range p.made {
		w = m.replace(w, worked)
	}
	for _, m := range p.own {
		if m != "" {
			w = strings.ReplaceAll(w, m, "\x00")
		}
	}
	return in.into(w)
}

// into is w with the name put in; the places that options name are zero bytes.
func (in putting) into(w string) string {
	if !strings.ContainsAny(w, "\x00$`{") {
		return w
	}
	var b strings.Builder
	for i := 0; i < len(w); {
		end := partEnd(w, i)
		if end == i {
			b.WriteByte(w[i])
			i++
			continue
		}
		b.WriteString(in.part(w[i:end]))
		i = end
	}
	return b.String()
}

// replace puts by where the place stands in w.
func (m madePlace) replace(w, by string) string {
	if m.from == "" {
		return by
	}
	if m.to == "" {
		return strings.ReplaceAll(w, m.from, by)
	}
	var b strings.Builder
	for {
		at := strings.Index(w, m.from)
		if at < 0 {
			b.WriteString(w)
			return b.String()
		}
		b.WriteString(w[:at])
		b.WriteString(by)
		end := strings.Index(w[at+len(m.from):], m.to)
		if end < 0 {
			return b.String()
		}
		w = w[at+len(m.from)+end+len(m.to):]
	}
}

// partEnd is where the substitution, the variable or the place that begins at i ends; i when none does.
func partEnd(w string, i int) int {
	level := 0
	until := func(open, close byte) int {
		for j := i; j < len(w); j++ {
			switch w[j] {
			case '\\':
				j++
			case open:
				level++
			case close:
				if level--; level == 0 {
					return j + 1
				}
			}
		}
		return len(w)
	}
	switch rest := w[i:]; {
	case rest[0] == 0:
		return i + 1
	case strings.HasPrefix(rest, "$("):
		return until('(', ')')
	case strings.HasPrefix(rest, "${"):
		return until('{', '}')
	case rest[0] == '$':
		return i + len(reVariable.FindString(rest))
	case rest[0] == '`':
		if n := strings.IndexByte(rest[1:], '`'); n >= 0 {
			return i + n + 2
		}
		return len(w)
	case rest[0] == '{':
		return i + len(reBracePlace.FindString(rest))
	}
	return i
}

var (
	reVariable   = regexp.MustCompile(`^\$(?:\w+|[@*])`)
	reBracePlace = regexp.MustCompile(`^\{(?:=[^\x00]*?(?:=\}|$)|[^{}]*\})`)
	// what the shell has of the name itself: $1, ${1}, $@
	reWholeName = regexp.MustCompile(`^\$(?:\d+|[@*]|\{(?:\d+|[@*])\})$`)
	// a part of it: ${1%.*}, ${1##*/}
	reCutName = regexp.MustCompile(`(?s)^\$\{(?:\d+|[@*])(%%?|##?)(.*)\}$`)
	// parallel's own: {//}, {/}, {.}, {/..}, and of --plus {+/}, {%x}, {#x}
	reOwnPart = regexp.MustCompile(`^\{-?\d*(//|\+/|/?\.{0,3})\}$`)
	reOwnCut  = regexp.MustCompile(`(?s)^\{(%%?|##?)([^#%].*)\}$`)
)

// part is what one such part of a word is with the name.
func (in putting) part(part string) string {
	switch {
	case part == "\x00" || reWholeName.MatchString(part) || rePlainPlace.FindString(part) == part:
		return in.name
	case reOwnValue.MatchString(part):
		return part
	case part[0] == '`':
		return in.said(part, strings.ReplaceAll(strings.Trim(part, "`"), "\\", ""))
	case strings.HasPrefix(part, "$("):
		return in.said(part, strings.TrimSuffix(part[2:], ")"))
	}
	if m := reOwnPart.FindStringSubmatch(part); m != nil {
		switch m[1] {
		case "//":
			return dirname(in.name)
		case "+/":
			return cutName(in.name, "%", "/*", true)
		}
		name := in.name
		if strings.HasPrefix(m[1], "/") {
			name = name[strings.LastIndexByte(name, '/')+1:]
		}
		return withoutEndings(name, strings.Count(m[1], "."))
	}
	m := reCutName.FindStringSubmatch(part)
	if m == nil {
		m = reOwnCut.FindStringSubmatch(part)
	}
	if m != nil {
		return cutName(in.name, m[1], m[2], false)
	}
	return worked
}

// withoutEndings is a name without its last n endings, when it has as many.
func withoutEndings(name string, n int) string {
	left := name
	for range n {
		at := strings.LastIndexByte(left, '.')
		if at < 0 || at < strings.LastIndexByte(left, '/') {
			return name
		}
		left = left[:at]
	}
	return left
}

// cutName is a name as ${1%PATTERN} and the like leave it, worked for a pattern that is not read. all: without the pattern nothing is left.
func cutName(name, how, pattern string, all bool) string {
	at := -1
	switch {
	case pattern == "/*" && how == "%":
		at = strings.LastIndexByte(name, '/')
	case pattern == ".*" && how == "%":
		at = strings.LastIndexByte(name, '.')
	case (pattern == ".*" || pattern == "/*") && how == "%%":
		at = strings.IndexByte(name, pattern[0])
	case pattern == "*/" && how == "##":
		return name[strings.LastIndexByte(name, '/')+1:]
	case pattern == "*/" && how == "#":
		return name[strings.IndexByte(name, '/')+1:]
	case strings.ContainsAny(pattern, "*?[\\$`\"'\x00"+worked):
		return worked
	case how[0] == '%':
		return strings.TrimSuffix(name, pattern)
	default:
		return strings.TrimPrefix(name, pattern)
	}
	switch {
	case at >= 0:
		return name[:at]
	case all:
		return ""
	}
	return name
}

// said is what the programs in a substitution print, worked when that is not known and a name may be in it, and the part as it is when none is.
func (in putting) said(part, text string) string {
	if out, ok := in.prints(text); ok {
		return out
	}
	if in.name != worked && !strings.ContainsAny(part, "\x00"+worked+"{") && !strings.Contains(part[1:], "$") {
		return part
	}
	return worked
}

// prints is what the text of a substitution prints, for the few programs that only work out a path.
func (in putting) prints(text string) (string, bool) {
	if in.depth++; in.depth > maxInside {
		return "", false
	}
	all, whole := Given(text)
	var cmds [][]string // those that stand in the text itself
	level := 0
	for _, c := range all {
		switch {
		case c.Op == "(":
			level++
		case c.Op == ")":
			level--
		case level > 0 || c.Op == ">" && slices.Equal(c.Words, []string{"/dev/null"}):
		case c.Op == ">" || len(c.Assign) > 0:
			return "", false
		case len(c.Words) > 0 && c.Words[0] != "command": // what it starts is listed too
			cmds = append(cmds, c.Words)
		}
	}
	if !whole || len(cmds) == 0 || len(cmds) > 2 {
		return "", false
	}
	first, args := cmds[0], []string(nil)
	flags := ""
	for i, w := range first[1:] {
		if w == "--" {
			args = append(args, first[i+2:]...)
			break
		}
		if len(w) > 1 && w[0] == '-' && (len(args) == 0 || path.Base(first[0]) != "basename") { // behind the name it is the ending
			flags += w + " "
			continue
		}
		args = append(args, w)
	}
	for i := range args {
		if args[i] = in.into(args[i]); strings.Contains(args[i], worked) || strings.ContainsAny(args[i], "*?[") {
			return "", false
		}
	}
	name := path.Base(first[0])
	if len(cmds) == 2 {
		if name == "cd" && len(args) == 1 && cmds[1][0] == "pwd" && strings.Contains(text, "&&") != strings.Contains(text, ";") {
			return in.abs(args[0]), true
		}
		return "", false
	}
	switch {
	case name == "pwd" && len(args) == 0:
		return in.abs("."), true
	case name == "printf" && len(args) == 2 && (args[0] == "%s" || args[0] == `%s\n`):
		return args[1], true
	case name == "basename" && len(args) == 2 && flags == "":
		return strings.TrimSuffix(lastPart(args[0]), args[1]), true
	case len(args) != 1:
	case name == "dirname" && flags == "":
		return dirname(args[0]), true
	case name == "basename" && flags == "":
		return lastPart(args[0]), true
	case name == "echo" && (flags == "" || flags == "-n "):
		return args[0], true
	case name == "realpath" && !strings.Contains(flags, "="), name == "readlink" && flags != "" && !strings.Contains(flags, "="):
		return in.abs(args[0]), true
	}
	return "", false
}

// lastPart is what basename prints of a name.
func lastPart(name string) string {
	name = strings.TrimRight(name, "/")
	return name[strings.LastIndexByte(name, '/')+1:]
}
