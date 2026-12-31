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

// ends: this program adds its names at the end of these words, the command that it starts: none of them has its place.
func (o *Options) ends(words []string) bool {
	return !o.only && !slices.ContainsFunc(words, o.takes)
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
