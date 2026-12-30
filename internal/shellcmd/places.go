// SPDX-License-Identifier: Apache-2.0

package shellcmd

import (
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// madePlace is a place in which parallel puts something that it works out of a name: its beginning, and its end when the text between
// the two is free, as in {= perl =}.
type madePlace struct{ from, to string }

// ownNames are the options with which one of parallel's own places gets another name, and is a letter from then on.
var ownNames = []struct{ option, place string }{{"er", "{.}"}, {"extensionreplace", "{.}"}, {"bnr", "{/}"}, {"basenamereplace", "{/}"}, {"dnr", "{//}"}, {"dirnamereplace", "{//}"},
	{"bner", "{/.}"}, {"basenameextensionreplace", "{/.}"}, {"seqreplace", "{#}"}, {"slotreplace", "{%}"}}

// rePosition is the number of a name in a place of parallel: {2//}, {-1.}.
var rePosition = regexp.MustCompile(`\{-?\d+`)

// reAnyPlace is what --plus makes a place, but for a few.
var reAnyPlace = regexp.MustCompile(`\{[^{}]+\}`)

// read takes in what the options of one starter say of the places that it has: which of them it is sure to have, those it may have too
// (likely), and those of its own that it has no more (gone).
func (o *Options) read(options []string) {
	byI, byi := "", "" // of two -I the last one counts, and -i is another option for parallel
	kept := ""
	for i, w := range options {
		if place := surePlace(options[i:], o.xargs); place != "" {
			m := reOwnPlace.FindStringSubmatch(w)
			if o.xargs || m != nil && m[1] == "I" {
				byI, kept = place, ""
				o.only = o.xargs && (m == nil || m[1] != "J")
			} else {
				byi = place
			}
			continue
		}
		if o.xargs {
			if byI != "" && counts(options[i:]) {
				byI, kept, o.only = "", byI, false // GNU adds the names at the end again, BSD does not
			}
			continue
		}
		o.named(options[i:])
	}
	for _, place := range []string{byI, byi} {
		if place != "" {
			o.sure = append(o.sure, place)
		}
	}
	if kept != "" {
		o.likely = append(o.likely, kept)
	}
}

// counts: with this option xargs hands over so many names or lines at a time, and takes the place of an -I before it back. It does not for
// exactly one name.
func counts(options []string) bool {
	name, value, given := strings.Cut(options[0], "=")
	if strings.HasPrefix(name, "--") {
		if len(name) > 6 && strings.HasPrefix("--max-lines", name) {
			return true
		}
		if len(name) < 7 || !strings.HasPrefix("--max-args", name) {
			return false
		}
	} else {
		at := strings.IndexAny(name, "nLl")
		if at < 1 || name[0] != '-' || strings.Trim(name[1:at], "0rtpxo") != "" {
			return false
		}
		if name[at] != 'n' {
			return true
		}
		value, given = options[0][at+1:], at < len(options[0])-1
	}
	if !given && len(options) > 1 {
		value = options[1]
	}
	n, err := strconv.Atoi(value)
	return err != nil || n != 1
}

// shortFor: the name of a long option may be written so, for GNU programs take any part of its beginning that no other option has.
func shortFor(name, option string) bool {
	return name == option || len(name) > 2 && strings.HasPrefix(option, name)
}

// namesPlace: the word behind this option of parallel is a place.
func namesPlace(w string) bool {
	name, long := strings.CutPrefix(w, "--")
	return long && (name == "rp" || shortFor(name, "rpl") || shortFor(name, "parens") ||
		slices.ContainsFunc(ownNames, func(own struct{ option, place string }) bool { return shortFor(name, own.option) }))
}

// ownOptions are the words in front of the program that a starter starts, as far as that is seen: a word behind an option may be its value.
func ownOptions(args []string) []string {
	for i, a := range args {
		if !strings.HasPrefix(a, "-") && (i == 0 || !strings.HasPrefix(args[i-1], "-")) {
			return args[:i]
		}
	}
	return args
}

// named takes in an option of parallel that names a place in another way than -I does.
func (o *Options) named(options []string) {
	name, value, given := strings.Cut(options[0], "=")
	name, long := strings.CutPrefix(name, "--")
	if !long || len(name) < 2 {
		return
	}
	is := func(option string) bool { return shortFor(name, option) }
	if name == "pl" || is("plus") {
		o.plus = true
		return
	}
	if !given && len(options) > 1 {
		value = options[1]
	}
	if value == "" {
		return
	}
	if is("parens") {
		half := len(value) / 2
		o.parens = &madePlace{value[:half], value[half:]}
		o.make(*o.parens, false)
		return
	}
	if name == "rp" || is("rpl") {
		tag, _, _ := strings.Cut(value, " ")
		if at := strings.IndexByte(tag, '('); at >= 0 { // a part of it is free
			to := ""
			if tag[0] == '{' {
				to = "}"
			}
			o.make(madePlace{tag[:at], to}, false)
		} else if tag != "" {
			o.make(madePlace{tag, ""}, true)
		}
		return
	}
	for _, own := range ownNames {
		if is(own.option) {
			o.gone = append(o.gone, own.place)
			o.make(madePlace{value, ""}, true)
			return
		}
	}
}

// make adds a place. sure: each text with its beginning has it.
func (o *Options) make(p madePlace, sure bool) {
	if !slices.Contains(o.made, p) && !slices.Contains(o.made, madePlace{}) {
		if o.made = append(o.made, p); len(o.made) > maxMarks {
			o.made = []madePlace{{}} // too many to tell: every word counts as one
		}
	}
	if to := &o.likely; len(o.tags)+len(o.likely) <= maxMarks {
		if sure {
			to = &o.tags
		}
		*to = append(*to, p.from)
	}
}

// may: the starter that comes last may put a name into w, though takes does not say so.
func (o *Options) may(w string) bool {
	return !o.takes(w) && (containsAny(w, o.likely) || o.plus && reAnyPlace.MatchString(w))
}

// has: w has a place that parallel always has, or one that an option names in its stead.
func (o *Options) has(w string) bool {
	if containsAny(w, o.tags) {
		return true
	}
	if len(o.gone)+len(o.tags) == 0 {
		return reTaken.MatchString(w)
	}
	plain := rePosition.ReplaceAllString(w, "{")
	return containsAny(plain, o.tags) || slices.ContainsFunc(reTaken.FindAllString(plain, -1), func(place string) bool {
		return !slices.Contains(o.gone, place)
	})
}

// plain is a text for parallel in which nothing of a {= perl =} is left that a shell would read as its own: parallel puts the name in
// before the shell sees the text.
func (o *Options) plain(text string) string {
	m := madePlace{"{=", "=}"}
	if o.parens != nil && o.parens.from != "" {
		text, m = strings.ReplaceAll(text, m.from, "{_="), *o.parens // letters now
	}
	var b strings.Builder
	for {
		at := strings.Index(text, m.from)
		if at < 0 {
			break
		}
		end := strings.Index(text[at+len(m.from):], m.to)
		if end < 0 {
			break
		}
		b.WriteString(text[:at])
		b.WriteString("{=1=}")
		text = text[at+len(m.from)+end+len(m.to):]
	}
	b.WriteString(text)
	return b.String()
}

// maxWorkedOut is how long a word and a name are at most, and maxAround how many folders around a name are listed, when what comes out of
// the two is looked for.
const maxWorkedOut, maxAround = 4096, 128

// worked stands in a word for what is worked out of a name in a way that is not read.
const worked = "\x01"

// Folders are where a cd to w may lead with the name put in. What another program, parallel or the shell works out of the name in a way that
// is not read may be the name itself, a folder around it, or the last part of one of these.
func (p Places) Folders(w, name string) []string {
	if len(w) > maxWorkedOut {
		w = worked
	} else {
		w = p.With(w, name)
	}
	if !strings.Contains(w, worked) {
		return []string{w}
	}
	var out []string
	for _, n := range around(name) {
		out = append(out, strings.ReplaceAll(w, worked, n))
	}
	return out
}

// around are a name, the folders around it, and the last part of each.
func around(name string) []string {
	out := []string{name}
	if len(name) > maxWorkedOut {
		return out
	}
	for n := strings.TrimRight(name, "/"); n != "" && len(out) < maxAround; {
		if at := strings.LastIndexByte(n, '/'); at >= 0 && at < len(n)-1 {
			out = append(out, n[at+1:])
		}
		up := dirname(n)
		out = append(out, up)
		if up == "." || up == "/" {
			break
		}
		n = strings.TrimRight(up, "/")
	}
	return out
}

// With is w with the name put in, and with worked where something else is made of the name.
func (p Places) With(w, name string) string {
	for _, m := range p.made {
		w = m.replace(w, worked)
	}
	for _, m := range p.own {
		if m != "" {
			w = strings.ReplaceAll(w, m, "\x00")
		}
	}
	var b strings.Builder
	for i := 0; i < len(w); {
		end := partEnd(w, i)
		if end == i {
			b.WriteByte(w[i])
			i++
			continue
		}
		b.WriteString(putInto(w[i:end], name))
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
	reItsFolder = regexp.MustCompile(`^(?:\{-?\d*//\}|\$\{\w+%/\*\})$`)
	reItsLast   = regexp.MustCompile(`^(?:\{-?\d*/\}|\$\{\w+##\*/\})$`)
)

// putInto is what one such part is with the name.
func putInto(part, name string) string {
	switch {
	case part == "\x00" || reWholeName.MatchString(part) || part[0] == '{' && rePlainPlace.MatchString(part):
		return name
	case reOwnValue.MatchString(part):
		return part
	case reItsFolder.MatchString(part):
		return dirname(name)
	case reItsLast.MatchString(part):
		return name[strings.LastIndexByte(name, '/')+1:]
	case part[0] == '`' || strings.HasPrefix(part, "$("):
		if !strings.ContainsAny(part, "\x00"+worked+"{") && !strings.Contains(part[1:], "$") {
			return part // no name goes into it
		}
		if m := reDirname.FindStringSubmatch(part); m != nil && m[0] == part {
			if arg := strings.Trim(m[1], `"'`); arg != "" && partEnd(arg, 0) == len(arg) && !strings.HasPrefix(arg, "$(") {
				if arg = putInto(arg, name); arg != worked {
					return dirname(arg)
				}
			}
		}
	}
	return worked
}
