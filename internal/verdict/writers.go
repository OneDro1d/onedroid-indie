// SPDX-License-Identifier: Apache-2.0

package verdict

import (
	"path/filepath"
	"slices"
	"strings"
)

// writes are the paths that one of these programs writes to: touch, truncate, sort, split, patch and unzip.
func writes(program string, words []string) (hit []string) {
	names, values := given(program, words)
	switch program {
	case "touch", "truncate": // the file behind -r is only read
		return names
	case "sort":
		return values["output"]
	case "split":
		switch {
		case len(values["filter"]) > 0:
			return nil
		case len(names) < 2:
			return []string{"xaa"}
		}
		return []string{names[1] + "aa"} // the names of its files only begin with this
	case "patch":
		for _, w := range words {
			if w == "--dry-run" || w == "--check" || w == "-C" {
				return nil
			}
		}
		dir := "."
		if to := values["directory"]; len(to) > 0 {
			dir = to[len(to)-1]
		}
		var files []string
		switch {
		case len(values["output"]) > 0:
			files = values["output"]
		case len(names) > 0:
			files = names[:1]
		default: // the patch says which
			hit = []string{dir}
		}
		for _, f := range slices.Concat(files, values["reject-file"]) {
			if f == "-" {
				continue
			}
			hit = append(hit, inFolder(dir, f))
		}
		for _, before := range values["prefix"] { // of the names of its backups
			hit = append(hit, inFolder(dir, before+"x"))
		}
		for _, before := range values["basename-prefix"] { // of the last part of such a name
			if hit = append(hit, inFolder(dir, before+"x")); len(files) > 0 {
				hit = append(hit, inFolder(dir, filepath.Join(filepath.Dir(files[len(files)-1]), before+"x")))
			}
		}
		return hit
	case "unzip":
		if hit = values["folder"]; len(hit) == 0 {
			hit = []string{"."}
		}
		if slices.ContainsFunc(words, func(w string) bool { return hasLetter(w, "dP", "lptvzZ") }) {
			return nil
		}
		return hit
	}
	return nil
}

// inFolder is what this name is for a program that works in dir.
func inFolder(dir, name string) string {
	if from := strings.TrimLeft(name, `"'`); dir == "." || from != "" && strings.Contains("/~$", from[:1]) {
		return name
	}
	return filepath.Join(dir, name)
}

// textFiles are the files that curl's text for its output (-w) names.
func textFiles(words []string) (out []string) {
	for _, text := range optionValues(words, 'w', "write-out") {
		for _, part := range strings.Split(text, "%output{")[1:] {
			f, _, _ := strings.Cut(part, "}")
			out = append(out, strings.TrimPrefix(f, ">>"))
		}
	}
	return out
}

// packers are the programs that put a packed file, or an unpacked one, beside the file they are given or in its place.
var packers = map[string]bool{"gzip": true, "gunzip": true, "pigz": true, "unpigz": true, "compress": true, "uncompress": true, "bzip2": true, "bunzip2": true,
	"xz": true, "unxz": true, "lzma": true, "unlzma": true, "zstd": true, "unzstd": true}

// packed are the files that a packer changes or makes among these names, and whether it takes folders with everything below.
func packed(words, names []string) (hit []string, deep bool) {
	const valued = "SFCTMDo"                                   // letters that take a value
	if to := optionValues(words, 'o', "output"); len(to) > 0 { // zstd
		return to, false
	}
	for _, w := range words {
		if w == "--" {
			break
		}
		for _, long := range []string{"--stdout", "--to-stdout", "--test", "--list"} {
			if len(w) > 3 && strings.HasPrefix(long, w) {
				return nil, false
			}
		}
		if hasLetter(w, valued, "ctl") {
			return nil, false
		}
		deep = deep || hasLetter(w, valued, "r") || w == "--recursive"
	}
	return names, deep
}

// hasLetter: this word is a group of letters with one of these before any that takes a value.
func hasLetter(w, valued, letters string) bool {
	if len(w) < 2 || w[0] != '-' || w[1] == '-' {
		return false
	}
	if at := strings.IndexAny(w, valued); at >= 0 {
		w = w[:at]
	}
	return strings.ContainsAny(w, letters)
}

// modeWord: chmod is given what to take away as an option, as in -w or -w,u-r, so its first name is a file.
func modeWord(w string) bool {
	return len(w) > 1 && w[0] == '-' && w[1] != '-' && strings.Trim(w[1:], "rwxXstugoa,+-=") == ""
}

// foundLists are the files that find writes its list to.
func foundLists(words []string) (out []string) {
	for i, w := range words[:max(len(words)-1, 0)] {
		if w == "-fprint" || w == "-fprint0" || w == "-fprintf" || w == "-fls" {
			out = append(out, words[i+1])
		}
	}
	return out
}
