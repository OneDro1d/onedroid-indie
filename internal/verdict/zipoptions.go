// SPDX-License-Identifier: Apache-2.0

package verdict

import (
	"path"
	"slices"
	"strings"
)

// zipOptions are the options of zip 3.0 by their long names, as its own list (zip -so) gives them.
var zipOptions = map[string]string{"store": "0", "compress-1": "1", "compress-2": "2", "compress-3": "3", "compress-4": "4", "compress-5": "5", "compress-6": "6",
	"compress-7": "7", "compress-8": "8", "compress-9": "9", "adjust-sfx": "A", "temp-path": "b", "entry-comments": "c", "delete": "d", "display-bytes": "db",
	"display-counts": "dc", "display-dots": "dd", "display-globaldots": "dg", "dot-size": "ds", "display-usize": "du", "display-volume": "dv", "no-dir-entries": "D",
	"difference-archive": "DF", "encrypt": "e", "fix": "F", "fixfix": "FF", "fifo": "FI", "filesync": "FS", "freshen": "f", "force-descriptors": "fd", "force-zip64": "fz",
	"grow": "g", "help": "h", "more-help": "h2", "include": "i", "junk-paths": "j", "junk-sfx": "J", "DOS-names": "k", "to-crlf": "l", "from-crlf": "ll",
	"logfile-path": "lf", "log-append": "la", "log-info": "li", "license": "L", "move": "m", "must-match": "MM", "suffixes": "n", "no-wild": "nw", "latest-time": "o",
	"output-file": "O", "paths": "p", "password": "P", "quiet": "q", "recurse-paths": "r", "recurse-patterns": "R", "regex": "RE", "split-size": "s", "split-pause": "sp",
	"split-verbose": "sv", "split-bell": "sb", "show-command": "sc", "show-debug": "sd", "show-files": "sf", "show-options": "so", "show-unicode": "su",
	"show-just-unicode": "sU", "from-date": "t", "before-date": "tt", "test": "T", "unzip-command": "TT", "update": "u", "copy-entries": "U", "unicode": "UN",
	"verbose": "v", "version": "", "wild-stop-dirs": "ws", "exclude": "x", "strip-extra": "X", "symlinks": "y", "archive-comment": "z", "compression-method": "Z",
	"names-stdin": "@"}

// zipPairs are its options of two letters, and zipValued those that take a value.
var (
	zipPairs = func() map[string]bool {
		out := map[string]bool{"mm": true}
		for _, o := range zipOptions {
			out[o] = len(o) == 2
		}
		return out
	}()
	zipValued = map[string]bool{"b": true, "ds": true, "lf": true, "n": true, "O": true, "P": true, "s": true, "t": true, "tt": true, "TT": true, "UN": true, "Z": true}
)

// zipLong is the option that this long name stands for: the whole name, or its beginning where no other option begins so. "" for none.
func zipLong(name string) (option string) {
	if o, ok := zipOptions[name]; ok {
		return o
	}
	found := 0
	for long, o := range zipOptions {
		if strings.HasPrefix(long, name) {
			option, found = o, found+1
		}
	}
	if found != 1 {
		return ""
	}
	return option
}

// inZip calls take with each name that zip is given, and with each option and its value, in the order of the line. An option of two letters comes
// before one of one letter, a value may be joined to its option with or without a =, and -x and -i take every word up to the next option, an @ or a -, which may be their first.
func inZip(words []string, take func(option, w string)) {
	list, first := "", 0 // the option whose list this is, and where that begins
	for i := 0; i < len(words); i++ {
		w := words[i]
		next := func() (value string) {
			if i++; i < len(words) {
				value = words[i]
			}
			return value
		}
		switch {
		case w == "@" && list != "":
			list = ""
			continue
		case w == "-" && (list == "" || i > first): // its output or its input, and the end of a list
			list = ""
			take("", w)
			continue
		case w == "" || w == "-" || w[0] != '-':
			take(list, w)
			continue
		case w == "--":
			for _, name := range words[i+1:] {
				take("", name)
			}
			return
		}
		list = ""
		if long, value, joined := strings.Cut(w, "="); strings.HasPrefix(w, "--") {
			switch o := zipLong(long[2:]); {
			case o == "":
			case zipValued[o] && !joined:
				take(o, next())
			case (o == "x" || o == "i") && !joined:
				list, first = o, i+1
			default:
				take(o, value)
			}
			continue
		}
		for at := 1; at < len(w); {
			o := w[at : at+1]
			if at+1 < len(w) && zipPairs[w[at:at+2]] {
				o = w[at : at+2]
			}
			at += len(o)
			switch rest := strings.TrimPrefix(w[at:], "="); {
			case zipValued[o] && at == len(w):
				take(o, next())
			case zipValued[o]:
				take(o, rest)
				at = len(w)
			case (o == "x" || o == "i") && at == len(w):
				list, first = o, i+1
			case o == "x" || o == "i":
				take(o, rest)
				at = len(w)
			default:
				take(o, "")
			}
		}
	}
}

// zipping is what a zip with these arguments does: the files that it writes, those that it takes away once they are in its archive (-m), and whether
// with everything below. fed: it takes away those that its input names, too. patterns: it takes away the files below where it stands whose names
// are like one of these (-R).
type zipping struct {
	hit, taken, patterns []string
	deep, fed            bool
}

// zipped reads the arguments of zip, and those that its variable (ZIPOPT, ZIP) puts in front of them.
func zipped(words, assigned []string) (z zipping) {
	var given []string
	for _, a := range assigned {
		if name, value, _ := strings.Cut(a, "="); name == "ZIPOPT" || name == "ZIP" {
			given = append(given, strings.Fields(value)...)
		}
	}
	var names, out []string
	is := map[string]bool{}
	inZip(slices.Concat(given, words), func(option, w string) {
		switch is[option] = true; option {
		case "":
			names = append(names, w)
		case "O":
			out = append(out, w)
		case "lf":
			z.hit = append(z.hit, w)
		}
	})
	if is["sf"] || is["su"] || is["sU"] { // it only shows what it would do
		return z
	}
	if z.hit = append(z.hit, out...); len(names) == 0 {
		return z
	}
	archive, names := names[0], names[1:]
	if archive != "-" && len(out) == 0 && !(len(names) == 0 && is["T"] && !slices.ContainsFunc([]string{"@", "d", "F", "FF", "A", "J", "z", "c", "o", "U", "m", "R"}, func(o string) bool { return is[o] })) {
		z.hit = append(z.hit, archive)
	}
	switch {
	case !is["m"] || is["d"] || is["U"]: // with the last two its names are those in the archive
	case is["R"]:
		for _, name := range names {
			z.patterns = append(z.patterns, path.Base(name))
		}
	default:
		z.taken, z.deep, z.fed = names, is["r"], is["@"]
	}
	return z
}
