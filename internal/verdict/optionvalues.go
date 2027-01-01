// SPDX-License-Identifier: Apache-2.0

package verdict

import (
	"slices"
	"strings"
)

// option is one that takes a value: its letter, 0 for none, and its long name.
type option struct {
	letter byte
	long   string
}

// withValue are the options of these programs that take the next word when no value is joined to them, so that word is no name.
var withValue = map[string][]option{
	"cp": {{'S', "suffix"}, {'t', "target-directory"}}, "mv": {{'S', "suffix"}, {'t', "target-directory"}}, "ln": {{'S', "suffix"}, {'t', "target-directory"}},
	"install": {{'S', "suffix"}, {'t', "target-directory"}, {'m', "mode"}, {'o', "owner"}, {'g', "group"}},
	"mkdir":   {{'m', "mode"}}, "mkfifo": {{'m', "mode"}}, "mknod": {{'m', "mode"}},
	"chmod": {{0, "reference"}}, "chown": {{0, "reference"}, {0, "from"}}, "chgrp": {{0, "reference"}},
	"touch": {{'r', "reference"}, {'d', "date"}, {'t', "stamp"}, {'A', "adjust"}, {0, "time"}}, "truncate": {{'r', "reference"}, {'s', "size"}},
	"sort": append([]option{{'o', "output"}, {'k', "key"}, {'t', "field-separator"}, {'S', "buffer-size"}, {'T', "temporary-directory"}},
		longOnly("batch-size", "compress-program", "files0-from", "parallel", "random-source")...),
	"split": {{'a', "suffix-length"}, {'b', "bytes"}, {'C', "line-bytes"}, {'l', "lines"}, {'n', "number"}, {'t', "separator"}, {0, "additional-suffix"}, {0, "filter"}},
	"patch": append([]option{{'o', "output"}, {'r', "reject-file"}, {'d', "directory"}, {'i', "input"}, {'p', "strip"}, {'F', "fuzz"}, {'D', "ifdef"},
		{'V', "version-control"}, {'B', "prefix"}, {'Y', "basename-prefix"}, {'z', "suffix"}, {'g', "get"}}, longOnly("quoting-style", "reject-format", "read-only")...),
	"unzip": {{'d', "folder"}, {'P', "password"}}, // it has no long names
	"tar": append([]option{{'b', "blocking-factor"}, {'C', "directory"}, {'f', "file"}, {'F', "info-script"}, {'g', "listed-incremental"}, {'H', "format"},
		{'I', "use-compress-program"}, {'K', "starting-file"}, {'L', "tape-length"}, {'N', "newer"}, {'T', "files-from"}, {'V', "label"}, {'X', "exclude-from"}},
		longOnly("add-file", "exclude", "exclude-tag", "exclude-ignore", "group", "owner", "mode", "mtime", "index-file", "level", "newer-mtime", "owner-map",
			"group-map", "pax-option", "record-size", "rmt-command", "rsh-command", "sort", "strip-components", "suffix", "transform", "volno-file", "xform")...),
	"rsync": append([]option{{'B', "block-size"}, {'e', "rsh"}, {'f', "filter"}, {'M', "remote-option"}, {'T', "temp-dir"}, {'@', "modify-window"}},
		longOnly("info", "debug", "stderr", "backup-dir", "suffix", "chmod", "checksum-choice", "cc", "rsync-path", "max-delete", "max-size", "min-size", "max-alloc",
			"partial-dir", "usermap", "groupmap", "chown", "timeout", "contimeout", "compare-dest", "copy-dest", "link-dest", "compress-choice", "zc", "compress-level",
			"zl", "skip-compress", "exclude", "exclude-from", "include", "include-from", "files-from", "copy-as", "address", "port", "sockopts", "outbuf", "out-format",
			"log-file", "log-file-format", "password-file", "early-input", "bwlimit", "stop-after", "stop-at", "write-batch", "only-write-batch", "read-batch",
			"protocol", "iconv", "checksum-seed", "log-format", "time-limit")...),
}

func longOnly(names ...string) (out []option) {
	for _, n := range names {
		out = append(out, option{0, n})
	}
	return out
}

// given reads what a program of withValue is given as the program does: its names, and by the long name of each option the values it got. A GNU
// program knows a long option by its beginning, rsync does not.
func given(program string, words []string) (names []string, values map[string][]string) {
	values = map[string][]string{}
	inTurn(program, words, func(option, w string) {
		if option == "" {
			names = append(names, w)
		} else {
			values[option] = append(values[option], w)
		}
	})
	return names, values
}

// inTurn calls take with each name, and with each value and the long name of its option, in the order of the line.
func inTurn(program string, words []string, take func(option, w string)) {
	options := withValue[program]
	for i := 0; i < len(words); i++ {
		w := words[i]
		var is func(option) bool
		var value string
		var joined bool
		switch {
		case w == "--":
			for _, name := range words[i+1:] {
				take("", name)
			}
			return
		case strings.HasPrefix(w, "--"):
			var long string
			long, value, joined = strings.Cut(w[2:], "=")
			is = func(o option) bool {
				return o.long == long || program != "rsync" && long != "" && strings.HasPrefix(o.long, long)
			}
		case len(w) > 1 && w[0] == '-':
			at := strings.IndexFunc(w[1:], func(r rune) bool {
				return slices.ContainsFunc(options, func(o option) bool { return o.letter != 0 && rune(o.letter) == r })
			}) + 1
			if at == 0 {
				continue
			}
			value, joined = w[at+1:], at+1 < len(w)
			is = func(o option) bool { return o.letter == w[at] }
		default:
			take("", w)
			continue
		}
		o := slices.IndexFunc(options, is)
		if o < 0 {
			continue
		}
		if !joined {
			if i++; i == len(words) {
				break
			}
			value = words[i]
		}
		take(options[o].long, value)
	}
}

// maxGroup is how many letters of a group are looked at for one that takes a value.
const maxGroup = 16

// optionValues are the values that may be given to an option: `-o F`, `-so F`, `-oF`, `-soF`, `--long F`, `--long=F`, also with the long
// name shortened. letter is 0 for an option without one. Which other letters take a value is not asked, so more than the true one may come.
func optionValues(words []string, letter byte, long string) (out []string) {
	for i, w := range words {
		next := func() {
			if i+1 < len(words) {
				out = append(out, words[i+1])
			}
		}
		if name, value, joined := strings.Cut(w, "="); strings.HasPrefix(w, "--") {
			switch {
			case len(name) == 2 || !strings.HasPrefix("--"+long, name):
			case joined:
				out = append(out, value)
			default:
				next()
			}
			continue
		}
		if letter == 0 || len(w) < 2 || w[0] != '-' {
			continue
		}
		for at := 1; at < min(len(w), maxGroup); at++ {
			switch {
			case w[at] != letter:
			case at == len(w)-1:
				next()
			default:
				out = append(out, w[at+1:])
			}
		}
	}
	return out
}

// writtenFiles are the values of these options, less those that are "-": there the program writes to its output.
func writtenFiles(words []string, options ...option) (out []string) {
	for _, o := range options {
		out = append(out, optionValues(words, o.letter, o.long)...)
	}
	return slices.DeleteFunc(out, func(f string) bool { return f == "-" })
}

// tarValues are the letters of tar that take a value.
const tarValues = "bCfFgHIKLNTVX"

// tarWords are these arguments of tar with a dash at each letter: the first word needs none, and the values of its letters come behind it in turn.
func tarWords(words []string) []string {
	if len(words) == 0 || strings.HasPrefix(words[0], "-") {
		return words
	}
	first, rest := "-", words[1:]
	var out []string
	for _, r := range words[0] {
		switch {
		case !strings.ContainsRune(tarValues, r):
			first += string(r)
		case len(rest) > 0:
			out, rest = append(out, "-"+string(r), rest[0]), rest[1:]
		}
	}
	return slices.Concat([]string{first}, out, rest)
}

// tarTakes are the paths that tar takes away once they are in its archive (--remove-files), for these arguments as tarWords gives them, and the
// lists that name more of them. A name is meant from the folders of the -C before it, one in the other.
func tarTakes(words []string) (out []string, lists []nameList) {
	if !slices.ContainsFunc(words, func(w string) bool { return len(w) > 4 && strings.HasPrefix("--remove-files", w) }) {
		return nil, nil
	}
	dir := "."
	inTurn("tar", words, func(option, w string) {
		switch option {
		case "directory":
			if dir = inFolder(dir, w); len(dir) > maxPath { // there is no such folder
				dir = w
			}
		case "", "add-file":
			out = append(out, inFolder(dir, w))
		case "files-from":
			lists = append(lists, nameList{dir, isInput(w)})
		}
	})
	return out, lists
}

// listOptions are the paths in the options that this command prints into a list for tar, joined to them: -CDIR, --directory=DIR and --add-file=F.
func listOptions(words []string) (out []string) {
	if !printsItself(words) {
		return nil
	}
	names, _ := printsNames(words)
	for _, name := range names {
		if dir, ok := strings.CutPrefix(name, "-C"); ok && dir != "" {
			out = append(out, dir)
		} else if option, value, ok := strings.Cut(name, "="); ok && len(option) > 3 && (strings.HasPrefix("--directory", option) || strings.HasPrefix("--add-file", option)) {
			out = append(out, value)
		}
	}
	return out
}

// packs: these arguments, as tarWords gives them, have tar write to its archive.
func packs(words []string) bool {
	for _, w := range words {
		switch {
		case strings.HasPrefix(w, "--"):
			for _, long := range []string{"--create", "--append", "--update", "--concatenate", "--catenate", "--delete"} {
				if len(w) > 4 && strings.HasPrefix(long, w) {
					return true
				}
			}
		case strings.HasPrefix(w, "-"):
			if at := strings.IndexAny(w, tarValues); at >= 0 {
				w = w[:at]
			}
			if strings.ContainsAny(w, "cruA") {
				return true
			}
		}
	}
	return false
}
