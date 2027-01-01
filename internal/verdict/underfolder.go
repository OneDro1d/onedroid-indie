// SPDX-License-Identifier: Apache-2.0

package verdict

import (
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"

	"github.com/OneDro1d/onedroid-indie/internal/shellcmd"
)

// ChangesIn is what in a Bash command plainly deletes, moves, writes or closes something in folder: the program's name,
// or "a redirection"; "" when nothing does. guessed: it follows only from the names that the line hands to its commands, or from a folder
// that is worked out of one, or it needs a pattern that stands for more than one file. cwd is where the command starts, home the person's home folder, folderVar a
// variable that names folder ("" for none), and files gives names of files in it. A script, another program's own writes and a
// path the shell works out in any other way are not seen; the file names that a command writes into a pipe for xargs count as
// far as the line names them. Paths are compared as the system's file names are (shellcmd.FileName).
//
// Where a `cd` leads is known only for what is joined to it by &&. Anywhere else it may have failed, or run in a shell of its
// own, so the shell may stand in any of the folders until there.
//
// The names that xargs, parallel or a shell puts into a command are looked at once for each command that prints them and each
// folder, however many commands get them. A line that needs more than maxNames of it gets the answer TooManyNames.
func ChangesIn(command, cwd, home, folder, folderVar string, files func() []string) (by string, guessed bool) {
	if folder == "" {
		return "", false
	}
	named := filepath.Clean(folder) // with its letters as they are: find and grep tell them apart on macOS too
	folder = shellcmd.FileName(named)
	files = sync.OnceValue(files)
	// worded is what the shell makes of the word w in the folder dir. spelled is the path that it is from there, with the letters it is written with,
	// and path is the one it is compared by.
	var spelled func(dir, w string) string
	worded := func(dir, w string) string {
		if known, ok := shellcmd.Literal(w, func(w string) string { return spelled(dir, w) }); ok {
			w = known
		}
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
			w = strings.ReplaceAll(strings.ReplaceAll(w, "${"+folderVar+"}", named), "$"+folderVar, named)
		}
		return w
	}
	spelled = func(dir, w string) string {
		switch w = worded(dir, w); {
		case w == "":
			return ""
		case filepath.IsAbs(w):
			return filepath.Clean(w)
		}
		return filepath.Join(dir, w)
	}
	// aboveOurs is the path p, or the folder above ours that it is a pattern of: the shell makes that folder of it (~/../* is the home too).
	aboveOurs := func(p string) string {
		if !strings.ContainsAny(p, "*?[") {
			return p
		}
		return matchedAbove(p, named)
	}
	path := func(dir, w string) string { return shellcmd.FileName(aboveOurs(spelled(dir, w))) }
	// begun is what a find begins at that is given the root a: the root as it prints it, its path, and the path of our folder below it.
	begun := func(d, a string) (root, at, ours string) {
		root, at = worded(d, a), spelled(d, a)
		if p := aboveOurs(at); p != at {
			if i := strings.LastIndexByte(root, '/'); i >= 0 && !strings.ContainsAny(root[:i], "*?[") {
				root, at = root[:i+1]+filepath.Base(p), p
			} else {
				root, at = p, p
			}
		}
		if !shellcmd.NamesHaveNoCase {
			return root, at, folder
		}
		below := named
		for range strings.Count(strings.TrimSuffix(at, "/"), "/") + 1 {
			_, below, _ = strings.Cut(below, "/")
		}
		return root, at, strings.TrimSuffix(at, "/") + "/" + below
	}
	// asGiven are these words with the home folder and ours where the line names them, as the shell gives them to a program.
	asGiven := func(words []string) []string {
		if home == "" || !slices.ContainsFunc(words, func(w string) bool { return strings.ContainsAny(w, "~$") }) {
			return words
		}
		out := make([]string, len(words))
		for i, w := range words {
			if w == "~" || strings.HasPrefix(w, "~/") {
				w = home + w[1:]
			}
			w = strings.ReplaceAll(reHome.ReplaceAllLiteralString(w, home), "${HOME}", home)
			if folderVar != "" {
				w = strings.ReplaceAll(strings.ReplaceAll(w, "${"+folderVar+"}", named), "$"+folderVar, named)
			}
			out[i] = w
		}
		return out
	}
	// in: the path is the folder, or something in it, or a pattern that may name one of the two
	in := func(p string) bool {
		if fixed := strings.IndexAny(p, "*?["); fixed >= 0 {
			if ok, _ := filepath.Match(p, folder); ok {
				return true
			}
			if matchesAbove(p, folder) {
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

	// reaches: a find that begins at one of these roots, above folder, may come to it. A root that stands there again is not looked at again.
	reaches := func(d string, roots, search []string) bool {
		var above []string
		for _, a := range roots {
			if p := path(d, a); holds(p) && !slices.Contains(above, p) {
				if _, at, to := begun(d, a); findReaches(search, at, to, files) {
					return true
				}
				above = append(above, p)
			}
		}
		return false
	}
	// judged is what the names that one command prints are, seen from one folder.
	type judged struct {
		self, below bool     // the folder itself, something in it
		found       bool     // a find begins above it and may come to it
		above       bool     // a folder above it, that is printed itself
		lines       []string // for a find: those folders, as it prints them
	}
	type printed struct {
		by   *string // the first word of the command that prints them
		from string
	}
	type names struct {
		whole     judged   // what those are that name the same file from everywhere
		up, plain []string // the others, with a .. in them and without
		find      []string
		any       bool     // it prints some
		made      []string // what a printf made of them with its format
	}
	known, read, looked := map[printed]judged{}, map[*string]names{}, 0
	// gives are the folders above ours that a find with these tests and roots prints or, hands, gives to an rm -r or an mv.
	gives := func(d string, roots, tests []string, what asking) (out []string) {
		var above []string
		for _, a := range roots {
			looked += 8
			if p := path(d, a); holds(p) && !slices.Contains(above, p) {
				if above = append(above, p); looked+len(tests) > maxNames {
					return out
				}
				looked += (len(tests) + lengths(tests)/16) * (1 + strings.Count(folder[len(p):], "/"))
				root, at, to := begun(d, a)
				out = append(out, givesAbove(tests, root, at, to, what)...)
			}
		}
		return out
	}
	// ours are the lines with our folder, or a file in it, that a find with these tests and roots above it prints, hands on or changes.
	ours := func(d string, roots, tests []string, what asking) (out []string) {
		var above []string
		for _, a := range roots {
			looked += 8
			if p := path(d, a); holds(p) && !slices.Contains(above, p) && looked <= maxNames {
				above = append(above, p)
				known := files()
				looked += (4 + len(tests) + lengths(tests)/16) * (4 + len(known)) / 4
				root, at, to := begun(d, a)
				out = append(out, givesOurs(tests, root, at, to, known, what)...)
			}
		}
		return out
	}
	look := func(d string, list, find []string) (j judged) {
		for _, a := range list {
			looked += 8 + (len(a)+len(d))/16
			if p := path(d, a); in(p) {
				j.self, j.below = j.self || p == folder, j.below || p != folder
			} else if find == nil && holds(p) {
				j.above = true
			}
		}
		if find != nil {
			tests := asGiven(findTests(find))
			j.lines = gives(d, list, tests, prints)
			j.above, j.found = len(j.lines) > 0, reaches(d, list, find) || len(ours(d, list, tests, prints)) > 0
		}
		return j
	}
	judge := func(words []string, d string) judged {
		looked++
		key := printed{&words[0], d}
		if j, ok := known[key]; ok {
			return j
		}
		looked += 8 // what is kept for each folder costs more than a look
		n, ok := read[key.by]
		if !ok {
			all, find := printsNames(words)
			var whole []string
			for _, a := range all {
				switch {
				case filepath.IsAbs(path("", a)):
					whole = append(whole, a)
				case strings.Contains(a, ".."):
					n.up = append(n.up, a)
				default:
					n.plain = append(n.plain, a)
				}
			}
			n.made = formatted(words)
			n.find, n.whole, n.any = find, look("", whole, find), len(all) > 0
			read[key.by] = n
		}
		list := n.up
		if in(d) || holds(d) || strings.ContainsAny(d, "*?[") { // from another folder a name without .. leads nowhere near
			list = append(slices.Clip(list), n.plain...)
		}
		j := look(d, list, n.find)
		j.self, j.below, j.found = j.self || n.whole.self, j.below || n.whole.below, j.found || n.whole.found
		j.above = (j.above || n.whole.above) && (n.find != nil || printsItself(words))
		j.lines = append(slices.Clip(j.lines), n.whole.lines...)
		if j.above && n.made != nil { // printf '%s/copy' ~ prints no folder above it
			j.above = look(d, n.made, nil).above
		}
		known[key] = j
		return j
	}

	// aims is what those of the names are that a command with nothing but names may write to: every one but the first, which it copies. The first
	// counts too when it may stand for more than one name, and with options when it is one. of: only those that begin with this, as in of=FILE.
	last := map[printed]judged{}
	aims := func(fed [][]string, d, of string, options bool) (all judged) {
		if looked += len(fed); looked > maxNames {
			return all
		}
		first := firstName(fed)
		for i, words := range fed {
			if looked++; len(words) == 0 || looked > maxNames {
				continue
			}
			key := printed{&words[0], of + d}
			if i == first {
				key.from = "\x00" + of + d
			}
			if options {
				key.from += "\x00"
			}
			j, ok := last[key]
			if !ok {
				whole, find := printsNames(words)
				names := whole
				if list := slices.IndexFunc(names, isList); of != "" {
					names, find = nil, nil
					for _, name := range whole {
						if to, ok := strings.CutPrefix(name, of); ok {
							names = append(names, to)
						}
					}
				} else if list >= 0 { // parallel takes one of each list, so none of the first comes last
					names = slices.DeleteFunc(slices.Clone(names[list:]), isList)
				} else if n := min(len(names), copied(words)); i == first && !slices.ContainsFunc(names[:n], func(w string) bool { return mayBeMore(w) || options && isOption(w) }) {
					names = names[n:]
				}
				j = look(d, names, find)
				last[key] = j
			}
			all.self, all.below, all.found = all.self || j.self, all.below || j.below, all.found || j.found
		}
		return all
	}

	// ruled is the rule of a grep, worked out once.
	rules := map[*string]*rule{}
	ruled := func(words []string) *rule {
		r, ok := rules[&words[0]]
		if !ok {
			looked += 64 + len(words)
			r = ruleOf(asGiven(words), filepath.Base(folder))
			rules[&words[0]] = r
		}
		return r
	}
	// keptAbove: one of these folders, printed by this find, comes through the greps behind it. A grep whose rule is not known is taken to leave
	// them out of a find that prints more.
	keptAbove := func(find, lines []string, later [][]string) bool {
		left := slices.Clone(lines)
		for _, words := range later {
			if looked++; len(left) == 0 || looked > maxNames {
				break
			}
			if len(words) == 0 || !leavesOut(words) {
				continue
			}
			if r := ruled(words); r != nil {
				looked += 16 * len(left)
				left = slices.DeleteFunc(left, func(l string) bool { return !r.keeps(l) })
			} else if _, most := depths(findTests(find)); most != 0 {
				return false
			}
		}
		return len(left) > 0
	}
	// keptOurs: a line with our folder, or a file in it, that this find comes to from d may come through what stands behind it.
	comes := map[printed][]string{}
	keptOurs := func(find []string, d string, later [][]string) bool {
		var left []string
		asked := false
		for _, words := range later {
			if looked++; looked > maxNames {
				return false
			}
			if len(words) == 0 || !picks(words) {
				continue
			}
			r := ruled(words)
			if r == nil {
				return false
			}
			if !asked {
				key := printed{&find[0], d}
				lines, ok := comes[key]
				if !ok {
					lines = ours(d, findRoots(find), asGiven(findTests(find)), prints)
					comes[key] = lines
				}
				left, asked = slices.Clone(lines), true
			}
			looked += 16 * len(left)
			if left = slices.DeleteFunc(left, func(l string) bool { return !r.keeps(l) }); len(left) == 0 {
				return false
			}
		}
		return true
	}

	// taken: a folder above it is among the names that an mv with nothing but names takes away.
	var carried map[string]bool
	var carriedOf *[]string
	var carriedLen int
	taken := func(fed [][]string, d string) bool {
		if carriedOf != &fed[0] || carriedLen != len(fed) {
			carried, carriedOf, carriedLen = map[string]bool{}, &fed[0], len(fed)
		}
		is, ok := carried[d]
		if !ok && looked <= maxNames {
			names := allButLast(fed, func(roots, find []string, later [][]string) (out []string) {
				for _, a := range roots {
					if looked += len(find); looked <= maxNames && keptAbove(find, gives(d, []string{a}, asGiven(findTests(find)), prints), later) {
						out = append(out, a)
					} else {
						out = append(out, "") // it is none of ours, and still the last one
					}
				}
				return out
			})
			looked += len(fed) + len(names)
			is = look(d, names, nil).above
			carried[d] = is
		}
		return is
	}

	// inParts are the names that two or more of the commands of this pipe print together. A pipe keeps its place as it grows.
	type pipeline struct {
		first *[]string
		n     int
	}
	parts, said := map[pipeline][][]string{}, map[*string]string{}
	inParts := func(pipe [][]string) [][]string {
		if len(pipe) == 0 {
			return nil
		}
		key := pipeline{&pipe[0], len(pipe)}
		names, ok := parts[key]
		if !ok && looked <= maxNames {
			looked += len(pipe)
			names = joinedNames(pipe, func(words []string) string {
				text, ok := said[&words[0]]
				if !ok && looked <= maxNames {
					text = formattedText(words)
					looked += len(text) / 8
					said[&words[0]] = text
				}
				return text
			})
			for _, list := range names {
				looked += 2 * len(list)
			}
			parts[key] = names
		}
		return names
	}

	// takesAway: one of the names that these commands of a pipe print, meant from the folder d, is folder, something in it or a folder above it. When
	// none prints any, what the list names is not known, and it counts from folder.
	optionsOf := map[*string][]string{}
	takesAway := func(pipe [][]string, d string) bool {
		some, rewritten := false, false
		for _, names := range inParts(pipe) {
			if looked++; looked > maxNames {
				return false
			}
			if j := look(d, names, nil); j.self || j.below || j.above {
				return true
			}
		}
		for i, words := range slices.Backward(pipe) {
			if looked++; len(words) == 0 || looked > maxNames {
				continue
			}
			j := judge(words, d)
			options, ok := optionsOf[&words[0]]
			if !ok {
				looked += len(words)
				options = listOptions(words)
				optionsOf[&words[0]] = options
			}
			if len(options) > 0 {
				is := look(d, options, nil)
				j.self, j.below = j.self || is.self, j.below || is.below
			}
			n := read[&words[0]]
			if j.self || j.below || j.found && keptOurs(n.find, d, pipe[i+1:]) || j.above && !rewritten && (n.find == nil || keptAbove(n.find, j.lines, pipe[i+1:])) {
				return true
			}
			some, rewritten = some || n.any, rewritten || rewrites(words)
		}
		return !some && in(d)
	}

	// aimed: these names hold an option that gives the program folder, or one in it, to write to.
	aimed := func(fed [][]string, d, program string) bool {
		for _, words := range fed {
			if looked++; len(words) == 0 || looked > maxNames {
				continue
			}
			key := printed{&words[0], "-t" + program + "\x00" + d}
			j, ok := last[key]
			if !ok {
				names, _ := printsNames(words)
				looked += len(names)
				_, values := given(program, names)
				j = look(d, values["target-directory"], nil)
				last[key] = j
			}
			if j.self || j.below {
				return true
			}
		}
		return false
	}

	// leads are the folders at folder, above and in it, to which a cd to w may lead when these commands print the names in it. placed: w has a
	// place for a name.
	type leading struct {
		by   *string
		w, d string
	}
	led := map[leading][]string{}
	vars := newLineVars(command)
	leads := func(c shellcmd.Cmd, w, d string) (out []string, placed bool) {
		places := c.Places()
		if len(c.Fed) == 0 || !places.In(w) && !strings.ContainsAny(w, "{`") {
			return nil, false
		}
		asked := vars.in(w, places.Whole)
		for i := range len(c.Fed) * len(asked) {
			words, w := c.Fed[i/len(asked)], asked[i%len(asked)]
			if looked++; len(words) == 0 || looked > maxNames {
				continue
			}
			key := leading{&words[0], w, d}
			to, ok := led[key]
			if !ok {
				names, find := printsNames(words)
				for _, name := range names {
					if looked += 64; looked > maxNames {
						break
					}
					folders, _ := places.Folders(w, name, func(w string) string { return path(d, w) })
					for _, f := range folders {
						looked += 64
						if p := path(d, f); in(p) || holds(p) {
							to = append(to, p)
						}
					}
					if find == nil {
						continue
					}
					if root := path(d, name); in(root) { // it prints what is below, too
						to = append(to, root)
					} else if reaches(d, []string{name}, find) {
						to = append(to, folder)
					}
				}
				to = slices.Compact(to)
				led[key] = to
			}
			for _, p := range to {
				if len(out) < maxFolders && !slices.Contains(out, p) {
					out = append(out, p)
				}
			}
		}
		return out, true
	}

	// put is what a word that a command writes to is with these names in it: something in folder, folder itself, or a folder above it.
	type puts struct{ below, self, above bool }
	placed := map[leading]puts{}
	put := func(c shellcmd.Cmd, w, d string) (all puts) {
		places := c.Places()
		if !places.Has(w) || places.Whole(w) {
			return all
		}
		asked := vars.in(w, places.Whole)
		for i := range len(c.Fed) * len(asked) {
			words, w := c.Fed[i/len(asked)], asked[i%len(asked)]
			if looked++; len(words) == 0 || looked > maxNames {
				continue
			}
			key := leading{&words[0], w, d}
			is, ok := placed[key]
			if !ok {
				names, _ := printsNames(words)
				for _, name := range names {
					if looked += 64; looked > maxNames {
						break
					}
					paths, exact := places.Folders(w, name, func(w string) string { return path(d, w) })
					for _, f := range paths {
						looked += 64
						p := path(d, f)
						is.self, is.below, is.above = is.self || p == folder, is.below || p != folder && in(p), is.above || exact && holds(p)
					}
				}
				placed[key] = is
			}
			all.self, all.below, all.above = all.self || is.self, all.below || is.below, all.above || is.above
		}
		return all
	}

	// add puts new folders before the ones that were possible. Of very many the newest stay, and those around or in folder.
	add := func(to, old []string) []string {
		out := make([]string, 0, len(to)+len(old))
		for i, d := range slices.Concat(to, old) {
			if len(d) <= maxPath && !slices.Contains(out, d) && (len(out) < maxFolders || i >= len(to) && len(out) < 2*maxFolders && (in(d) || holds(d))) {
				out = append(out, d)
			}
		}
		return out
	}
	type place struct {
		may    []string // where the shell may stand
		before []string // and where else, once the list joined by && is over
	}
	at := place{may: []string{cwd}}
	seen := at.may              // for `cd -` and popd
	worked := map[string]bool{} // the folders that only a handed-over name leads to
	var outer []place
	ends := func() {
		if at.before != nil {
			at = place{may: add(at.may, at.before)}
		}
	}
	var pipe *[]string // the pipe whose names were looked at, for how many of its commands, from where, and what they are
	var fed int
	var from []string
	var got judged
	cmds, _ := shellcmd.Given(command)
	vars.ahead(command, cmds)
	for _, cmd := range cmds {
		vars.note(cmd)
		switch {
		case cmd.Op == "(":
			outer = append(outer, at)
			continue
		case cmd.Op == ")":
			at, outer = outer[len(outer)-1], outer[:len(outer)-1]
			continue
		case len(cmd.Words) == 0:
			if !cmd.Then {
				ends()
			}
			continue
		}
		name := "a redirection"
		if cmd.Op != ">" {
			name = baseName(cmd.Words[0])
		}
		if cmd.AtEnd() {
			cmd.Words = append(slices.Clip(cmd.Words), "{}") // where the names come: for cp the last one is what it writes
		}
		var args []string
		var options strings.Builder // of its options; put together word by word they took 100 seconds for 400,000
		over := false               // over: behind "--", where a word with a dash is a name too
		for _, w := range cmd.Words[1:] {
			switch {
			case over || !strings.HasPrefix(w, "-"):
				args = append(args, w)
			case w == "--":
				over = true
			default:
				options.WriteString(w + " ")
			}
		}
		flags := options.String()
		if name == "cd" || name == "pushd" || name == "popd" {
			var to []string
			back := slices.Contains(cmd.Words[1:], "-")
			switch {
			case name != "cd" && (flags != "" || len(args) > 0 && strings.HasPrefix(args[0], "+")):
				to = seen          // pushd -n and +0 stay, and +1 turns the list
				if len(args) > 0 { // a later pushd or popd may go to the folder that -n only puts on the list
					for _, d := range at.may {
						seen = add([]string{path(d, args[0])}, seen)
					}
				}
			case len(args) > 0 && name != "popd":
				for _, d := range at.may {
					if args[0] == "" { // a shell stays then, or says that there is no such folder
						to = append(to, d)
					} else {
						there, placed := leads(cmd, args[0], d)
						for _, p := range there {
							worked[p] = worked[p] || !slices.Contains(seen, p)
						}
						if to = append(to, there...); placed {
							to = append(to, d) // it leads elsewhere, or nowhere
						}
						if !placed || folderVar != "" && strings.Contains(args[0], folderVar) {
							p := path(d, args[0])
							worked[p] = worked[d] // a path from / is the same from each folder, and the last one is not worked out
							to = append(to, p)
						}
					}
				}
				if looked > maxNames {
					return TooManyNames, true
				}
				if back { // behind "--" it is still the folder before
					to = add(to, seen)
				}
			case name != "cd" || back:
				to = seen
			case home != "":
				to = []string{shellcmd.FileName(home)}
			}
			seen = add(to, seen)
			if cmd.Then {
				at = place{may: add(to, nil), before: add(at.may, at.before)}
			} else {
				at.may = add(to, at.may)
				ends()
			}
			continue
		}
		var hit, whole []string     // the paths it changes, and those of them it changes with everything below
		var around, search []string // where a find that changes files begins, and its arguments
		named, of := false, ""      // what it writes to stands among the names, if anywhere, and how it begins there
		several := false            // it changes a file there only if its one pattern stands for more than one
		var lists []nameList        // of names that it takes away
		switch name {
		case "a redirection":
			hit = cmd.Words
		case "rm", "rmdir", "unlink", "shred", "tee":
			hit = args
			if name == "rm" && strings.ContainsAny(flags, "rR") {
				whole = args
			}
		case "mkdir", "mkfifo", "mknod": // a folder or a pipe where a file of folder goes keeps that file from being written
			hit, _ = given(name, cmd.Words[1:])
			if name == "mknod" && len(hit) > 1 {
				hit = hit[:1] // then come its kind and its numbers
			}
		case "mv":
			hit = args
			if len(args) > 1 {
				whole = args[:len(args)-1]
			}
			if names, values := given(name, cmd.Words[1:]); len(values["target-directory"]) > 0 {
				hit, whole = slices.Concat(args, values["target-directory"]), names
			}
		case "chmod", "chown", "chgrp":
			if len(args) > 1 {
				hit = args[1:]
			}
			if names, values := given(name, cmd.Words[1:]); len(values["reference"]) > 0 {
				hit = names
			} else if name == "chmod" && slices.ContainsFunc(cmd.Words[1:], modeWord) {
				hit = args
			}
			if strings.Contains(flags, "R") || strings.Contains(flags, "recursive") {
				whole = hit
			}
		case "touch", "truncate", "sort", "split", "patch", "unzip":
			hit = writes(name, cmd.Words[1:])
		case "cp", "ln", "install", "rsync":
			names, values := given(name, cmd.Words[1:])
			if len(args) > 1 && name != "rsync" {
				hit = args[len(args)-1:] // also where it is the value of an option: BSD's cp has a -S without one
			}
			if n := len(names) - 1; n > 0 && (hit == nil || names[n] != args[len(args)-1]) {
				hit = append(slices.Clip(hit), names[n])
			}
			one := len(names) == 1
			if name == "install" && slices.ContainsFunc(cmd.Words[1:], makesFolders) {
				hit, one = slices.Concat(names, values["suffix"]), false
			}
			if to := values["target-directory"]; len(to) > 0 {
				hit, one = to, false
			}
			if named = one || len(hit) == 0 && len(args) == 1; named {
				if !one {
					names = args
				}
				if strings.ContainsAny(names[0], "*?[") { // cp *.json: the last of them is written over
					hit, several = append(slices.Clip(hit), names[0]), true
				}
			}
			if named && name == "ln" { // with one name the link comes into the folder where the shell stands
				hit = append(slices.Clip(hit), "./link")
			}
			if name == "rsync" && strings.Contains(flags, "--remove-s") { // --remove-source-files, --remove-sent-files: it moves them
				hit, whole, named = args, args[:max(len(args)-1, 0)], false
			}
			for _, o := range []string{"log-file", "backup-dir", "partial-dir", "temp-dir", "write-batch", "only-write-batch"} { // rsync's
				hit = append(slices.Clip(hit), values[o]...)
			}
		case "curl":
			words, cost := curlWords(cmd.Words[1:], cmd.In)
			if looked += cost * len(at.may); looked > maxNames { // each file is looked at from each folder
				return TooManyNames, true
			}
			hit = append(textFiles(words), writtenFiles(words, option{'o', "output"}, option{'D', "dump-header"}, option{'c', "cookie-jar"}, option{0, "trace"}, option{0, "trace-ascii"},
				option{0, "stderr"}, option{0, "etag-save"}, option{0, "libcurl"}, option{0, "hsts"}, option{0, "alt-svc"})...)
			hit = append(hit, optionValues(words, 0, "output-dir")...)
		case "wget":
			hit = append(writtenFiles(cmd.Words[1:], option{'O', "output-document"}, option{'o', "output-file"}, option{'a', "append-output"}, option{0, "save-cookies"},
				option{0, "rejected-log"}), optionValues(cmd.Words[1:], 'P', "directory-prefix")...)
		case "tar":
			words := tarWords(cmd.Words[1:])
			if unpacks(cmd.Words[1:]) {
				if hit = optionValues(words, 'C', "directory"); len(hit) == 0 {
					hit = []string{"."}
				}
				if slices.ContainsFunc(words, func(w string) bool { return hasLetter(w, tarValues, "O") || w == "--to-stdout" }) {
					hit = nil
				}
			}
			if packs(words) {
				whole, lists = tarTakes(words)
				hit = slices.Concat(hit, whole, writtenFiles(words, option{'f', "file"}, option{'g', "listed-incremental"}, option{0, "volno-file"}))
			}
			hit = append(hit, writtenFiles(words, option{0, "index-file"})...)
		case "zip":
			z := zipped(cmd.Words[1:], cmd.Assign)
			if hit = slices.Concat(z.hit, z.taken); z.deep {
				whole = z.taken
			}
			if z.fed {
				lists = []nameList{{".", true}}
			}
			if len(z.patterns) > 0 {
				hit, around = append(hit, "."), []string{"."}
				for _, name := range z.patterns {
					search = append(search, "-name", name)
				}
			}
		case "sed", "perl":
			hit = editedInPlace(cmd.Words)
			named = len(hit) == 0 && len(args) == 1 && len(editedInPlace(append(slices.Clip(cmd.Words), "x"))) > 0 // the first name is the script
		case "dd":
			named, of = true, "of="
			for _, a := range args {
				if f, ok := strings.CutPrefix(a, of); ok {
					hit = append(hit, f)
				}
			}
		case "find", "gfind":
			hit = foundLists(cmd.Words[1:])
			if findChanges(cmd.Words[1:]) {
				hit = append(hit, findRoots(cmd.Words[1:])...)
				around = findRoots(cmd.Words[1:])
				search = cmd.Words[1:]
				tests := asGiven(findTests(search))
				if slices.ContainsFunc(at.may, func(d string) bool { return len(gives(d, around, tests, hands)) > 0 }) { // to an rm -r or an mv
					whole = []string{"/"}
				}
				for _, a := range around { // a name that xargs or parallel puts there
					if len(cmd.Fed) == 0 || looked > maxNames {
						break
					}
					if looked += len(tests); len(givesAbove(tests, a, "/given", "/given/ours", hands)) > 0 {
						whole = append(whole, a)
					}
				}
				if looked > maxNames {
					return TooManyNames, true
				}
			}
		default:
			if packers[name] {
				var deep bool
				if hit, deep = packed(cmd.Words[1:], args); deep {
					whole = hit
				}
			}
		}
		var places shellcmd.Places
		if len(cmd.Fed) > 0 {
			places = cmd.Places()
		}
		if len(cmd.Fed) > 0 && (changesNamed[name] && slices.ContainsFunc(cmd.Words[1:], places.In) || slices.ContainsFunc(hit, places.Begins)) {
			if pipe != &cmd.Fed[0] || !slices.Equal(from, at.may) {
				pipe, fed, from, got = &cmd.Fed[0], 0, at.may, judged{}
			}
			for _, words := range inParts(cmd.Fed[fed:]) {
				for _, d := range at.may {
					j := look(d, words, nil)
					got.self, got.below, got.above = got.self || j.self, got.below || j.below, got.above || j.above
				}
			}
			for i := fed; i < len(cmd.Fed); i++ {
				if len(cmd.Fed[i]) == 0 {
					continue
				}
				for _, d := range at.may {
					j := judge(cmd.Fed[i], d)
					got.self, got.below = got.self || j.self, got.below || j.below
					find := read[&cmd.Fed[i][0]].find
					got.found = got.found || j.found && keptOurs(find, d, cmd.Fed[i+1:])
					got.above = got.above || j.above && !slices.ContainsFunc(cmd.Fed[i+1:], rewrites) && (find == nil || keptAbove(find, j.lines, cmd.Fed[i+1:]))
				}
			}
			fed = len(cmd.Fed)
			if got.below || got.found || got.self && name != "mkdir" || got.above && slices.ContainsFunc(whole, places.Whole) { // a folder that is there is not made again
				return name, true
			}
		}
		if len(cmd.Fed) > 0 {
			for _, d := range at.may {
				if (name == "cp" || name == "mv" || name == "ln" || name == "install") && slices.ContainsFunc(args, places.Whole) && aimed(cmd.Fed, d, name) {
					return name, true
				}
				if name == "mv" && cmd.ManyNames() && len(args) > 0 && places.Whole(args[len(args)-1]) && !slices.ContainsFunc(whole, places.Whole) && taken(cmd.Fed, d) {
					return name, true
				}
				if named && (of != "" || cmd.ManyNames()) && slices.ContainsFunc(args, places.Whole) {
					if to := aims(cmd.Fed, d, of, name == "sed" || name == "perl" || name == "rsync"); to.self || to.below || to.found {
						return name, true
					}
				}
				for _, a := range hit {
					if is := put(cmd, a, d); is.below || is.self && name != "mkdir" || is.above && slices.Contains(whole, a) {
						return name, true
					}
				}
			}
			if looked > maxNames {
				return TooManyNames, true
			}
		}
		for _, l := range lists {
			for _, d := range at.may {
				var pipe [][]string
				if l.input {
					pipe = cmd.In
				}
				if takesAway(pipe, path(d, l.dir)) {
					return name, true
				}
			}
			if looked > maxNames {
				return TooManyNames, true
			}
		}
		for _, d := range at.may {
			if slices.ContainsFunc(hit, func(a string) bool {
				p := path(d, a)
				return in(p) && (name != "mkdir" || p != folder)
			}) || slices.ContainsFunc(whole, func(a string) bool { return holds(path(d, a)) }) || reaches(d, around, search) ||
				(name == "find" || name == "gfind") && len(ours(d, around, asGiven(findTests(search)), changes)) > 0 {
				if by = name; !worked[d] && (!several || name == "ln" && in(d)) { // ln makes its link in d, however many there are
					return name, false
				}
			}
		}
		if by != "" {
			return by, true
		}
		if !cmd.Then && cmd.Op != ">" {
			ends()
		}
	}
	return "", false
}

// lengths is how much text these words are.
func lengths(words []string) (n int) {
	for _, w := range words {
		n += len(w)
	}
	return n
}

// reHome is the home folder in a word, and no other variable whose name begins so.
var reHome = regexp.MustCompile(`\$HOME\b`)

// maxFolders is how many folders the shell may stand in, as far as they are kept, and maxPath how long the path of one is: a
// longer one is no folder that a cd comes to.
const maxFolders, maxPath = 16, 1024

// TooManyNames is what ChangesIn says of a line that hands more names to its commands than are looked at.
const TooManyNames = "too many names"

// maxNames is how much is looked at for the names that a line puts into commands: some 10 for each name in each folder.
const maxNames = 16 << 20

// matchesAbove: the pattern goes on below a path that matches folder. A pattern matches a name with a dot in front only when
// it begins with one, as in the shell.
func matchesAbove(pattern, folder string) bool {
	ps, fs := strings.Split(pattern, "/"), strings.Split(folder, "/")
	if len(ps) <= len(fs) {
		return false
	}
	for i, f := range fs {
		if strings.HasPrefix(f, ".") && !strings.HasPrefix(ps[i], ".") {
			return false
		}
		if ok, _ := filepath.Match(ps[i], f); !ok {
			return false
		}
	}
	return true
}

// matchedAbove is the folder above folder that the pattern matches, part by part, or the pattern itself when it matches none.
func matchedAbove(pattern, folder string) string {
	ps, fs := strings.Split(pattern, "/"), strings.Split(folder, "/")
	if len(ps) >= len(fs) {
		return pattern
	}
	for i, p := range ps {
		f := fs[i]
		if strings.HasPrefix(f, ".") && !strings.HasPrefix(p, ".") {
			return pattern
		}
		if p == f {
			continue
		}
		if ok, _ := filepath.Match(shellcmd.FileName(p), shellcmd.FileName(f)); !ok {
			return pattern
		}
	}
	return strings.Join(fs[:len(ps)], "/")
}

// lineEnds puts a space where a text for echo or printf ends a name: at a new line or, for xargs -0, at a zero byte.
var lineEnds = strings.NewReplacer(`\n`, " ", `\0`, " ")

// printsNames are the paths that a command of a pipe is given and whose names it prints, and for find its arguments.
func printsNames(words []string) (named, find []string) {
	for i, w := range words[:min(len(words), 4)] {
		args := words[i+1:]
		switch baseName(shellcmd.FileName(w)) {
		case "echo", "printf":
			for _, a := range printedWords(words[i:]) {
				named = append(named, strings.Fields(lineEnds.Replace(a))...)
			}
			return append(named, formatted(words[i:])...), nil
		case "for", "select": // what its list prints is most likely made of these words
			if len(args) > 2 && args[1] == "in" {
				return args[2:], nil
			}
			return nil, nil
		case "find", "gfind":
			return findRoots(args), args
		case "grep", "egrep", "fgrep", "rg":
			if !slices.ContainsFunc(args, func(a string) bool {
				return strings.HasPrefix(a, "--files") || len(a) > 1 && a[0] == '-' && a[1] != '-' && strings.ContainsAny(a, "lL")
			}) {
				return nil, nil
			}
		case "ls", "fd", "realpath", "readlink":
		default:
			continue
		}
		for _, a := range args {
			if !strings.HasPrefix(a, "-") {
				named = append(named, a)
			}
		}
		if named == nil {
			named = []string{"."}
		}
		return named, nil
	}
	return nil, nil
}

// printsItself: this command prints the names it is given, not what is in them.
func printsItself(words []string) bool {
	switch baseName(shellcmd.FileName(words[0])) {
	case "echo", "printf", "realpath", "readlink", "for", "select":
		return true
	}
	return false
}

// rewrites: behind this command of a pipe a name may be another one.
func rewrites(words []string) bool {
	if len(words) == 0 {
		return false
	}
	switch baseName(words[0]) {
	case "cat", "tee", "sort", "uniq", "head", "tail", "tac", "shuf", "cd":
		return false
	}
	return !printsItself(words) && !leavesOut(words) && !apart[baseName(words[0])]
}

// apart are programs that do not read their input: in a list ({ a; b; } |) they stand beside what the others print, and change none of it.
var apart = map[string]bool{"find": true, "gfind": true, "ls": true, "fd": true, "echo": true, "printf": true, "realpath": true, "readlink": true, "cd": true, "pwd": true,
	"true": true, ":": true, "sleep": true, "mkdir": true, "touch": true, "test": true, "[": true, "date": true, "du": true, "stat": true, "rm": true, "cp": true, "mv": true}

// isList: here a list of parallel begins.
func isList(w string) bool { return strings.HasPrefix(w, ":::") }

// firstName is which of these commands prints the name that comes first, -1 when that is not known.
func firstName(fed [][]string) int {
	first, printers := -1, 0
	for i, words := range fed {
		if len(words) == 0 {
			continue
		}
		if printsItself(words) {
			printers++
		} else if passesOn(words) && (printers > 1 || readsFiles(words)) { // the names it is given come behind others
			return -1
		}
		switch name := baseName(words[0]); {
		case first < 0 && name == "cd":
		case first < 0 && (name == "echo" || name == "printf"):
			first = i
		case first < 0 || name != "echo" && name != "printf" && name != "cat" && name != "tee": // it may turn them round
			return -1
		}
	}
	return first
}

// copied is how many of the words that this echo or printf prints come before the second name.
func copied(words []string) int {
	n := 1
	for _, w := range printedWords(words) {
		if w == "" || w[0] != '-' {
			if format := strings.Fields(lineEnds.Replace(w)); baseName(words[0]) == "printf" &&
				!slices.ContainsFunc(format, func(w string) bool { return w != "%s" }) {
				n += len(format)
			}
			return n
		}
		n += len(strings.Fields(w))
	}
	return n
}

// mayBeMore: this word of the line may be several names for the command: a pattern, or what the shell puts in.
func mayBeMore(w string) bool {
	for _, home := range []string{"$HOME", "${HOME}"} {
		w = strings.TrimPrefix(w, home)
	}
	return strings.ContainsAny(w, "*?[$`")
}

// isOption: this name is an option for the program that gets it.
func isOption(w string) bool { return len(w) > 1 && w[0] == '-' }

// picks: this command of a pipe may leave out lines, so what comes behind it is not known.
func picks(words []string) bool {
	return len(words) > 0 && !slices.Contains([]string{"sort", "uniq", "cat", "tee"}, baseName(words[0])) && !apart[baseName(words[0])]
}

// findReaches: a find that begins at root, above folder, may come to a file of folder, or to folder itself: nothing in its
// arguments keeps it away.
func findReaches(args []string, root, folder string, files func() []string) bool {
	below := strings.Split(strings.TrimPrefix(folder[len(strings.TrimSuffix(root, "/")):], "/"), "/")
	own := below[len(below)-1]
	if _, most := depths(args); most >= 0 && most < len(below) {
		return false
	} else if most == len(below) {
		files = func() []string { return nil } // it comes to folder and no deeper
	}
	filtered, reaches, not := false, false, false
	for i, w := range args {
		value := ""
		if i+1 < len(args) {
			value = args[i+1]
		}
		switch w {
		case "!", "-not":
			not = true
			continue
		case "-path", "-wholename", "-ipath", "-iwholename", "-regex", "-iregex":
			names := strings.Contains(shellcmd.FileName(value), shellcmd.FileName(own))
			if names && (not || slices.Contains(args, "-prune")) {
				return false // it leaves the folder out
			}
			if !not {
				filtered = true
				reaches = reaches || names || strings.Trim(value, "*./") == ""
			}
		case "-name", "-iname":
			if value == own && slices.Contains(args, "-prune") {
				return false
			}
			if not {
				break
			}
			filtered = true
			for _, f := range append(files(), own) {
				if w == "-iname" {
					value, f = strings.ToLower(value), strings.ToLower(f)
				}
				if ok, _ := filepath.Match(value, f); ok {
					reaches = true
				}
			}
		}
		not = false
	}
	return reaches || !filtered
}

// changesNamed are the programs that change every file they are given.
var changesNamed = map[string]bool{"rm": true, "rmdir": true, "unlink": true, "shred": true, "tee": true, "mv": true,
	"chmod": true, "chown": true, "chgrp": true, "mkdir": true, "mkfifo": true}

// makesFolders: this word of install's has it make a folder of each name (-d).
func makesFolders(w string) bool {
	return strings.HasPrefix(w, "--d") || len(w) > 1 && w[0] == '-' && w[1] != '-' && strings.Contains(w, "d")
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
		case w == "-delete":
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
