// SPDX-License-Identifier: Apache-2.0

package shellcmd

import (
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// The guard's reading. The other two ask what a record proves, and take a word as it was written. The guard asks what a line
// may do before it runs, so it goes through the text once, as a shell does, and lists every command that has a place to run
// in, whether or not the line gets there: in a branch, a function, a substitution, the text of `bash -c` or `eval`. Each word
// is as the shell hands it to the program: `\rm`, `r"m"` and `$'rm'` are rm. Where it cannot tell, it lists too much.

// maxNested is how deep commands may stand inside each other, maxRun how many are listed, and maxWords how much is read once
// more for them, before a line counts as one that cannot be read.
const maxNested, maxRun, maxWords = 50, 200_000, 4 << 20

// maxSteps is how long the ends of all (( )) of a line are looked for. After that one is read as commands.
const maxSteps = 4 << 20

// Given lists the commands of a line in the order of the text, with the words and assignments as the program gets them. A Cmd
// whose Op is ">" is a file that a redirection opens for writing, its one word. What the shell works out itself ($x, a pattern, a substitution) stays as
// written. A program is listed in one spelling where file names have no case (FileName). A Cmd without words is a
// place: "(" and ")" are where a shell of its own begins and ends, so that a `cd` in it does not last, and ";" is where a list
// joined by && ends that no other Cmd ends. whole is false when the line is nested too
// deep, or is too long, to be read to its end.
func Given(line string) (cmds []Cmd, whole bool) {
	f := &found{}
	(&reader{s: strings.ReplaceAll(line, "\r\n", "\n"), found: f}).list(false, nil)
	return f.cmds, !f.cut
}

// found is what all readers of one line add to.
type found struct {
	cmds  []Cmd
	cut   bool
	steps int // of looking for the end of a (( ))
	words int // read once more
}

// reader goes through one text: the line, or a text in it that a shell reads again.
type reader struct {
	*found
	s     string
	i     int
	depth int
	plain bool     // for a shell without [[ ]], (( )) and $'...', as sh is on some systems
	by    *Options // Cmd.By and Cmd.Grows of the commands in this text
	grows bool
	fed   [][]string     // the names that xargs or parallel puts into this text
	ran   [][]string     // the words of every command read in this text so far
	docs  []heredoc      // named on this line; their bodies come after its end
	lines map[string]int // where each line of s ends last, for heredocs without an end
}

type heredoc struct {
	end          string
	quoted, dash bool
}

// An unquoted brace or comma of a word, until the braces are read: bytes that no text has.
const markOpen, markComma, markClose byte = 0xfd, 0xfe, 0xff

var plainBraces = strings.NewReplacer("\xfd", "{", "\xfe", ",", "\xff", "}")

// before are the words a command may stand behind.
var before = map[string]bool{"!": true, "{": true, "}": true, "if": true, "then": true, "elif": true, "else": true, "fi": true, "while": true,
	"until": true, "do": true, "done": true, "esac": true, "coproc": true, "time": true, "noglob": true, "nocorrect": true}

var (
	reDescriptor = regexp.MustCompile(`^(?:\d+-?|-)$`)
	reSets       = regexp.MustCompile(`(?s)^[A-Za-z_]\w*(?:\[.*?\])?\+?=`) // a=, a+=, a[0]=
	reNumbered   = regexp.MustCompile(`^(?:\d+|\{\w+\})$`)                 // the descriptor in front of a redirection
)

func (r *reader) at(n int) byte {
	if r.i+n < len(r.s) {
		return r.s[r.i+n]
	}
	return 0
}

// inside reads what stands inside the text at this point, in a shell of its own.
func (r *reader) inside(read func()) {
	if r.depth >= maxNested {
		r.cut, r.i = true, len(r.s)
		return
	}
	r.depth++
	r.cmds = append(r.cmds, Cmd{Op: "("})
	docs := r.docs
	r.docs = nil
	read()
	r.docs = append(docs, r.docs...)
	r.cmds = append(r.cmds, Cmd{Op: ")"})
	r.depth--
}

// again reads a text that a shell reads once more. own: a shell of its own does. base are the commands whose output comes into it.
func (r *reader) again(text string, own bool, base [][]string) {
	in := &reader{s: text, found: r.found, depth: r.depth, plain: r.plain, by: r.by, grows: r.grows, fed: r.fed}
	if own {
		in.inside(func() { in.list(false, base) })
	} else if in.depth++; in.depth > maxNested {
		r.cut = true
	} else {
		in.list(false, base)
	}
}

// ends marks the end of a list joined by &&.
func (r *reader) ends() {
	if n := len(r.cmds); n > 0 && r.cmds[n-1].Op != ";" {
		r.cmds = append(r.cmds, Cmd{Op: ";"})
	}
}

const and, or byte = '+', '-' // && and ||, for flush

// block is a list that is open: its first word, how many commands were read before it, the commands whose output comes into it, and
// what came into the list around it.
type block struct {
	word     string
	ran      int
	in, base [][]string
}

// opens are the first words of such lists, with the word that ends each.
var opens = map[string]string{"{": "}", "if": "fi", "for": "done", "select": "done", "while": "done", "until": "done", "case": "esac"}

// printed are the commands whose output comes out of a list: those in it, and those whose output came into it, for it may hand that on.
func (r *reader) printed(in [][]string, from int) [][]string {
	out := r.ran[from:len(r.ran):len(r.ran)]
	if len(in) == 0 {
		return out
	}
	r.words += len(in) + len(out)
	return slices.Concat(in, out)
}

// list reads commands to the end of the text or, when closed, to the ")" that ends them. base are the commands whose output
// comes into it.
func (r *reader) list(closed bool, base [][]string) {
	var blocks []block
	var group [][]string // what the list that ended right in front of this may print
	var words []string
	var pipe [][]string            // the words of the earlier commands of this pipeline
	cases := 0                     // open `case`s: a ")" there ends a pattern
	test, open := false, 0         // in [[ ]], where < and > compare; its open brackets
	lead := 0                      // how many of the words a command may stand behind
	joined, either := false, false // a && or || stands right in front; a || stands before it in this list
	last := false                  // the text ends with this command, so what is added to the text is added to it
	flush := func(op byte) {
		next := op == '\n' && len(words) == 0 && (joined || len(pipe) > 0) // the list goes on in the next line
		switch {
		case len(words) > 0:
			in := pipe
			if len(in) == 0 {
				in = base
			}
			if lead < len(words) {
				r.ran = append(r.ran, words[lead:])
			}
			// behind a pipe or a || the command may not have run in this shell when the next one does
			r.run(words, given{pipe: in, depth: r.depth, then: op == and && len(pipe) == 0 && !either, by: r.by, grows: r.grows && last, last: r.grows && last})
		case op != and && !next:
			r.ends()
		}
		switch {
		case op == '|':
			out := group
			if len(out) == 0 {
				out = [][]string{words[lead:]}
			}
			if len(pipe) == 0 {
				r.words += len(base)
				pipe = slices.Clone(base)
				if len(r.fed) > 0 && slices.ContainsFunc(out, func(w []string) bool { r.words += len(w); return placed(w, r.by) }) {
					r.words += len(r.fed)
					pipe = append(pipe, r.fed...) // `echo {} | xargs rm`: it may print the names that this text gets
				}
			}
			r.words += len(out)
			pipe = append(pipe, out...) // what was handed out keeps its length
		case !next:
			pipe = nil
		}
		either = op == or || either && (op == and || op == '|' || next)
		joined = op == and || op == or || next && joined
		words, lead, test, open, group = nil, 0, false, 0, nil
	}
	for r.i < len(r.s) && !r.cut {
		c, next := r.s[r.i], r.at(1)
		switch {
		case c == ' ' || c == '\t':
			r.i++
		case c == '\\' && next == '\n':
			r.i += 2
		case c == '#':
			r.i = r.lineEnd()
		case c == '\n':
			r.i++
			if !test {
				flush(c)
			}
			r.bodies(closed)
		case c == '&' && next == '>' && !test:
			r.redirect()
		case c == '&' || c == '|' || c == ';':
			r.i++
			if next == c || c == '|' && next == '&' {
				r.i++
				switch {
				case next == '&' && c == '&':
					c = and
				case next == '|':
					c = or
				}
			}
			if !test {
				flush(c)
			}
		case (c == '<' || c == '>') && next != '(':
			if test {
				r.i++
			} else {
				r.redirect()
			}
		case c == '(':
			joined = false
			switch {
			case test:
				r.i++
				open++
			case next == '(' && !r.plain && (lead == len(words) || words[0] == "for") && r.sum():
			case len(words) > 0 && (len(words) == 1 || words[0] == "function") && r.emptyList():
				words, lead = nil, 0 // name(): the body follows
			default:
				in := pipe
				flush(';')
				r.i++
				from := len(r.ran)
				r.inside(func() {
					if len(in) > 0 {
						r.list(true, in)
					} else {
						r.list(true, base)
					}
				})
				group = r.printed(in, from)
			}
		case c == ')':
			r.i++
			if test && open > 0 {
				open--
				break
			}
			flush(';')
			if closed && cases == 0 {
				return
			}
		default:
			w, quoted := r.word()
			marked := w
			w = plainBraces.Replace(w)
			first := lead == len(words)
			joined = false
			if n := len(words) - lead; !quoted && (w == "do" || w == "{") && (n == 1 || n == 2) && (words[lead] == "for" || words[lead] == "select") {
				words, lead = nil, 0 // `for ((..)) do`, `for i do`
				continue
			}
			switch {
			case !quoted && (r.at(0) == '<' || r.at(0) == '>') && reNumbered.MatchString(w):
				continue
			case strings.HasSuffix(w, "=") && r.at(0) == '(' && reSets.MatchString(w):
				r.array()
			case quoted:
			case first && w == "[[" && !r.plain:
				test = true
			case test && w == "]]":
				words, lead, test, open = nil, 0, false, 0
				continue
			case first && w == "case":
				cases++
			case first && w == "esac" && cases > 0:
				cases--
			}
			switch {
			case reSets.MatchString(w) || strings.IndexByte(marked, markComma) < 0:
				words = append(words, w)
			default:
				words = append(words, r.braces(marked)...)
			}
			if n := len(blocks); first && !quoted && opens[w] != "" {
				blocks = append(blocks, block{word: w, ran: len(r.ran), in: pipe, base: base})
				if len(pipe) > 0 {
					base = pipe
				}
			} else if first && !quoted && n > 0 && opens[blocks[n-1].word] == w {
				base = blocks[n-1].base
				group = r.printed(blocks[n-1].in, blocks[n-1].ran)
				blocks = blocks[:n-1]
			}
			if first && before[w] {
				lead++
			}
		}
	}
	last = true
	flush(';')
}

func (r *reader) lineEnd() int {
	if n := strings.IndexByte(r.s[r.i:], '\n'); n >= 0 {
		return r.i + n
	}
	return len(r.s)
}

// emptyList reads the `()` of a function.
func (r *reader) emptyList() bool {
	j := r.i + 1
	for j < len(r.s) && (r.s[j] == ' ' || r.s[j] == '\t') {
		j++
	}
	if j >= len(r.s) || r.s[j] != ')' {
		return false
	}
	r.i = j + 1
	return true
}

// array reads the list of `name=( ... )`: words, no commands.
func (r *reader) array() {
	r.i++
	for r.i < len(r.s) && !r.cut {
		switch c := r.s[r.i]; {
		case c == ')':
			r.i++
			return
		case c == '#':
			r.i = r.lineEnd()
		case strings.IndexByte(" \t\n;&|(", c) >= 0, (c == '<' || c == '>') && r.at(1) != '(':
			r.i++
		default:
			r.word()
		}
	}
}

// sum reads `(( ... ))` from its first bracket on, when it is one: nothing in it runs but substitutions, and < and > compare.
// `((a); (b))` is not one: the bracket that closes the inner list is not followed by another.
func (r *reader) sum() bool {
	open := 0
	for j := r.i + 2; j < len(r.s) && r.steps < maxSteps; j++ {
		r.steps++
		switch c := r.s[j]; c {
		case '\\':
			j++
		case '\'', '"':
			for j++; j < len(r.s) && r.s[j] != c; j++ {
				r.steps++
				if r.s[j] == '\\' && c == '"' {
					j++
				}
			}
		case '(':
			open++
		case ')':
			if open--; open >= 0 {
				continue
			}
			if j+1 >= len(r.s) || r.s[j+1] != ')' {
				return false
			}
			text := r.s[r.i+2 : j]
			r.i = j + 2
			r.inside(func() { r.expansions(text) })
			return true
		}
	}
	return false
}

// expansions reads only the substitutions of a text.
func (r *reader) expansions(text string) {
	(&reader{s: text, found: r.found, depth: r.depth, plain: r.plain, by: r.by}).text(&strings.Builder{}, 0)
}

// redirect reads a redirection from its first sign on, with its word.
func (r *reader) redirect() {
	out, copies := true, false
	switch rest := r.s[r.i:]; {
	case strings.HasPrefix(rest, "&>>"):
		r.i += 3
	case strings.HasPrefix(rest, "&>"), strings.HasPrefix(rest, ">>"), strings.HasPrefix(rest, "<>"):
		r.i += 2
	case strings.HasPrefix(rest, ">&"):
		r.i += 2
		copies = true
	case strings.HasPrefix(rest, "<<<"):
		r.i += 3
		out = false
	case strings.HasPrefix(rest, "<<"):
		r.i += 2
		d := heredoc{dash: r.at(0) == '-'}
		if d.dash {
			r.i++
		}
		r.blanks()
		d.end, d.quoted = r.word()
		d.end = plainBraces.Replace(d.end)
		r.docs = append(r.docs, d)
		return
	case strings.HasPrefix(rest, "<&"):
		r.i += 2
		out = false
	default:
		r.i++
		out = rest[0] == '>'
	}
	if out && r.at(0) == '|' {
		r.i++
	}
	r.blanks()
	w, _ := r.word()
	w = plainBraces.Replace(w)
	if w == "" && r.grows && len(r.fed) > 0 {
		w = "{}" // the name comes at the end of the text
	}
	if !out || w == "" || copies && reDescriptor.MatchString(w) {
		return
	}
	r.cmds = append(r.cmds, Cmd{Op: ">", Words: []string{w}, By: r.by, Fed: r.fed})
	if f, ok := strings.CutPrefix(w, "!"); ok { // zsh writes `>! file` too
		if f == "" {
			r.blanks()
			at := r.i
			f, _ = r.word()
			f, r.i = plainBraces.Replace(f), at // for another shell it is an argument
		}
		if f != "" {
			r.cmds = append(r.cmds, Cmd{Op: ">", Words: []string{f}, By: r.by, Fed: r.fed})
		}
	}
}

func (r *reader) blanks() {
	for r.i < len(r.s) {
		switch {
		case r.s[r.i] == ' ' || r.s[r.i] == '\t':
			r.i++
		case r.s[r.i] == '\\' && r.at(1) == '\n':
			r.i += 2
		default:
			return
		}
	}
}

// bodies reads the here-documents that the line before named. closed: the text is in a ( ), whose end may follow an end word.
func (r *reader) bodies(closed bool) {
	docs := r.docs
	r.docs = nil
	for _, d := range docs {
		if !r.hasLine(d.end) {
			continue // no end: read on, so that nothing after it is lost
		}
		start := r.i
		var body strings.Builder
		ended := false
		for r.i < len(r.s) && !ended {
			from, end := r.i, r.lineEnd()
			line := r.s[from:end]
			for !d.quoted && end < len(r.s) && oddBackslashes(line) {
				r.i = end + 1
				end = r.lineEnd()
				line = line[:len(line)-1] + r.s[r.i:end]
			}
			r.i = min(end+1, len(r.s))
			if d.dash {
				line = strings.TrimLeft(line, "\t")
			}
			if line == d.end {
				ended = true
			} else if closed && strings.HasPrefix(line, d.end+")") {
				r.i, ended = from+strings.Index(r.s[from:], d.end+")")+len(d.end), true
			} else if !d.quoted {
				body.WriteString(line)
				body.WriteByte('\n')
			}
		}
		if !ended {
			r.i = start
			continue
		}
		if !d.quoted {
			r.expansions(body.String())
		}
	}
}

// hasLine: a line that can end a here-document with this end word follows.
func (r *reader) hasLine(end string) bool {
	if r.lines == nil {
		r.lines = map[string]int{}
		at := 0
		add := func(l string) {
			l = strings.TrimLeft(l, "\t")
			r.lines[l] = at
			if n := strings.IndexByte(l, ')'); n >= 0 {
				r.lines[l[:n]] = at
			}
		}
		var b strings.Builder
		for _, l := range strings.SplitAfter(r.s, "\n") {
			at += len(l)
			l = strings.TrimSuffix(l, "\n")
			add(l)
			if oddBackslashes(l) {
				b.WriteString(l[:len(l)-1])
			} else if b.Len() > 0 {
				add(b.String() + l)
				b.Reset()
			}
		}
	}
	return r.lines[strings.TrimLeft(end, "\t")] > r.i
}

func oddBackslashes(line string) bool {
	return (len(line)-len(strings.TrimRight(line, `\`)))%2 == 1
}

// word reads one word. Its unquoted braces and commas are marks. quoted: a part of it is.
func (r *reader) word() (string, bool) {
	var b strings.Builder
	quoted := false
	for r.i < len(r.s) && !r.cut {
		switch c, next := r.s[r.i], r.at(1); c {
		case ' ', '\t', '\n', ';', '&', '|', '(', ')':
			return b.String(), quoted
		case '<', '>':
			if next != '(' {
				return b.String(), quoted
			}
			start := r.i
			r.i += 2
			r.inside(func() { r.list(true, nil) })
			b.WriteString(r.s[start:r.i])
		case '\\':
			r.i = min(r.i+2, len(r.s))
			switch next {
			case '\n':
			case 0:
				b.WriteByte(c)
			default:
				quoted = true
				b.WriteByte(next)
			}
		case '\'':
			quoted = true
			r.i++
			n := strings.IndexByte(r.s[r.i:], c)
			if n < 0 {
				n = len(r.s) - r.i
			}
			b.WriteString(r.s[r.i : r.i+n])
			r.i = min(r.i+n+1, len(r.s))
		case '"':
			quoted = true
			r.i++
			r.text(&b, c)
		case '$':
			switch {
			case next == '\'' && !r.plain:
				quoted = true
				r.i += 2
				r.ansi(&b)
			case next == '"': // a text to translate
				quoted = true
				r.i += 2
				r.text(&b, next)
			default:
				r.expansion(&b, false)
			}
		case '`':
			r.expansion(&b, false)
		case '{':
			r.i++
			b.WriteByte(markOpen)
		case ',':
			r.i++
			b.WriteByte(markComma)
		case '}':
			r.i++
			b.WriteByte(markClose)
		default:
			r.i++
			b.WriteByte(c)
		}
	}
	return b.String(), quoted
}

// text reads what stands in double quotes, to the end sign; 0 is the end of the text, for the body of a here-document.
func (r *reader) text(b *strings.Builder, end byte) {
	for r.i < len(r.s) && !r.cut {
		switch c, next := r.s[r.i], r.at(1); {
		case c == end && end != 0:
			r.i++
			return
		case c == '\\' && next != 0:
			r.i += 2
			if next == '\n' {
				continue
			}
			if strings.IndexByte("$`\"\\", next) < 0 {
				b.WriteByte(c)
			}
			b.WriteByte(next)
		case c == '$' || c == '`':
			r.expansion(b, true)
		default:
			r.i++
			b.WriteByte(c)
		}
	}
}

// ansi reads $'...' behind its first quote. A zero in it ends the text, and the rest is dropped.
func (r *reader) ansi(b *strings.Builder) {
	length, ended := 0, false
	write := func(v rune, wide bool) {
		if v == 0 && !ended {
			length, ended = b.Len(), true
		}
		if wide {
			b.WriteRune(v)
		} else {
			b.WriteByte(byte(v))
		}
	}
	defer func() {
		if ended {
			kept := b.String()[:length]
			b.Reset()
			b.WriteString(kept)
		}
	}()
	for r.i < len(r.s) {
		c, next := r.s[r.i], r.at(1)
		switch {
		case c == '\'':
			r.i++
			return
		case c != '\\' || next == 0:
			r.i++
			b.WriteByte(c)
		default:
			v, wide, rest, err := strconv.UnquoteChar(r.s[r.i:min(r.i+12, len(r.s))], 0)
			if err == nil {
				r.i = min(r.i+12, len(r.s)) - len(rest)
				write(v, wide)
				continue
			}
			r.i += 2
			v, n := short(next, r.s[r.i:])
			r.i += n
			write(v, next == 'u' || next == 'U')
		}
	}
}

// short is a character that the shell writes with fewer digits than Go does: \x9, \7, \u41, \cA, \e. n digits are read.
func short(c byte, rest string) (v rune, n int) {
	most, base := 0, 16
	switch {
	case c >= '0' && c <= '7':
		v, most, base = rune(c-'0'), 2, 8
	case c == 'x':
		most = 2
	case c == 'u':
		most = 4
	case c == 'U':
		most = 8
	case c == 'c' && rest != "":
		return rune(rest[0] & 0x1f), 1
	case c == 'e' || c == 'E':
		return 0x1b, 0
	default:
		return rune(c), 0
	}
	for n < most && n < len(rest) {
		d, err := strconv.ParseUint(rest[n:n+1], base, 8)
		if err != nil {
			break
		}
		v = v*rune(base) + rune(d)
		n++
	}
	return v, n
}

// expansion reads what a $ or a backquote begins, and leaves it in the word as it is written. quoted: it is in double quotes.
func (r *reader) expansion(b *strings.Builder, quoted bool) {
	start := r.i
	switch {
	case r.s[r.i] == '`':
		var in strings.Builder
		for r.i++; r.i < len(r.s) && r.s[r.i] != '`'; r.i++ {
			if r.s[r.i] == '\\' && r.i+1 < len(r.s) {
				if r.i++; strings.IndexByte("$`\\", r.s[r.i]) < 0 && !(quoted && r.s[r.i] == '"') {
					in.WriteByte('\\')
				}
			}
			in.WriteByte(r.s[r.i])
		}
		r.i = min(r.i+1, len(r.s))
		r.again(in.String(), true, nil)
	case r.at(1) == '(':
		r.i++
		if r.at(1) != '(' || !r.sum() {
			r.i++
			r.inside(func() { r.list(true, nil) })
		}
	case r.at(1) == '{':
		r.i += 2
		from := r.i
		r.inside(func() { r.parameter(quoted) })
		if from < r.i && strings.IndexByte(" \t\n|", r.s[from]) >= 0 { // ${ command; } of bash 5.3
			r.again(strings.TrimLeft(strings.TrimSuffix(r.s[from:r.i], "}"), "| \t\n"), false, nil)
		}
	default:
		r.i++
	}
	b.WriteString(r.s[start:r.i])
}

// parameter reads ${...} behind its brace. quoted: it is in double quotes, where a single quote is a letter.
func (r *reader) parameter(quoted bool) {
	drop := &strings.Builder{}
	for r.i < len(r.s) && !r.cut {
		switch c := r.s[r.i]; c {
		case '}':
			r.i++
			return
		case '\\':
			r.i = min(r.i+2, len(r.s))
		case '"':
			r.i++
			r.text(drop, c)
		case '\'':
			r.i++
			if !quoted {
				n := strings.IndexByte(r.s[r.i:], c)
				if n < 0 {
					n = len(r.s) - r.i - 1
				}
				r.i += n + 1
			}
		case '$', '`':
			if !quoted && !r.plain && c == '$' && r.at(1) == '\'' {
				r.i += 2
				r.ansi(drop)
				continue
			}
			r.expansion(drop, quoted)
		default:
			r.i++
		}
	}
}

// braces are the words that a word with braces makes: a{b,c} is ab and ac. The shell drops one that is empty.
func (r *reader) braces(w string) []string {
	out := []string{""}
	if strings.Count(w, "\xfd") > 100 || !spread(w, &out, 0) {
		r.cut = true
		return nil
	}
	var words []string
	for _, w := range out {
		if w != "" {
			words = append(words, plainBraces.Replace(w))
		}
	}
	return words
}

// spread adds what w makes to every word of out; false when that is more than a thousand words.
func spread(w string, out *[]string, depth int) bool {
	add := func(s string) {
		for i := range *out {
			(*out)[i] += s
		}
	}
	for w != "" {
		open := strings.IndexByte(w, markOpen)
		if open < 0 {
			add(w)
			return true
		}
		add(w[:open])
		level, from, parts := 0, open+1, []string(nil)
		end := -1
		for i := open; i < len(w) && end < 0; i++ {
			switch w[i] {
			case markOpen:
				level++
			case markComma:
				if level == 1 {
					parts = append(parts, w[from:i])
					from = i + 1
				}
			case markClose:
				if level--; level == 0 {
					end = i
				}
			}
		}
		if end < 0 || parts == nil { // no list: the brace is a letter
			add("{")
			w = w[open+1:]
			continue
		}
		var made, all []string
		for _, p := range append(parts, w[from:end]) {
			one := []string{""}
			if depth > 8 || !spread(p, &one, depth+1) {
				return false
			}
			made = append(made, one...)
		}
		if len(*out)*len(made) > 1000 {
			return false
		}
		for _, a := range *out {
			for _, b := range made {
				all = append(all, a+b)
			}
		}
		*out, w = all, w[end+1:]
	}
	return true
}
