// SPDX-License-Identifier: Apache-2.0

package shellcmd

import "strings"

// given is where a command stands: the words of the earlier commands of its pipeline, whether it gets them as arguments
// (behind xargs), the assignments in front of the command that starts it, and how deep it is nested.
type given struct {
	pipe   []string
	fed    bool
	assign []string
	depth  int
}

// starters start the program that their arguments name. The number is how many plain words stand in front of it, as the time
// of timeout does.
var starters = map[string]int{"time": 0, "gtime": 0, "timeout": 1, "gtimeout": 1, "nice": 0, "ionice": 0, "env": 0, "genv": 0, "xargs": 0, "gxargs": 0,
	"parallel": 0, "sudo": 0, "doas": 0, "command": 0, "builtin": 0, "exec": 0, "nohup": 0, "stdbuf": 0, "setsid": 0, "chrt": 1, "taskset": 1, "flock": 1,
	"script": 1, "su": 1, "runuser": 0, "caffeinate": 0, "arch": 0, "chroot": 1, "unshare": 0, "nsenter": 0, "strace": 0, "ltrace": 0, "prlimit": 0,
	"systemd-run": 0, "unbuffer": 0, "busybox": 0, "toybox": 0, "repeat": 1, "watch": 0, "-": 0}

// textStarters take a command for a shell behind -c.
var textStarters = map[string]bool{"flock": true, "script": true, "su": true, "runuser": true}

// guardShells: true for one that may know less than bash does, so that its text is read both ways.
var guardShells = map[string]bool{"sh": true, "dash": true, "ash": true, "bash": false, "zsh": false, "ksh": false, "mksh": false, "rbash": false, "fish": false,
	"csh": false, "tcsh": false}

// run lists a command, and those that it starts.
func (r *reader) run(words []string, g given) {
	if r.words += len(words); len(r.cmds) > maxRun || r.words > maxWords || g.depth > maxNested {
		r.cut = true
		return
	}
strip:
	for len(words) > 0 {
		switch w := words[0]; {
		case reAssign.MatchString(w):
			g.assign = append(g.assign[:len(g.assign):len(g.assign)], w)
			words = words[1:]
		case w == "coproc" && len(words) > 2 && words[2] == "{", w == "function" && len(words) > 1: // with a name
			words = words[2:]
		case (w == "for" || w == "select") && len(words) > 2 && words[2] == "do":
			words = words[3:]
		case before[w] && w != "time": // time has options
			words = words[1:]
		default:
			break strip
		}
	}
	if len(words) == 0 && len(g.assign) == 0 {
		return
	}
	c := Cmd{Words: program(words), Assign: g.assign}
	if g.fed {
		c.Fed = g.pipe
	}
	r.cmds = append(r.cmds, c)
	if len(words) < 2 {
		return
	}
	name, args := base(c.Words[0]), words[1:]
	g.depth++
	plain, shell := guardShells[name]
	switch {
	case shell:
		if text, ok := shellText(args); ok && plain {
			r.forAnyShell(text, g)
		} else if ok {
			r.forShell(text, g, true, false)
		}
	case name == "eval":
		if args[0] == "--" {
			args = args[1:]
		}
		r.forShell(strings.Join(args, " "), g, false, r.plain)
	case name == "trap":
		if args[0] == "--" {
			args = args[1:]
		}
		if len(args) > 1 {
			r.forShell(args[0], g, true, r.plain)
		}
	case name == "find" || name == "gfind":
		for i := 0; i < len(args); i++ {
			switch args[i] {
			case "-exec", "-execdir", "-ok", "-okdir":
				from := i + 1
				for i++; i < len(args) && args[i] != ";" && args[i] != "+"; i++ {
				}
				r.run(args[from:i], g)
			}
		}
	default:
		if plain, ok := starters[name]; ok {
			r.started(name, args, plain, g)
		}
	}
}

// started lists what a starter starts. Which options take a value is not known here: the word behind an option may be its
// value or the program, so both readings are listed.
func (r *reader) started(name string, args []string, plain int, g given) {
	if name == "command" && strings.HasPrefix(args[0], "-") && strings.ContainsAny(args[0], "vV") {
		return // it only says where the program is
	}
	g.fed = g.fed || name == "xargs" || name == "gxargs" || name == "parallel"
	option := false
	for i, w := range args {
		switch {
		case r.cut:
			return
		case strings.HasPrefix(w, "-") && w != "-":
			option = !strings.Contains(w, "=") && w != "--"
			if textStarters[name] && i+1 < len(args) && (w == "--command" || !strings.HasPrefix(w, "--") && strings.HasSuffix(w, "c")) {
				r.forAnyShell(args[i+1], g)
			}
			if text, ok := strings.CutPrefix(w, "--command="); ok && textStarters[name] {
				r.forAnyShell(text, g)
			}
			if name == "env" || name == "genv" {
				if text, rest, ok := splitOption(args[i:]); ok {
					r.run(append(r.split(text), rest...), g)
					return
				}
			}
			continue
		case reAssign.MatchString(w):
			continue
		}
		if name == "watch" {
			r.forAnyShell(strings.Join(args[i:], " "), g)
		}
		r.run(args[i:], given{pipe: g.pipe, fed: g.fed, assign: g.assign, depth: g.depth})
		if option {
			option = false
			continue
		}
		if plain--; plain < 0 {
			return
		}
	}
}

// forAnyShell reads a text for a shell of its own that is not known, both ways.
func (r *reader) forAnyShell(text string, g given) {
	r.forShell(text, g, true, false)
	r.forShell(text, g, true, true)
}

// forShell reads a text that a program hands to a shell.
func (r *reader) forShell(text string, g given, own, plain bool) {
	if r.words += len(text); r.words > maxWords {
		r.cut = true
		return
	}
	in := &reader{found: r.found, depth: g.depth - 1, plain: plain}
	in.again(text, own)
}

// shellText is the text of `sh -c TEXT`, with any options before and behind the -c.
func shellText(args []string) (string, bool) {
	c := false
	for i := 0; i < len(args); i++ {
		a := args[i]
		switch {
		case a == "--":
			if c && i+1 < len(args) {
				return args[i+1], true
			}
			return "", false
		case a == "--rcfile" || a == "--init-file":
			i++
		case strings.HasPrefix(a, "--") && len(a) > 2:
		case len(a) > 1 && (a[0] == '-' || a[0] == '+'):
			c = c || a[0] == '-' && strings.Contains(a, "c")
			i += strings.Count(a, "o") + strings.Count(a, "O") // each takes a name
		default:
			return a, c
		}
	}
	return "", false
}

// splitOption is the text of `env -S TEXT` and the arguments behind it.
func splitOption(args []string) (text string, rest []string, ok bool) {
	a := args[0]
	if v, is := strings.CutPrefix(a, "--split-string="); is {
		return v, args[1:], true
	}
	if a != "--split-string" {
		n := strings.IndexByte(a, 'S')
		if n < 0 || strings.HasPrefix(a, "--") {
			return "", nil, false
		}
		if n+1 < len(a) {
			return a[n+1:], args[1:], true
		}
	}
	if len(args) < 2 {
		return "", nil, false
	}
	return args[1], args[2:], true
}

// split is a text parted into words, as env -S does it.
func (r *reader) split(text string) []string {
	in := &reader{s: text, found: r.found, depth: r.depth, plain: r.plain}
	var words []string
	for in.i < len(in.s) && !r.cut {
		if strings.IndexByte(" \t\n;&|<>()", in.s[in.i]) >= 0 {
			in.i++
			continue
		}
		w, _ := in.word()
		words = append(words, plainBraces.Replace(w))
	}
	return words
}
