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
// out in any other way are not seen.
func ChangesIn(command, cwd, home, folder, folderVar string) string {
	if folder == "" {
		return ""
	}
	folder = filepath.Clean(folder)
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
			return filepath.Clean(w)
		}
		return filepath.Join(dir, w)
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
	for _, cmd := range shellcmd.ParseLenient(command) {
		if cmd.Never != "" || len(cmd.Words) == 0 {
			continue
		}
		if len(cmd.Words) == 2 && cmd.Words[0] == "cd" {
			dir = path(dir, cmd.Words[1])
			dirs = append(dirs, dir)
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
		var hit, whole []string // the paths it changes, and those of them it changes with everything below
		switch name {
		case "rm", "rmdir", "unlink", "shred", "truncate", "tee":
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
		case "sed", "perl":
			hit = editedInPlace(cmd.Words)
		case "dd":
			for _, a := range args {
				if f, ok := strings.CutPrefix(a, "of="); ok {
					hit = append(hit, f)
				}
			}
		case "find":
			if strings.Contains(flags, "-delete") || strings.Contains(flags, "-exec") || strings.Contains(flags, "-ok") {
				for _, w := range cmd.Words[1:] {
					if strings.HasPrefix(w, "-") {
						break
					}
					hit = append(hit, w)
				}
			}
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
	for _, f := range shellcmd.WritesTo(command) {
		for _, d := range dirs {
			if in(path(d, f)) {
				return "a redirection"
			}
		}
	}
	return ""
}
