// SPDX-License-Identifier: Apache-2.0

// Package shellcmd reads a recorded shell command line and says which of its commands must have run.
//
// It is the one matcher behind `onedroid witness` (does the record hold the command a claim cites?) and the verdict
// (did a test run, was a commit made?). It works as an allowlist. A command is PLAIN only when it is a top-level simple
// command that must have run: the whole line, a part of a list joined by `&&` when the record shows the call
// succeeded, a part after `;` or a line break when no earlier part can stop the line, with leading VAR=value words that
// cannot change what runs, and trailing pipes and redirections. Everything else that textually holds the command is
// either one that cannot have run (Never: after `false &&`, `||`, exit, in a branch that is never taken, in a function
// that is never called, in a heredoc, a comment or an argument) or one whose Unproven list says that whether it ran
// is not proven by the record (inside if/while/for/case, a function that is called, `{ }`, `( )`, `$( )`, behind
// timeout/nice/env/xargs/sudo/!, in the background, after a set -e or a conditional exit).
//
// The record keeps a command with white space folded to one space, so a line break cannot be told from a space in it:
// text that still holds line breaks (the verdict reads the transcript's command) is read with them.
package shellcmd

import (
	"regexp"
	"strconv"
	"strings"
)

// Messages. The witness shows them; tests look for the words.
const (
	MsgAnd  = "the part you cite is after &&: it ran only if what came before succeeded"
	MsgOr   = "the part you cite is after ||: it runs only if what came before failed"
	MsgExit = "the part you cite comes after exit or return in that command line: it never ran"
)

func unproven(where string) string { return where + ": whether it ran is not proven by the record" }

// Cmd is one simple command of a command line.
type Cmd struct {
	Words       []string   // the program and its arguments; assignments and redirections left out
	Assign      []string   // leading VAR=value words
	Op          string     // the connector before it in its list: "", "&&", "||", ";", "|", "|&", "&", "\n"
	Group       int        // the script it belongs to (the line, or a bash -c argument); -1 for a command read through a wrapper
	Seq         int        // its place in the Group
	Never       string     // why it cannot have run; "" when it may have
	Doubt       []string   // why it is not proven to have run; empty when it must have, given AfterAnd and Stop
	OKDoubt     []string   // doubts that fall away when the call succeeded and its exit status is this command's (lenient reading: timeout)
	AfterAnd    bool       // it is after && only: it ran if what came before succeeded
	AllAnd      bool       // the line joins its parts with && alone, so exit status 0 shows every part ran
	ExitIsCall  bool       // its exit status is the call's (only && or | follow it)
	Stop        string     // an earlier part may have ended the line
	StopFailing bool       // ... and only by an `exit N` that would have made the call fail
	Settings    []string   // names of leading assignments that may change what runs (GOFLAGS ...)
	PipeNotLast bool       // a pipe follows it and pipefail is not set: the call's exit status is a later stage's, not its own
	PipeRest    [][]string // the words of each later stage of that pipe (and of a pipe that holds the script it is in)
	Fed         [][]string // Given: the words of each earlier command of its pipe, whose output it gets as arguments (xargs)
	In          [][]string // Given: the words of each earlier command of its pipe, whose output comes to its input
	By          *Options   // Given: what the options of each xargs, parallel or find that starts it say; these can put words in that the line does not show
	Grows       bool       // Given: ... and more words at its end
	Then        bool       // Given: a && follows it, so what comes next runs only when it ran in this shell and succeeded

	pos       int
	depth     int
	pipeStage bool // it is a stage after a | (not the first of its pipeline)
	subs      []string
	funcName  string
	bg        bool
}

// Unproven says why the command is not proven to have run, given whether the record shows the call succeeded. Empty:
// it ran.
func (c Cmd) Unproven(succeeded bool) []string {
	d := append([]string(nil), c.Doubt...)
	if len(c.OKDoubt) > 0 && !(succeeded && c.ExitIsCall) {
		d = append(d, c.OKDoubt...)
	}
	if c.AfterAnd && !(succeeded && c.AllAnd) {
		n := MsgAnd
		if succeeded {
			n += " (the call succeeded, but the line has operators besides &&, or a group, so that does not show this part ran)"
		} else {
			n += " (the record does not show that it did)"
		}
		d = append(d, n)
	}
	if c.Stop != "" && !(succeeded && c.StopFailing) {
		d = append(d, c.Stop)
	}
	return d
}

// Hit is a command that matches what was asked for.
type Hit struct {
	Cmd
	Extra []string // arguments after the cited ones
	Notes []string // it ran, but not exactly as cited: extra settings, a narrower set
}

// ---------------------------------------------------------------- tokens

var cmdOps = map[string]bool{"&&": true, "||": true, ";": true, "|": true, "|&": true, "&": true, "\n": true}

// Tokens splits a command line into words and operators. Quotes (and backticks) keep their text in one word, so an
// operator inside quotes is not an operator; `$(…)` stays inside its word. A comment runs to the end of its line. A
// line break is the operator "\n".
func Tokens(s string) []string {
	var toks []string
	var cur strings.Builder
	flush := func() {
		if cur.Len() > 0 {
			toks = append(toks, cur.String())
			cur.Reset()
		}
	}
	rs := []rune(s)
	var quote rune
	dollar, subshell := 0, 0
	for i := 0; i < len(rs); i++ {
		r := rs[i]
		next := rune(0)
		if i+1 < len(rs) {
			next = rs[i+1]
		}
		switch {
		case quote != 0:
			cur.WriteRune(r)
			if r == '\\' && quote == '"' && i+1 < len(rs) {
				i++
				cur.WriteRune(rs[i])
			} else if r == quote {
				quote = 0
			}
		case r == '\\' && i+1 < len(rs):
			cur.WriteRune(r)
			i++
			cur.WriteRune(rs[i])
		case r == '\'' || r == '"' || r == '`':
			quote = r
			cur.WriteRune(r)
		case dollar > 0:
			cur.WriteRune(r)
			if r == '(' {
				dollar++
			} else if r == ')' {
				dollar--
			}
		case r == '$' && next == '(':
			cur.WriteRune(r)
			cur.WriteRune(next)
			i++
			dollar = 1
		case r == ' ' || r == '\t' || r == '\r':
			flush()
		case r == '\n':
			flush()
			toks = append(toks, "\n")
		case r == '#' && cur.Len() == 0:
			for i+1 < len(rs) && rs[i+1] != '\n' {
				i++
			}
		case r == '&' && next == '&', r == '|' && next == '|', r == '|' && next == '&':
			flush()
			toks = append(toks, string([]rune{r, next}))
			i++
		case r == ';' || r == '|':
			flush()
			toks = append(toks, string(r))
		case r == '&':
			prev := rune(0)
			if cur.Len() > 0 {
				p := []rune(cur.String())
				prev = p[len(p)-1]
			}
			if prev == '>' || prev == '<' || next == '>' { // 2>&1, >&2, &>file
				cur.WriteRune(r)
				break
			}
			flush()
			toks = append(toks, "&")
		case r == '(' && cur.Len() == 0:
			toks = append(toks, "(")
			subshell++
		case r == ')' && subshell > 0:
			flush()
			toks = append(toks, ")")
			subshell--
		default:
			cur.WriteRune(r)
		}
	}
	flush()
	return toks
}

var reHeredoc = regexp.MustCompile(`<<-?[ \t]*(?:'([^'\n]+)'|"([^"\n]+)"|\\?([A-Za-z_][A-Za-z0-9_]*))`)

// inertRedirect replaces a heredoc operator once its body is cut out: a redirection the parser drops.
const inertRedirect = "</dev/stdin"

// prepare joins continued lines and cuts heredoc bodies out. With line breaks in the text the body is the lines up to
// the line holding the delimiter; in folded text (the record's) it is everything up to the delimiter word, and a
// command after the delimiter starts a new line. A heredoc with no delimiter (a cut command) drops the rest.
func prepare(s string) string {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	s = strings.ReplaceAll(s, "\\\n", " ")
	for guard := 0; guard < 32; guard++ {
		loc, delim := -1, ""
		var a, b int
		for _, m := range reHeredoc.FindAllStringSubmatchIndex(s, -1) {
			if m[0] > 0 && s[m[0]-1] == '<' {
				continue // <<<
			}
			a, b = m[0], m[1]
			for k := 2; k <= 6; k += 2 {
				if m[k] >= 0 {
					delim = s[m[k]:m[k+1]]
				}
			}
			loc = a
			break
		}
		if loc < 0 {
			return s
		}
		if strings.Contains(s, "\n") {
			end := strings.Index(s[b:], "\n")
			if end < 0 {
				s = s[:a] + inertRedirect
				continue
			}
			end += b
			rest := s[end+1:]
			cut := -1
			off := 0
			for _, ln := range strings.SplitAfter(rest, "\n") {
				if strings.TrimSpace(ln) == delim {
					cut = off + len(ln)
					break
				}
				off += len(ln)
			}
			if cut < 0 {
				s = s[:a] + inertRedirect + s[b:end]
				continue
			}
			s = s[:a] + inertRedirect + s[b:end+1] + rest[cut:]
			continue
		}
		re := regexp.MustCompile(`(?:^|\s)` + regexp.QuoteMeta(delim) + `(?:\s|$)`)
		m := re.FindStringIndex(s[b:])
		if m == nil {
			s = s[:a] + inertRedirect
			continue
		}
		s = s[:a] + inertRedirect + " ; " + s[b+m[1]:]
	}
	return s
}

// ---------------------------------------------------------------- one simple command

var (
	reAssign = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*=`)
	reRedir  = regexp.MustCompile(`^(?:\d*[<>]|&>)`)
	reBare   = regexp.MustCompile(`^(?:\d*>>?|\d*<|&>>?|\d*<<<?-?|\d*>\||<>)$`)
	reIdent  = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_.-]*$`)
)

// benignVars cannot change which command runs or what it does with the cited arguments.
var benignVars = map[string]bool{"CGO_ENABLED": true, "GOOS": true, "GOARCH": true, "GO111MODULE": true, "CI": true, "NO_COLOR": true,
	"FORCE_COLOR": true, "LANG": true, "LANGUAGE": true, "TZ": true, "TERM": true, "GOCACHE": true, "GOPATH": true, "GOPROXY": true,
	"GOSUMDB": true, "GONOSUMDB": true, "GOPRIVATE": true, "GONOPROXY": true, "GOTOOLCHAIN": true, "GOMAXPROCS": true, "GOGC": true,
	"NODE_ENV": true, "PYTHONDONTWRITEBYTECODE": true, "PYTHONUNBUFFERED": true, "HOME": true, "TMPDIR": true, "VALOR_HOME": true,
	"CLAUDE_CONFIG_DIR": true, "XDG_CONFIG_HOME": true, "XDG_CACHE_HOME": true, "XDG_DATA_HOME": true, "GIT_CONFIG_GLOBAL": true}

// pathVars change what the command word runs.
var pathVars = map[string]bool{"PATH": true, "LD_PRELOAD": true, "LD_LIBRARY_PATH": true, "BASH_ENV": true, "ENV": true, "SHELL": true, "IFS": true,
	"GOROOT": true, "DYLD_INSERT_LIBRARIES": true, "DYLD_LIBRARY_PATH": true}

// splitCommand takes the redirections and the leading assignments off the words of one simple command.
func splitCommand(raw []string) (words, assigns []string) {
	var ws []string
	for k := 0; k < len(raw); k++ {
		t := raw[k]
		if reRedir.MatchString(t) {
			if reBare.MatchString(t) {
				k++
			}
			continue
		}
		ws = append(ws, t)
	}
	for len(ws) > 0 && reAssign.MatchString(ws[0]) {
		assigns = append(assigns, ws[0])
		ws = ws[1:]
	}
	return ws, assigns
}

func unq(w string) string {
	if len(w) >= 2 && (w[0] == '\'' || w[0] == '"') && w[len(w)-1] == w[0] {
		return w[1 : len(w)-1]
	}
	return w
}

func unqAll(ws []string) []string {
	out := make([]string, len(ws))
	for i, w := range ws {
		out[i] = unq(w)
	}
	return out
}

// substitutions lists the text of every $(…) and `…` in a word that is not in single quotes.
func substitutions(w string) []string {
	var out []string
	rs := []rune(w)
	inS, inD := false, false
	for i := 0; i < len(rs); i++ {
		r := rs[i]
		switch {
		case r == '\\' && !inS:
			i++
		case r == '\'' && !inD:
			inS = !inS
		case r == '"' && !inS:
			inD = !inD
		case inS:
		case r == '`':
			j := i + 1
			for j < len(rs) && rs[j] != '`' {
				if rs[j] == '\\' {
					j++
				}
				j++
			}
			if j <= len(rs) && j > i+1 {
				out = append(out, string(rs[i+1:min(j, len(rs))]))
			}
			i = j
		case r == '$' && i+1 < len(rs) && rs[i+1] == '(':
			depth, j := 1, i+2
			for j < len(rs) && depth > 0 {
				switch rs[j] {
				case '(':
					depth++
				case ')':
					depth--
				}
				j++
			}
			end := j - 1
			if depth > 0 {
				end = len(rs)
			}
			out = append(out, string(rs[i+2:end]))
			i = j - 1
		}
	}
	return out
}

var shells = map[string]bool{"sh": true, "bash": true, "zsh": true, "dash": true, "ksh": true}

func base(w string) string {
	if i := strings.LastIndex(w, "/"); i >= 0 {
		return w[i+1:]
	}
	return w
}

// dashC: the script of `sh -c SCRIPT` (also bash, zsh, dash; -lc, -ec ...).
func dashC(words []string) (string, bool) {
	if len(words) < 3 || !shells[base(words[0])] {
		return "", false
	}
	for i := 1; i+1 < len(words); i++ {
		if strings.HasPrefix(words[i], "-") && !strings.HasPrefix(words[i], "--") && strings.HasSuffix(words[i], "c") {
			return words[i+1], true
		}
		if !strings.HasPrefix(words[i], "-") {
			return "", false
		}
	}
	return "", false
}

// stripWrapper reads the command a wrapper runs. transparent: the wrapper changes nothing (time).
func stripWrapper(w []string) (inner []string, name string, transparent, ok bool) {
	if len(w) < 2 {
		return nil, "", false, false
	}
	name = base(w[0])
	rest := w[1:]
	skipFlags := func(withArg map[string]bool) {
		for len(rest) > 0 && strings.HasPrefix(rest[0], "-") && rest[0] != "-" {
			f := rest[0]
			rest = rest[1:]
			if f == "--" {
				return
			}
			if withArg[f] && len(rest) > 0 {
				rest = rest[1:]
			}
		}
	}
	switch name {
	case "time":
		skipFlags(map[string]bool{"-f": true, "-o": true})
		transparent = true
	case "timeout":
		skipFlags(map[string]bool{"-k": true, "-s": true})
		if len(rest) > 0 {
			rest = rest[1:] // the duration
		}
	case "nice", "ionice":
		skipFlags(map[string]bool{"-n": true, "-c": true})
	case "env":
		skipFlags(map[string]bool{"-u": true, "-C": true, "-S": true})
		for len(rest) > 0 && reAssign.MatchString(rest[0]) {
			rest = rest[1:]
		}
	case "xargs":
		skipFlags(map[string]bool{"-n": true, "-I": true, "-P": true, "-d": true, "-L": true, "-s": true, "-E": true, "-a": true, "-i": true})
	case "sudo", "doas":
		skipFlags(map[string]bool{"-u": true, "-g": true, "-C": true, "-h": true, "-p": true, "-r": true, "-t": true, "-U": true})
	case "command":
		if strings.HasPrefix(rest[0], "-") && (strings.Contains(rest[0], "v") || strings.Contains(rest[0], "V")) {
			return nil, "", false, false
		}
		skipFlags(nil)
	case "nohup", "exec", "builtin", "stdbuf", "setsid", "chrt", "taskset":
		skipFlags(nil)
	default:
		return nil, "", false, false
	}
	if len(rest) == 0 {
		return nil, "", false, false
	}
	return rest, name, transparent, true
}

// ---------------------------------------------------------------- the line

type frame struct {
	kind, phase string // top, if, loop, case, brace, sub
	until       bool
	condN       int
	condLit     string
	done        bool
	never       string
	funcName    string
	and, or     bool
	chainNever  string
	lastLit     string
}

type fnInfo struct{ called bool }

type parser struct {
	frames       []*frame
	cmds         []Cmd
	funcs        map[string]*fnInfo
	pendFn       string
	neg          bool
	afterPipe    bool
	dead         string
	maybeStop    string
	stopFailing  bool
	deferStop    bool
	sawCompound  bool
	scriptDoubt  []string // why every command of the script is unproven (a function, an alias, an assignment ...)
	pipefail     bool
	opsNotAnd    []int // positions of ; \n || & (the line goes on after them)
	opsNotAndOrP []int // ... and | |& too
	lenient      bool  // the lenient reading (see lenient.go)
}

func (p *parser) top() *frame { return p.frames[len(p.frames)-1] }

func (p *parser) push(f *frame) {
	p.frames = append(p.frames, f)
	p.sawCompound = true
	if f.funcName != "" && p.funcs[f.funcName] == nil {
		p.funcs[f.funcName] = &fnInfo{}
	}
}

func (p *parser) pop(kind string) {
	if len(p.frames) > 1 && p.top().kind == kind {
		p.frames = p.frames[:len(p.frames)-1]
		p.top().lastLit = ""
	}
}

func (f *frame) reason() (never, doubt string) {
	switch f.kind {
	case "if":
		switch f.phase {
		case "cond":
			return f.never, unproven("it is in the condition of an if")
		case "then":
			return f.never, unproven("it is in the body of an if (it runs only if the condition held)")
		default:
			return f.never, unproven("it is in the else branch of an if (it runs only if the condition failed)")
		}
	case "loop":
		if f.phase == "cond" {
			return "", unproven("it is in the condition of a loop")
		}
		return f.never, unproven("it is in the body of a loop (it may run zero times)")
	case "case":
		return "", unproven("it is in a case branch")
	case "brace":
		if f.funcName != "" {
			return "", ""
		}
		return "", unproven("it is in a { } group")
	case "sub":
		if f.funcName != "" {
			return "", ""
		}
		return "", unproven("it is in a ( ) subshell")
	}
	return "", ""
}

func lit(words []string) string {
	if len(words) != 1 {
		return ""
	}
	switch words[0] {
	case "true", ":":
		return "true"
	case "false":
		return "false"
	}
	return ""
}

func setsErrexit(w []string) bool {
	for i, a := range w[1:] {
		if strings.HasPrefix(a, "-") && !strings.HasPrefix(a, "--") && strings.ContainsRune(a, 'e') {
			return true
		}
		if a == "-o" && i+2 < len(w) && w[i+2] == "errexit" {
			return true
		}
	}
	return false
}

// setsPipefail: `set -o pipefail`, `set -eo pipefail`.
func setsPipefail(w []string) bool {
	for i, a := range w[1:] {
		if a == "pipefail" && i >= 0 {
			prev := w[i]
			if strings.HasPrefix(prev, "-") && !strings.HasPrefix(prev, "--") && strings.ContainsRune(prev, 'o') {
				return true
			}
		}
	}
	return false
}

func nonzeroExit(w []string) bool {
	if len(w) < 2 {
		return false
	}
	n, err := strconv.Atoi(w[1])
	return err == nil && n != 0
}

func (p *parser) addStop(msg string, failing bool) {
	if p.maybeStop == "" {
		p.maybeStop, p.stopFailing = msg, failing
		return
	}
	p.stopFailing = p.stopFailing && failing
}

func (p *parser) simple(raw []string, pos int, op string) {
	f := p.top()
	words, assigns := splitCommand(raw)
	c := Cmd{Words: unqAll(words), Assign: assigns, Op: op, pos: pos, depth: len(p.frames) - 1, pipeStage: p.afterPipe}
	for _, w := range raw {
		c.subs = append(c.subs, substitutions(w)...)
	}
	for _, a := range assigns {
		name := a[:strings.Index(a, "=")]
		switch {
		case benignVars[name] || strings.HasPrefix(name, "LC_"):
		case pathVars[name]:
			c.Doubt = append(c.Doubt, unproven(name+"= changes what runs"))
		case p.lenient && !flagishVar(name):
		default:
			c.Settings = append(c.Settings, name)
		}
	}
	if n := scriptNote(c.Words, assigns); n != "" {
		p.scriptDoubt = addDoubt(p.scriptDoubt, n)
	}
	// where it sits
	for _, fr := range p.frames {
		n, d := fr.reason()
		if n != "" && c.Never == "" {
			c.Never = n
		}
		if d != "" {
			c.Doubt = append(c.Doubt, d)
		}
		if fr.funcName != "" {
			c.funcName = fr.funcName
		}
	}
	if c.Never == "" && f.chainNever != "" {
		c.Never = f.chainNever
	}
	if c.Never == "" && f.or {
		c.Never = MsgOr
	}
	if c.Never == "" && p.dead != "" {
		c.Never = p.dead
	}
	c.AfterAnd = f.and && !f.or
	c.Stop, c.StopFailing = p.maybeStop, p.stopFailing
	if p.neg {
		c.Doubt = append(c.Doubt, unproven("it is behind !, which inverts its exit status"))
		p.neg = false
	}
	// what it does to the ones after it
	w0 := ""
	if len(c.Words) > 0 {
		w0 = c.Words[0]
		if fn := p.funcs[w0]; fn != nil && c.funcName != w0 {
			fn.called = true
		}
	}
	if c.Never == "" || c.Never == MsgOr { // `a || exit 1` may well have run its exit
		unconditional := len(p.frames) == 1 && !f.and && !f.or && f.chainNever == "" && len(c.Doubt) == 0 && !p.afterPipe
		if w0 == "set" && setsPipefail(c.Words) && unconditional {
			p.pipefail = true
		}
		switch {
		case w0 == "exit" || (w0 == "return" && c.funcName == ""):
			if unconditional {
				p.dead = MsgExit
			} else {
				p.addStop(unproven("an earlier exit or return may have ended the command line, so this part"), nonzeroExit(c.Words))
			}
		case w0 == "exec" && len(c.Words) > 1:
			if unconditional {
				p.dead = "the part you cite comes after exec in that command line: exec replaces the shell, so it never ran"
			} else {
				p.addStop(unproven("an earlier exec may have replaced the shell, so this part"), false)
			}
		case w0 == "set" && setsErrexit(c.Words):
			p.addStop(unproven("set -e is on, so a failing command before it may have ended the command line, and this part"), false)
		case w0 == "source" || w0 == "." || w0 == "eval":
			p.deferStop = true
		}
	}
	if p.afterPipe {
		f.lastLit = ""
	} else if len(assigns) == 0 {
		f.lastLit = lit(c.Words)
	}
	p.afterPipe = false
	if f.kind != "top" && f.phase == "cond" {
		f.condN++
		if f.condN == 1 && !p.afterPipe {
			f.condLit = lit(c.Words)
		} else {
			f.condLit = ""
		}
	}
	p.cmds = append(p.cmds, c)
}

// run reads the tokens of one script.
func (p *parser) run(toks []string) {
	var cur []string
	curPos, op, last := 0, "", ""
	flush := func() {
		if len(cur) > 0 {
			p.simple(cur, curPos, op)
			cur = nil
		}
	}
	resetChain := func() {
		f := p.top()
		f.and, f.or, f.chainNever, f.lastLit = false, false, "", ""
	}
	for i := 0; i < len(toks); i++ {
		t := toks[i]
		f := p.top()
		if f.phase == "head" {
			switch {
			case f.kind == "loop" && t == "do":
				f.phase = "body"
				resetChain()
				op = ""
			case f.kind == "case" && t == "in":
				f.phase = "body"
			}
			last = t
			continue
		}
		switch {
		case t == "(":
			flush()
			fr := &frame{kind: "sub", funcName: p.pendFn}
			p.pendFn = ""
			p.push(fr)
			op = ""
			last = t
			continue
		case t == ")":
			flush()
			p.pop("sub")
			op = ""
			last = t
			continue
		case cmdOps[t]:
			flush()
			if t == "\n" && (last == "&&" || last == "||" || last == "|" || last == "|&") {
				continue
			}
			switch t {
			case "&&":
				if f.lastLit == "false" {
					f.chainNever = "the part you cite is after `false &&`: it never ran"
				}
				f.and = true
				p.opsNotAndOrP = append(p.opsNotAndOrP, -1)
			case "||":
				if f.lastLit == "true" {
					f.chainNever = MsgOr
				}
				f.or = true
			case "|", "|&":
				if n := len(p.cmds); n > 0 && p.cmds[n-1].pos >= curPos && !p.pipefail {
					p.cmds[n-1].PipeNotLast = true
				}
				p.afterPipe = true
				f.lastLit = ""
			case "&":
				if n := len(p.cmds); n > 0 && p.cmds[n-1].pos >= curPos {
					p.cmds[n-1].Doubt = append(p.cmds[n-1].Doubt, unproven("it runs in the background (&)"))
				}
				resetChain()
			default: // ; and line break
				resetChain()
			}
			if t != "&&" && t != "|" && t != "|&" {
				p.opsNotAnd = append(p.opsNotAnd, i)
			}
			if t != "&&" {
				p.opsNotAndOrP = append(p.opsNotAndOrP, i)
			}
			if (t == ";" || t == "\n" || t == "&") && p.deferStop {
				p.addStop(unproven("an earlier source or eval may have ended the command line, so this part"), false)
				p.deferStop = false
			}
			op = t
			last = t
			continue
		}
		if len(cur) == 0 {
			if p.reserved(t, toks, &i, resetChain) {
				op = ""
				last = t
				continue
			}
			if f.kind == "case" && f.phase == "body" && strings.HasSuffix(t, ")") {
				last = t
				continue // a pattern
			}
			curPos = i
		}
		cur = append(cur, t)
		last = t
	}
	flush()
}

// reserved handles a shell keyword at the start of a command. It reports whether the token was one.
func (p *parser) reserved(t string, toks []string, i *int, resetChain func()) bool {
	f := p.top()
	switch t {
	case "!":
		p.neg = true
		p.sawCompound = true
		return true
	case "if":
		p.push(&frame{kind: "if", phase: "cond"})
		return true
	case "then":
		if f.kind == "if" && f.phase == "cond" {
			f.phase = "then"
			if f.never == "" && f.condLit == "false" {
				f.never = "the condition of that if is false: its body never runs"
			} else if f.never == "" && f.condLit == "true" {
				f.done = true
			}
			resetChain()
		}
		return true
	case "elif":
		if f.kind == "if" {
			f.phase, f.condN, f.condLit, f.never = "cond", 0, "", ""
			if f.done {
				f.never = "an earlier branch of that if is always taken: this one never runs"
			}
			resetChain()
		}
		return true
	case "else":
		if f.kind == "if" {
			f.phase, f.never = "else", ""
			if f.done {
				f.never = "an earlier branch of that if is always taken: the else never runs"
			}
			resetChain()
		}
		return true
	case "fi":
		p.pop("if")
		return true
	case "while", "until":
		p.push(&frame{kind: "loop", phase: "cond", until: t == "until"})
		return true
	case "for", "select":
		p.push(&frame{kind: "loop", phase: "head"})
		return true
	case "do":
		if f.kind == "loop" && f.phase == "cond" {
			f.phase = "body"
			if (!f.until && f.condLit == "false") || (f.until && f.condLit == "true") {
				f.never = "the condition of that loop makes its body never run"
			}
			resetChain()
		}
		return true
	case "done":
		p.pop("loop")
		return true
	case "case":
		p.push(&frame{kind: "case", phase: "head"})
		return true
	case "esac":
		p.pop("case")
		return true
	case "{":
		fr := &frame{kind: "brace", funcName: p.pendFn}
		p.pendFn = ""
		p.push(fr)
		return true
	case "}":
		p.pop("brace")
		return true
	case "function":
		p.scriptDoubt = addDoubt(p.scriptDoubt, lexUnproven("a function definition, which can replace a command"))
		if *i+1 < len(toks) {
			*i++
			p.pendFn = toks[*i]
			if *i+2 < len(toks) && toks[*i+1] == "(" && toks[*i+2] == ")" {
				*i += 2
			}
			p.sawCompound = true
		}
		return true
	}
	if strings.HasSuffix(t, "()") && len(t) > 2 {
		p.scriptDoubt = addDoubt(p.scriptDoubt, lexUnproven("a function definition, which can replace a command"))
		p.pendFn = t[:len(t)-2]
		p.sawCompound = true
		return true
	}
	if reIdent.MatchString(t) && *i+2 < len(toks) && toks[*i+1] == "(" && toks[*i+2] == ")" {
		p.scriptDoubt = addDoubt(p.scriptDoubt, lexUnproven("a function definition, which can replace a command"))
		p.pendFn = t
		*i += 2
		p.sawCompound = true
		return true
	}
	return false
}

// inherit is what a nested script (a bash -c argument, a substitution) takes from the command that holds it.
type inherit struct {
	never       string
	doubt       []string
	okDoubt     []string
	afterAnd    bool
	allAnd      bool
	exitIsCall  bool
	stop        string
	stopFailing bool
	pipeNotLast bool
	pipeRest    [][]string
}

const maxDepth = 3

// Parse reads a command line and lists its commands: the top-level ones first, then those read through a wrapper, a
// bash -c argument or a substitution, each with what it inherits from the command that holds it.
func Parse(line string) []Cmd { return parse(line, false) }

func parse(line string, lenient bool) []Cmd {
	gc := 0
	return parseScript(line, 0, inherit{allAnd: true, exitIsCall: true}, &gc, lenient)
}

func parseScript(text string, depth int, in inherit, gc *int, lenient bool) []Cmd {
	p := &parser{frames: []*frame{{kind: "top"}}, funcs: map[string]*fnInfo{}, lenient: lenient}
	prepared := prepare(text)
	p.run(Tokens(prepared))
	scriptNotes := addDoubt(lexNotes(text, prepared), p.scriptDoubt...)
	group := *gc
	*gc++
	maxPos := -1
	for _, c := range p.cmds {
		if c.pos > maxPos {
			maxPos = c.pos
		}
	}
	anyIn := func(list []int, lo int) bool {
		for _, o := range list {
			if o > lo && o < maxPos {
				return true
			}
		}
		return false
	}
	// a pipe does not end an && list: `a && b | c` that succeeded ran a and b (c ran too)
	allAnd := !p.sawCompound && !anyIn(p.opsNotAnd, -1)
	later := laterStages(p.cmds)
	for i := range p.cmds {
		c := &p.cmds[i]
		c.Group, c.Seq = group, i
		c.AllAnd = allAnd && in.allAnd
		c.ExitIsCall = c.depth == 0 && !anyIn(p.opsNotAnd, c.pos) && in.exitIsCall
		// the stages after it in its pipeline, and those after a pipe that holds the script it is in
		c.PipeRest = later[i]
		if in.pipeNotLast {
			c.PipeNotLast = true
			if len(c.PipeRest) == 0 {
				c.PipeRest = in.pipeRest
			} else {
				c.PipeRest = append(c.PipeRest, in.pipeRest...) // a new list: later[i] has no room
			}
		}
		if c.funcName != "" {
			if fn := p.funcs[c.funcName]; fn != nil && !fn.called {
				if c.Never == "" {
					c.Never = "it is in function " + c.funcName + ", which that command line never calls"
				}
			} else {
				c.Doubt = append(c.Doubt, unproven("it is in the body of function "+c.funcName))
			}
		}
		if in.never != "" && c.Never == "" {
			c.Never = in.never
		}
		c.Doubt = addDoubt(append(append([]string(nil), in.doubt...), c.Doubt...), scriptNotes...)
		c.OKDoubt = append(append([]string(nil), in.okDoubt...), c.OKDoubt...)
		c.AfterAnd = c.AfterAnd || in.afterAnd
		if c.Stop == "" {
			c.Stop, c.StopFailing = in.stop, in.stopFailing
		}
	}
	out := append([]Cmd(nil), p.cmds...)
	for _, c := range p.cmds {
		out = append(out, expand(c, depth, gc, c.subs, lenient)...)
	}
	return out
}

// laterStages are, for each command, the words of those behind it up to the next one that begins a pipeline and stands no
// deeper. They are parts of one list, so a long pipe costs its length, not the square of it. Nobody may change them.
func laterStages(cmds []Cmd) [][][]string {
	words := make([][]string, len(cmds))
	for i, c := range cmds {
		words[i] = append([]string{}, c.Words...)
	}
	out := make([][][]string, len(cmds))
	var begins []int // those behind i that begin a pipeline, the nearest last, each less deep than the one after it
	for i := len(cmds) - 1; i >= 0; i-- {
		end := len(cmds)
		for k := len(begins) - 1; k >= 0; k-- {
			if cmds[begins[k]].depth <= cmds[i].depth {
				end = begins[k]
				break
			}
		}
		if i+1 < end {
			out[i] = words[i+1 : end : end]
		}
		if !cmds[i].pipeStage {
			for len(begins) > 0 && cmds[begins[len(begins)-1]].depth >= cmds[i].depth {
				begins = begins[:len(begins)-1]
			}
			begins = append(begins, i)
		}
	}
	return out
}

func inheritFrom(c Cmd) inherit {
	return inherit{never: c.Never, doubt: c.Doubt, okDoubt: c.OKDoubt, afterAnd: c.AfterAnd, allAnd: c.AllAnd, exitIsCall: c.ExitIsCall, stop: c.Stop, stopFailing: c.StopFailing,
		pipeNotLast: c.PipeNotLast, pipeRest: c.PipeRest}
}

// expand reads what a command holds that runs too: the command behind a wrapper, a bash -c argument, substitutions.
func expand(c Cmd, depth int, gc *int, subs []string, lenient bool) []Cmd {
	var out []Cmd
	if depth >= maxDepth {
		return nil
	}
	for _, s := range subs {
		in := inheritFrom(c)
		in.doubt = append(append([]string(nil), in.doubt...), unproven("it is inside a command substitution"))
		in.allAnd, in.exitIsCall = false, false
		out = append(out, parseScript(s, depth+1, in, gc, lenient)...)
	}
	if script, ok := dashC(c.Words); ok {
		in := inheritFrom(c)
		if noExec(c.Words) {
			in.doubt = addDoubt(append([]string(nil), in.doubt...), unproven("it is the script of a shell started with -n, which only checks the syntax"))
		}
		out = append(out, parseScript(script, depth+1, in, gc, lenient)...)
	}
	if inner, name, transparent, ok := stripWrapper(c.Words); ok {
		d := c
		d.Words, d.Group, d.Seq = inner, -1, 0
		d.subs = nil
		if !transparent && !(lenient && lenientWrapper(&d, c, name, inner)) {
			d.Doubt = append(append([]string(nil), c.Doubt...), unproven("it runs behind "+name+", which may stop it or not run it as cited"))
			d.ExitIsCall = false
		}
		out = append(out, d)
		out = append(out, expand(d, depth, gc, nil, lenient)...)
	}
	return out
}

// ---------------------------------------------------------------- matching

type seg struct {
	words, assign []string
	op            string
}

var reservedWords = map[string]bool{"if": true, "then": true, "elif": true, "else": true, "fi": true, "while": true, "until": true,
	"for": true, "do": true, "done": true, "case": true, "esac": true, "{": true, "}": true, "function": true, "!": true}

// claimSegs splits a cited command at its operators. A cited command with a group or a keyword is not supported.
func claimSegs(claimed string) []seg {
	// word by word: one pattern over the whole text would eat the space between `<a> <b>` and leave `<b>` as written
	words := strings.Fields(claimed)
	for i, w := range words {
		if rePlaceholder.MatchString(w) {
			words[i] = placeholderWord
		}
	}
	toks := Tokens(prepare(strings.Join(words, " ")))
	var segs []seg
	var cur []string
	op := ""
	flush := func() bool {
		if len(cur) == 0 {
			return true
		}
		w, a := splitCommand(cur)
		if len(w) == 0 || reservedWords[w[0]] {
			return false
		}
		segs = append(segs, seg{words: unqAll(w), assign: a, op: op})
		cur = nil
		return true
	}
	for _, t := range toks {
		switch {
		case t == "(" || t == ")":
			return nil
		case cmdOps[t]:
			if !flush() {
				return nil
			}
			op = t
		default:
			cur = append(cur, t)
		}
	}
	if !flush() {
		return nil
	}
	return segs
}

func matchSeg(c Cmd, s seg, exact bool) ([]string, bool) {
	if len(s.words) > 1 && !strings.HasPrefix(s.words[1], "-") {
		c.Words = WithoutGoChdir(c.Words) // c is a copy: the recorded command keeps its words
	}
	if len(s.words) == 0 || len(c.Words) < len(s.words) {
		return nil, false
	}
	for i, w := range s.words {
		if i == 0 && sameProgram(w, c.Words[0]) {
			continue
		}
		if c.Words[i] != w {
			return nil, false
		}
	}
	return finishSeg(c, s, exact)
}

func finishSeg(c Cmd, s seg, exact bool) ([]string, bool) {
	for _, a := range s.assign {
		found := false
		for _, b := range c.Assign {
			if a == b {
				found = true
			}
		}
		if !found {
			return nil, false
		}
	}
	extra := c.Words[len(s.words):]
	if exact && len(extra) > 0 {
		return nil, false
	}
	return extra, true
}

func settingsNotes(c Cmd, cited []string) []string {
	var names []string
outer:
	for _, n := range c.Settings {
		for _, a := range cited {
			if strings.HasPrefix(a, n+"=") {
				continue outer
			}
		}
		names = append(names, n)
	}
	if len(names) == 0 {
		return nil
	}
	return []string{"ran with extra settings (" + strings.Join(names, ", ") + "): they may change what runs (a narrower set, other flags)"}
}

// Find lists where the cited command occurs in a command line as a command that is run (see Unproven and Never for
// whether it must have run). The cited command may be a chain (`cd x && go test ./...`): its parts must follow each
// other with the same operators.
func Find(line, cited string) []Hit {
	segs := claimSegs(cited)
	if len(segs) == 0 {
		return nil
	}
	cmds := Parse(line)
	var hits []Hit
	if len(segs) == 1 {
		for _, c := range cmds {
			if extra, ok := matchSeg(c, segs[0], false); ok {
				hits = append(hits, Hit{Cmd: c, Extra: extra, Notes: settingsNotes(c, segs[0].assign)})
			}
		}
		return hits
	}
	m := len(segs)
	for i := 0; i+m <= len(cmds); i++ {
		ok := true
		var extra []string
		for k := 0; k < m && ok; k++ {
			c := cmds[i+k]
			if c.Group < 0 || c.Group != cmds[i].Group || c.Seq != cmds[i].Seq+k || (k > 0 && c.Op != segs[k].op) {
				ok = false
				break
			}
			var e []string
			e, ok = matchSeg(c, segs[k], k < m-1)
			extra = e
		}
		if !ok {
			continue
		}
		h := Hit{Cmd: cmds[i+m-1], Extra: extra, Notes: settingsNotes(cmds[i+m-1], segs[m-1].assign)}
		for k := 0; k < m-1; k++ {
			c := cmds[i+k]
			h.Doubt = append(h.Doubt, c.Doubt...)
			h.AfterAnd = h.AfterAnd || c.AfterAnd
			if h.Never == "" {
				h.Never = c.Never
			}
			if h.Stop == "" {
				h.Stop, h.StopFailing = c.Stop, c.StopFailing
			}
		}
		hits = append(hits, h)
	}
	return hits
}

// FindFunc lists the commands of a line that match f, which reads a command's words and says whether it is the kind
// asked for, with notes for a way it differs from what was asked.
func FindFunc(line string, f func(words []string) (notes []string, ok bool)) []Hit {
	return findFunc(line, f, false)
}

func findFunc(line string, f func(words []string) (notes []string, ok bool), lenient bool) []Hit {
	var hits []Hit
	for _, c := range parse(line, lenient) {
		if len(c.Words) == 0 {
			continue
		}
		if notes, ok := f(c.Words); ok {
			hits = append(hits, Hit{Cmd: c, Notes: append(settingsNotes(c, nil), notes...)})
		}
	}
	return hits
}

// Best picks, among the hits that can have run, the one best proven: fewest reasons against it. ok is false when
// every hit cannot have run (or there is none).
func Best(hits []Hit, succeeded bool) (h Hit, ok bool) {
	score := func(h Hit) int {
		s := len(h.Unproven(succeeded))*100 + len(h.Notes)*10
		if !h.ExitIsCall {
			s++
		}
		return s
	}
	for _, c := range hits {
		if c.Never != "" {
			continue
		}
		if !ok || score(c) < score(h) {
			h, ok = c, true
		}
	}
	return h, ok
}
