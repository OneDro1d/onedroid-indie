// SPDX-License-Identifier: Apache-2.0

package verdict

import (
	"path/filepath"
	"strings"

	"github.com/OneDro1d/onedroid-indie/internal/shellcmd"
)

// ChangesIn is what in a Bash command plainly deletes, moves, writes or closes something in folder: the program's name,
// or "a redirection"; "" when nothing does. cwd is where the command starts, home the person's home folder, and
// folderVar a variable that names folder ("" for none). A script, another program's own writes and a path the shell works
// out in any other way are not seen; the file names that a command writes into a pipe for xargs count as far as the line
// names them. Paths are compared as the system's file names are (shellcmd.FileName).
func ChangesIn(command, cwd, home, folder, folderVar string) string {
	if folder == "" {
		return ""
	}
	folder = shellcmd.FileName(filepath.Clean(folder))
	path := func(dir, w string) string {
		w = strings.ReplaceAll(strings.ReplaceAll(w, `"`, ""), "'", "")
		if home != "" {
			for _, h := range []string{"${HOME}", "$HOME", "~"} {
				if rest, ok := strings.CutPrefix(w, h); ok && (rest == "" || rest[0] == '/') {
					w = home + rest
					break
				}
			}
		}
		if folderVar != "" {
			w = strings.ReplaceAll(strings.ReplaceAll(w, "${"+folderVar+"}", folder), "$"+folderVar, folder)
		}
		switch {
		case w == "":
			return ""
		case filepath.IsAbs(w):
			return shellcmd.FileName(filepath.Clean(w))
		}
		return shellcmd.FileName(filepath.Join(dir, w))
	}
	// in: the path is the folder, or something in it, or a pattern that may name one of the two
	in := func(p string) bool {
		if fixed := strings.IndexAny(p, "*?["); fixed >= 0 {
			if ok, _ := filepath.Match(p, folder); ok {
				return true
			}
			p = filepath.Dir(p[:fixed] + "x")
			return p == folder || strings.HasPrefix(p, folder+"/")
		}
		return p == folder || strings.HasPrefix(p, folder+"/")
	}
	holds := func(p string) bool { // the path is a folder above it, so what happens to the whole of it happens to folder
		return p != "" && strings.HasPrefix(folder, strings.TrimSuffix(p, "/")+"/")
	}

	dirs := []string{cwd}
	dir := cwd
	var outer []string // where the shells around this one stand
	fed := 0           // how many words of this pipe were looked at
	var pipe *string
	cmds, writes, _ := shellcmd.Given(command)
	for _, cmd := range cmds {
		switch {
		case cmd.Op == "(":
			outer = append(outer, dir)
			continue
		case cmd.Op == ")":
			dir, outer = outer[len(outer)-1], outer[:len(outer)-1]
			continue
		case len(cmd.Words) == 0:
			continue
		}
		name := baseName(cmd.Words[0])
		var args []string
		flags := ""
		for _, w := range cmd.Words[1:] {
			if strings.HasPrefix(w, "-") {
				flags += w + " "
			} else {
				args = append(args, w)
			}
		}
		if name == "cd" || name == "pushd" {
			switch {
			case len(args) > 0:
				dir = path(dir, args[0])
			case name == "cd" && !strings.Contains(flags, "- ") && home != "":
				dir = home
			}
			dirs = append(dirs, dir)
			continue
		}
		var hit, whole []string // the paths it changes, and those of them it changes with everything below
		switch name {
		case "rm", "rmdir", "unlink", "shred", "truncate", "tee", "touch":
			hit = args
			if name == "rm" && strings.ContainsAny(flags, "rR") {
				whole = args
			}
		case "mv":
			hit = args
			if len(args) > 1 {
				whole = args[:len(args)-1]
			}
		case "chmod", "chown", "chgrp":
			if len(args) > 1 {
				hit = args[1:]
				if strings.Contains(flags, "R") || strings.Contains(flags, "recursive") {
					whole = hit
				}
			}
		case "cp", "ln", "install", "rsync":
			if len(args) > 1 {
				hit = args[len(args)-1:]
			}
			if to := optionValues(cmd.Words[1:], 't', "target-directory"); len(to) > 0 && name != "rsync" { // rsync -t: times
				hit = to
			}
		case "curl":
			hit = append(optionValues(cmd.Words[1:], 'o', "output"), optionValues(cmd.Words[1:], 0, "output-dir")...)
		case "wget":
			hit = append(optionValues(cmd.Words[1:], 'O', "output-document"), optionValues(cmd.Words[1:], 'P', "directory-prefix")...)
		case "tar":
			if unpacks(cmd.Words[1:]) {
				hit = optionValues(cmd.Words[1:], 'C', "directory")
			}
		case "sed", "perl":
			hit = editedInPlace(cmd.Words)
		case "dd":
			for _, a := range args {
				if f, ok := strings.CutPrefix(a, "of="); ok {
					hit = append(hit, f)
				}
			}
		case "find":
			if findChanges(cmd.Words[1:]) {
				for _, w := range cmd.Words[1:] {
					if strings.HasPrefix(w, "-") {
						break
					}
					hit = append(hit, w)
				}
			}
		}
		if len(cmd.Fed) > 0 && changesNamed[name] {
			if pipe != &cmd.Fed[0] {
				pipe, fed = &cmd.Fed[0], 0
			}
			hit = append(hit[:len(hit):len(hit)], cmd.Fed[min(fed, len(cmd.Fed)):]...)
			fed = len(cmd.Fed)
		}
		for _, a := range hit {
			if in(path(dir, a)) {
				return name
			}
		}
		for _, a := range whole {
			if holds(path(dir, a)) {
				return name
			}
		}
	}
	for _, f := range writes {
		for _, d := range dirs {
			if in(path(d, f)) {
				return "a redirection"
			}
		}
	}
	return ""
}

// changesNamed are the programs that change every file they are given.
var changesNamed = map[string]bool{"rm": true, "rmdir": true, "unlink": true, "shred": true, "truncate": true, "tee": true, "touch": true, "mv": true,
	"chmod": true, "chown": true, "chgrp": true}

// optionValues are the values given to an option: `-t DIR`, `-vt DIR`, `-tDIR`, `--long DIR` and `--long=DIR`. short is 0
// for an option without a short form.
func optionValues(words []string, short byte, long string) []string {
	var out []string
	for i, w := range words {
		next := func() {
			if i+1 < len(words) {
				out = append(out, words[i+1])
			}
		}
		if v, ok := strings.CutPrefix(w, "--"+long+"="); ok {
			out = append(out, v)
			continue
		}
		if w == "--"+long {
			next()
			continue
		}
		if short == 0 || len(w) < 2 || w[0] != '-' || w[1] == '-' {
			continue
		}
		switch at := strings.IndexByte(w, short); {
		case at == len(w)-1:
			next()
		case at == 1:
			out = append(out, w[2:])
		}
	}
	return out
}

// unpacks: these arguments have tar write files out of an archive.
func unpacks(words []string) bool {
	for i, w := range words {
		switch {
		case w == "--extract" || w == "--get":
			return true
		case strings.HasPrefix(w, "--"):
		case i == 0 || strings.HasPrefix(w, "-"): // the first word needs no dash
			if strings.Contains(w, "x") {
				return true
			}
		}
	}
	return false
}

// findChanges: find deletes or writes something, or runs a program that is not known to only read.
func findChanges(words []string) bool {
	for i := 0; i < len(words); i++ {
		switch w := words[i]; {
		case w == "-delete" || strings.HasPrefix(w, "-fprint") || w == "-fls":
			return true
		case w == "-exec" || w == "-execdir" || w == "-ok" || w == "-okdir":
			var run []string
			for i++; i < len(words) && !strings.HasSuffix(words[i], ";") && words[i] != "+"; i++ {
				run = append(run, words[i])
			}
			if len(run) == 0 || !readOnlyCommand(run) {
				return true
			}
		}
	}
	return false
}
