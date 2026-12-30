// SPDX-License-Identifier: Apache-2.0

package shellcmd

import (
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// The guard's reading. The other two ask what a record proves, and take a word as it was written. The guard asks what a line
// may do before it runs, so it reads each word as the shell hands it to the program: `\rm`, `r"m"` and `$'rm'` are rm. It
// reads the text of an `eval` too, and every file that a redirection opens for writing, at any depth.

// Given lists the commands of a line, with the words and assignments as the program gets them, and the files that its
// redirections write to. What the shell works out itself ($x, a pattern, a substitution) stays as written. A command with
// Never set is listed too: that reading is about proof, and here only the person's safety counts. Where file names have no
// case, a program is listed in one spelling (FileName).
func Given(line string) (cmds []Cmd, writes []string) {
	gc := 0
	r := &reading{lenient: true, given: true}
	cmds = parseScript(line, 0, inherit{allAnd: true, exitIsCall: true}, &gc, r)
	for i := range cmds {
		cmds[i].Words = program(cmds[i].Words)
	}
	return cmds, r.writes
}

// reading says how a line is read.
type reading struct {
	lenient bool
	given   bool     // the guard's reading
	writes  []string // given: the files that redirections write to
}

func (r *reading) prepare(text string) string {
	if !r.given {
		return prepare(text)
	}
	return cutHeredocs(joinLines(strings.ReplaceAll(text, "\r\n", "\n")))
}

func (r *reading) words(ws []string) []string {
	if !r.given {
		return unqAll(ws)
	}
	out := make([]string, len(ws))
	for i, w := range ws {
		out[i] = given(w)
	}
	return out
}

// joinLines takes out a backslash before a line break, with the break, as the shell does: the two halves of a word become
// one. A backslash that is itself escaped joins nothing.
func joinLines(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] == '\\' && i+1 < len(s) {
			if s[i+1] != '\n' {
				b.WriteString(s[i : i+2])
			}
			i++
			continue
		}
		b.WriteByte(s[i])
	}
	return b.String()
}

// given is a word without its quotes and backslashes, as the shell takes them off.
func given(w string) string {
	const ansi = '$' // $'...'
	var b strings.Builder
	var quote byte
	for i := 0; i < len(w); i++ {
		c, next := w[i], byte(0)
		if i+1 < len(w) {
			next = w[i+1]
		}
		switch {
		case quote == '\'' && c != '\'':
			b.WriteByte(c)
		case quote == ansi && c == '\\' && next != 0:
			r, wide, rest, err := strconv.UnquoteChar(w[i:], 0)
			switch {
			case err != nil: // \' and what only the shell knows
				b.WriteByte(next)
				i++
				continue
			case wide:
				b.WriteRune(r)
			default:
				b.WriteByte(byte(r))
			}
			i = len(w) - len(rest) - 1
		case (quote == '\'' || quote == ansi) && c == '\'':
			quote = 0
		case quote == ansi:
			b.WriteByte(c)
		case c == '\\' && next != 0:
			if quote == '"' && !strings.ContainsRune("$`\"\\", rune(next)) {
				b.WriteByte(c)
			}
			b.WriteByte(next)
			i++
		case c == '"' && quote == '"':
			quote = 0
		case c == '"' || c == '\'' && quote == 0:
			quote = c
		case c == '$' && quote == 0 && next == '\'':
			quote = ansi
			i++
		case c == '$' && quote == 0 && next == '"': // a text to translate
		default:
			b.WriteByte(c)
		}
	}
	return b.String()
}

// reOpens is a redirection that opens a file for writing, whatever descriptor it is for: `>f`, `2>>f`, `&>f`, `>|f`, `<>f`, and
// `>&f`, which is one when f is no descriptor.
var reOpens = regexp.MustCompile(`^(?:\d+|&|\{\w+\})?(>>|>&|>|<>)(.*)$`)

var reDescriptor = regexp.MustCompile(`^(?:\d+-?|-)$`)

func opened(toks []string) []string {
	var out []string
	for i, t := range toks {
		m := reOpens.FindStringSubmatch(t)
		if m == nil {
			continue
		}
		f := m[2]
		next := i + 1
		if f == "" && m[1] == ">" && next < len(toks) && toks[next] == "|" { // Tokens parts `>|`
			next++
		}
		if f == "" && next < len(toks) && !cmdOps[toks[next]] {
			f = toks[next]
		}
		if f = given(f); f != "" && !(m[1] == ">&" && reDescriptor.MatchString(f)) && !slices.Contains(out, f) {
			out = append(out, f)
		}
	}
	return out
}
