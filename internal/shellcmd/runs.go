// SPDX-License-Identifier: Apache-2.0

package shellcmd

import (
	"regexp"
	"slices"
	"strings"
)

// given is where a command stands: the words of the earlier commands of its pipeline, whether it gets their output as arguments
// (behind xargs), the assignments in front of the command that starts it, how deep it is nested, its Cmd.Then, By and Grows, and
// whether the words that come at the end of the text come to it.
type given struct {
	pipe   [][]string
	fed    bool
	assign []string
	depth  int
	then   bool
	by     *Options
	grows  bool
	last   bool
}

// starters start the program that their arguments name. The number is how many plain words stand in front of it, as the time
// of timeout does.
var starters = map[string]int{"time": 0, "gtime": 0, "timeout": 1, "gtimeout": 1, "nice": 0, "ionice": 0, "env": 0, "genv": 0, "xargs": 0, "gxargs": 0,
	"parallel": 0, "sudo": 0, "doas": 0, "command": 0, "builtin": 0, "exec": 0, "nohup": 0, "stdbuf": 0, "setsid": 0, "chrt": 1, "taskset": 1, "flock": 1,
	"script": 1, "su": 1, "runuser": 0, "caffeinate": 0, "arch": 0, "chroot": 1, "unshare": 0, "nsenter": 0, "strace": 0, "ltrace": 0, "prlimit": 0,
	"systemd-run": 0, "unbuffer": 0, "busybox": 0, "toybox": 0, "repeat": 1, "watch": 0, "-": 0}

// reRunsFd is the option of fd that starts a program, also in a group of short ones.
var reRunsFd = regexp.MustCompile(`^(?:--exec(?:-batch)?|-[A-Za-z]*[xX])$`)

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
		case reSets.MatchString(w):
			g.assign = append(g.assign[:len(g.assign):len(g.assign)], w)
			words = words[1:]
		case w == "coproc" && len(words) > 2 && words[2] == "{", w == "function" && len(words) > 1: // with a name
			words = words[2:]
		case before[w] && w != "time": // time has options
			g.then = g.then && w != "!" && w != "coproc"
			words = words[1:]
		default:
			break strip
		}
	}
	if len(words) == 0 && len(g.assign) == 0 {
		if !g.then {
			r.ends()
		}
		return
	}
	c := Cmd{Words: program(words), Assign: g.assign, Then: g.then, By: g.by, Grows: g.grows}
	if len(words) > 0 && (g.grows || c.PutIn() >= 0) { // in a text for a shell only a command with a place gets the names
		c.Fed = r.names(g, words...)
	}
	if !g.fed { // xargs and parallel read it themselves
		c.In = g.pipe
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
		g.grows = false // its text stays as it is, and the words are $0, $1 ...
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
	case name == "zip":
		for i, w := range args {
			text, joined := strings.CutPrefix(w, "--unzip-command=")
			if at := strings.Index(w, "TT"); at > 0 && w[0] == '-' && w[1] != '-' {
				text, joined = strings.TrimPrefix(w[at+2:], "="), at+2 < len(w)
			} else if !joined && w != "--unzip-command" {
				continue
			}
			if !joined && i+1 < len(args) {
				text = args[i+1]
			}
			g.grows = false
			r.forAnyShell(text, given{depth: g.depth, by: g.by, assign: g.assign})
		}
	case name == "find" || name == "gfind" || name == "fd" || name == "fdfind":
		outer, fd := g.grows, name[1] == 'd'
		g.by, g.grows = g.by.and(name, nil), false
		for i := 0; i < len(args); i++ {
			switch w := args[i]; {
			case w == "-exec" || w == "-execdir" || w == "-ok" || w == "-okdir", fd && reRunsFd.MatchString(w):
				from := i + 1
				for i++; i < len(args) && args[i] != ";" && args[i] != "+"; i++ {
				}
				g.grows = fd && (outer || g.by.ends(args[from:i]))
				r.run(args[from:i], g)
			}
		}
	default:
		if plain, ok := starters[name]; ok {
			r.started(name, args, plain, g)
		}
	}
}

// names are the commands that print the names put into these words: those in front of it in its own pipe, when xargs or parallel
// starts it, and those that name something for the whole text it stands in, when the words have a place of that text.
func (r *reader) names(g given, words ...string) [][]string {
	own := g.fed && len(g.pipe) > 0
	if len(r.fed) == 0 || !(g.last && g.grows) && !placed(words, r.by) {
		if own {
			return g.pipe
		}
		return nil
	}
	if !own {
		return r.fed
	}
	r.words += len(r.fed) + len(g.pipe)
	return slices.Concat(r.fed, g.pipe)
}

// placed: a name can be put into one of these words by one of the programs whose options these are, or by a shell.
func placed(words []string, by *Options) bool {
	places := append(by.marks(), "$")
	return slices.ContainsFunc(words, func(w string) bool { return containsAny(w, places) })
}

// PutIn is which argument of the command is the first with a place where xargs, parallel, find or a shell puts a word in, -1
// for none. Only what Given lists as started by one of them has such places.
func (c Cmd) PutIn() int {
	if c.By == nil {
		return -1
	}
	places := append(c.By.marks(), "$") // the $1 of a text for a shell
	return slices.IndexFunc(c.Words[1:], func(w string) bool { return containsAny(w, places) })
}

// reTaken are places that parallel always has, and fd too, and rePlainPlace those that another -I takes back. Any other brace is a
// letter to them: { true; }, {a,b}, ${x}. xargs has only the place that its options name.
var (
	reTaken      = regexp.MustCompile(`(?s)\{(?:(?:-?\d+)?(?:\.|//?|/\.)|\d*[#%]|=.*=)\}`)
	rePlainPlace = regexp.MustCompile(`\{(?:-?\d+)?\}`)
	reOwnPlace   = regexp.MustCompile(`(?s)^-[0krtpxoqmuvX]*([IJi])(.*)$`)
)

// reNoValue are options of xargs and parallel that take no value, so the word behind them is not one.
var reNoValue = regexp.MustCompile(`^-(?:[0krtqmXp]+|[jnPL]\d+|-will-cite|-keep-order|-bar|-null|-no-run-if-empty|-verbose)$`)

// reCount is the value of an option like -j and -n.
var reCount = regexp.MustCompile(`^\d+%?$`)

// takes: the starter that comes last is sure to put a name into w, so it adds none at the end.
func (o *Options) takes(w string) bool {
	return containsAny(w, o.sure) || !o.xargs && (o.has(w) || !slices.ContainsFunc(o.sure, func(p string) bool { return p != "{}" }) && rePlainPlace.MatchString(w))
}

// AtEnd: the names in Fed come behind the words of the command.
func (c Cmd) AtEnd() bool {
	return c.Grows && len(c.Fed) > 0
}

// reOwnValue is a variable whose value the shell has of its own: no name was put into it.
var reOwnValue = regexp.MustCompile(`^\$\{?(?:HOME|PWD|TMPDIR)\b`)

// reLastPart are the places in which parallel puts the last part of a name, without its folder: {/}, {/.} and {2/}.
var reLastPart = regexp.MustCompile(`\{-?\d*/\.?\}`)

// Places are the places of a command for the names in Fed; own are those that -I and the like name.
type Places struct {
	own  []string
	made []madePlace
}

// Places are where the names in Fed are put into the words of the command.
func (c Cmd) Places() Places {
	if c.By == nil {
		return Places{}
	}
	return Places{c.By.own, c.By.made}
}

// holds: one of the places that the options name is in w, where fits says how.
func (p Places) holds(w string, fits func(w, place string) bool) bool {
	return slices.ContainsFunc(p.own, func(m string) bool { return fits(w, m) }) || slices.ContainsFunc(p.made, func(m madePlace) bool { return fits(w, m.from) })
}

// dirname is what the program of that name, and {//} of parallel, make of a name.
func dirname(name string) string {
	name = strings.TrimRight(name, "/")
	switch at := strings.LastIndexByte(name, '/'); {
	case at > 0:
		return name[:at]
	case at == 0 || name == "":
		return "/"
	}
	return "."
}

// Begins: w begins with a place, so one of the names may be the file that it names.
func (p Places) Begins(w string) bool {
	begins := func(m string) bool { return strings.HasPrefix(w, m) }
	if p.holds(w, strings.HasPrefix) {
		return true
	}
	if at := reLastPart.FindStringIndex(w); at != nil && at[0] == 0 || reOwnValue.MatchString(w) {
		return false
	}
	return begins("{") || begins("$")
}

// In: a name is put into w with its folder.
func (p Places) In(w string) bool {
	return p.holds(w, strings.Contains) || strings.ContainsAny(reLastPart.ReplaceAllString(w, ""), "{$")
}

func containsAny(w string, parts []string) bool {
	return slices.ContainsFunc(parts, func(p string) bool { return strings.Contains(w, p) })
}

// Options are what the options of the xargs, parallel and find around a command say of the places where a name is put in. They
// are read once, for a line may have thousands of them and of commands.
type Options struct {
	own   []string // the places that -I and the like may name; only "" when they are too many to tell
	sure  []string // those that the last of these programs is sure to have through its options
	xargs bool     // which is xargs

	made   []madePlace // the places of parallel that its options name in another way
	tags   []string    // how those of the last program begin
	likely []string    // what the last program may have for a place too
	gone   []string    // the places of its own that parallel has no more
	plus   bool        // parallel --plus
	parens *madePlace  // what parallel has instead of {= and =}
	only   bool        // xargs -I: the names come in that place or nowhere
	many   bool        // one command may get two names or more
}

// maxMarks is how many different places a line may name. With more of them every word counts as one.
const maxMarks = 16

// and are these options and those of one more starter, with its name.
func (o *Options) and(name string, options []string) *Options {
	out := &Options{xargs: strings.HasSuffix(name, "xargs")}
	if o != nil {
		out.own, out.made = slices.Clip(o.own), slices.Clip(o.made)
	}
	out.read(options)
	out.many = o != nil || out.several(name, options)
	for i, w := range options {
		mark, long := "", strings.HasPrefix(w, "--")
		at := strings.IndexAny(w, "IJi") // in a group of short options too: -rI X, -0IX. -J is of BSD and macOS
		switch name, value, given := strings.Cut(w, "="); {
		case long && (len(name) < 3 || !strings.HasPrefix("--replace", name)), !long && (at < 1 || w[0] != '-'):
		case long && given: // --replace=X
			mark = value
		case !long && at < len(w)-1:
			mark = w[at+1:]
		case i+1 < len(options):
			mark = options[i+1]
		}
		if mark != "" && !slices.Contains(out.own, mark) && !slices.Contains(out.own, "") {
			if out.own = append(out.own, mark); len(out.own) >= maxMarks {
				out.own = []string{""}
			}
		}
	}
	return out
}

// surePlace is the place that the first of these options names, "" for none. -i and --replace alone name {} for xargs, and for parallel
// the word behind them.
func surePlace(options []string, xargs bool) string {
	alone := func() string {
		if xargs || len(options) < 2 || strings.HasPrefix(options[1], "-") {
			return "{}"
		}
		return options[1]
	}
	if name, value, given := strings.Cut(options[0], "="); len(name) > 2 && strings.HasPrefix("--replace", name) {
		if given {
			return value
		}
		return alone()
	}
	m := reOwnPlace.FindStringSubmatch(options[0])
	switch {
	case m == nil:
		return ""
	case m[2] != "":
		return m[2]
	case m[1] == "i":
		return alone()
	case len(options) > 1:
		return options[1]
	}
	return ""
}

// marks are the places of parallel and find, and those that the options name.
func (o *Options) marks() []string {
	if o == nil {
		return []string{"{"}
	}
	out := append([]string{"{"}, o.own...)
	for _, m := range o.made {
		out = append(out, m.from)
	}
	return out
}

// started lists what a starter starts. Which options take a value is not known here: the word behind an option may be its
// value or the program, so both readings are listed.
func (r *reader) started(name string, args []string, plain int, g given) {
	if name == "command" && strings.HasPrefix(args[0], "-") && strings.ContainsAny(args[0], "vV") {
		return // it only says where the program is
	}
	g.fed = g.fed || name == "xargs" || name == "gxargs" || name == "parallel"
	g.then = g.then && (name == "time" || name == "command" || name == "builtin") // for a cd: the others start a process
	g.assign = handedOn(name, args, g.assign)
	if to := slices.IndexFunc(args, isList); name == "parallel" && to >= 0 {
		list := args[to+1:] // as if a pipe brought it
		if slices.ContainsFunc(args[:to], reNamesFile.MatchString) {
			list = args[to:] // the names in the file come first
		}
		g.pipe = append(slices.Clip(g.pipe), append([]string{"echo"}, list...))
	}
	if dirs := folders(name, args); len(dirs) > 0 {
		r.cmds = append(r.cmds, Cmd{Op: "("})
		defer func() { r.cmds = append(r.cmds, Cmd{Op: ")"}) }()
		by := g.by
		if name == "parallel" { // --wd {//}
			by = by.and(name, ownOptions(args))
		}
		for _, d := range dirs {
			c := Cmd{Words: []string{"cd", "--", d}, By: by}
			c.Fed = r.names(g, d)
			r.cmds = append(r.cmds, c)
		}
	}
	option := false
	adds, by, outer := name == "xargs" || name == "gxargs" || name == "parallel", g.by, g.grows // the names of an outer one stay at the end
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
					if args = append(r.split(text), rest...); len(args) > 0 { // the text may have options of env too
						if g.depth++; g.depth > maxNested {
							r.cut = true
							return
						}
						r.started(name, args, plain, g)
					}
					return
				}
			}
			continue
		case reSets.MatchString(w) && name != "parallel" && name != "watch": // these two give their words to a shell
			continue
		case adds && option && (reCount.MatchString(w) || (args[i-1] == "-I" || name == "parallel" && namesPlace(args[i-1])) && (i == 1 || !strings.HasPrefix(args[i-2], "-") || reNoValue.MatchString(args[i-2]))):
			option = false // the value of -I or -j, never the program
			continue
		}
		words, list := args[i:], []string(nil) // of the command, and the list of parallel
		if to := slices.IndexFunc(words, isList); name == "parallel" && to >= 0 {
			words, list = words[:to], words[to:]
		}
		if adds {
			r.words += i
			g.by = by.and(name, args[:i])
			g.grows = outer || g.by.ends(words)
			g.by.many = g.by.many || slices.ContainsFunc(list[min(len(list), 1):], isList) || len(list) > 0 && slices.ContainsFunc(args[:i], reNamesFile.MatchString)
		}
		switch {
		case name == "parallel" && strings.HasPrefix(w, ":::"): // no command: each of the words behind it is one
			next := slices.IndexFunc(list[1:], isList)
			if g.grows = next >= 0; g.grows { // what the lists behind this one name comes behind it
				g.pipe = append(slices.Clip(g.pipe[:len(g.pipe)-1]), append([]string{"echo"}, list[next+2:]...))
			}
			for _, text := range list[1:] {
				if isList(text) {
					g.grows = false
				}
				r.forAnyShell(text, g)
			}
			return
		case name == "parallel":
			text, in := g.by.plain(strings.Join(words, " ")), g
			in.grows = outer || !g.by.takes(text)
			r.forAnyShell(text, in)
			if in.grows && !outer && g.by.may(text) {
				in.grows = false
				r.forAnyShell(text, in)
			}
		case name == "watch":
			r.forAnyShell(strings.Join(args[i:], " "), g)
		}
		r.run(words, g)
		if g.grows && adds && !outer && slices.ContainsFunc(words, g.by.may) { // read both ways: with the names in that place, and at the end
			in := g
			in.grows = false
			r.run(words, in)
		}
		if all := g.by.withList(words, list, g.grows); all != nil {
			in := g
			in.grows = false
			r.run(all, in)
		}
		if option {
			option = false
			continue
		}
		if plain--; plain < 0 {
			return
		}
	}
}

// isList: here a list of parallel begins: :::, ::::, :::+.
func isList(w string) bool { return strings.HasPrefix(w, ":::") }

// reNamesFile are the options of parallel that name a file with a list.
var reNamesFile = regexp.MustCompile(`^(?:-[A-Za-z0-9]*a|--a)`)

// reSeveral are the options with which parallel may put more than one name into a command.
var reSeveral = regexp.MustCompile(`^(?:-[A-Za-z0-9]*[nNXmLlC]|--(?:max-|col|xa))`)

// reLines are the options with which xargs hands over lines, and reTakesWord those that take the next word, whatever it looks like.
var (
	reLines     = regexp.MustCompile(`^(?:-[0rtpxo]*[Ll]|--max-l)`)
	reTakesWord = regexp.MustCompile(`^-[0rtpxo]*[EJ]$`)
)

// oneName: with these options xargs hands over one name at a time. The last count is the one that is taken, and a count of lines is one too.
func oneName(options []string) bool {
	one := false
	for i, w := range options {
		if i > 0 && reTakesWord.MatchString(options[i-1]) {
			continue
		}
		if reLines.MatchString(w) {
			one = false
			continue
		}
		value := ""
		if strings.HasPrefix(w, "--max-a") { // xargs knows a long name by its beginning
			_, value, _ = strings.Cut(w, "=")
		} else if at := strings.IndexByte(w, 'n'); at < 1 || w[0] != '-' || strings.Trim(w[1:at], "0rtpxo") != "" {
			continue
		} else {
			value = w[at+1:]
		}
		if value == "" && i+1 < len(options) {
			value = options[i+1]
		}
		one = value == "1"
	}
	return one
}

// several: with these options a command may get two names or more.
func (o *Options) several(name string, options []string) bool {
	switch {
	case name == "parallel":
		return slices.ContainsFunc(options, reSeveral.MatchString)
	case o.xargs:
		return !o.only && !oneName(options)
	}
	return true
}

// ManyNames: the command may get two names or more of those in Fed.
func (c Cmd) ManyNames() bool { return c.By != nil && c.By.many }

// withList are the words of a command of parallel with the names of its lists in them, all of them where the first place is, for what an
// option or a word like of=FILE in a list says to the program. nil when there is no list, or no place for it.
func (o *Options) withList(words, list []string, grows bool) []string {
	if len(words) == 0 || len(list) == 0 {
		return nil
	}
	names := slices.DeleteFunc(slices.Clone(list), isList)
	var out []string
	put := false
	for _, w := range words {
		switch whole := (Places{o.own, o.made}).Whole(w); {
		case !whole:
			out = append(out, w)
		case !put:
			out, put = append(out, names...), true
		}
	}
	if grows && !put {
		out, put = append(out, names...), true
	}
	if !put {
		return nil
	}
	return out
}

// handedOn are the assignments in front of a starter that its program still gets. One that the starter may set, take back or
// drop is left out: then the value is not known.
func handedOn(name string, args, assign []string) []string {
	switch name {
	case "sudo", "doas", "su", "runuser":
		return nil
	case "env", "genv":
		if slices.ContainsFunc(args, func(a string) bool {
			return a == "-" || strings.HasPrefix(a, "--i") || len(a) > 1 && a[0] == '-' && a[1] != '-' && strings.Contains(a, "i")
		}) {
			return nil
		}
		return slices.DeleteFunc(slices.Clone(assign), func(set string) bool {
			v := set[:strings.IndexAny(set, "=+[")]
			return slices.ContainsFunc(args, func(a string) bool { return strings.Contains(a, v) })
		})
	}
	return assign
}

// folders are the folders that `env -C`, `sudo -D` and `parallel --wd` start their program in.
func folders(name string, args []string) []string {
	if name == "parallel" {
		var out []string
		for i, a := range args {
			switch option, dir, given := strings.Cut(a, "="); {
			case strings.HasPrefix(a, ":::"):
				return out
			case option != "--wd" && option != "--workdir":
			case given:
				out = append(out, dir)
			case i+1 < len(args):
				out = append(out, args[i+1])
			}
		}
		return out
	}
	letter := map[string]byte{"env": 'C', "genv": 'C', "sudo": 'D'}[name]
	if letter == 0 {
		return nil
	}
	var out []string
	for i, a := range args {
		n := strings.IndexByte(a, letter)
		dir, long := strings.CutPrefix(a, "--chdir=")
		switch {
		case long:
			out = append(out, dir)
		case a == "--chdir" || n == len(a)-1 && n > 0 && a[0] == '-' && a[1] != '-':
			if i+1 < len(args) {
				out = append(out, args[i+1])
			}
		case n > 0 && a[0] == '-' && a[1] != '-':
			out = append(out, a[n+1:])
		case a == "--" || a != "" && a[0] != '-' && !reSets.MatchString(a) && (i == 0 || !strings.HasPrefix(args[i-1], "-")):
			return out // the program
		}
	}
	return out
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
	in := &reader{found: r.found, depth: g.depth - 1, plain: plain, by: g.by, grows: g.grows}
	in.fed = r.names(g, text)
	var base [][]string
	if !g.fed { // xargs and parallel read it themselves
		base = g.pipe
	}
	in.again(text, own, base)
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
