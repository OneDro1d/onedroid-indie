// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"fmt"
	"io"
	"os"
	"unicode"
	"unicode/utf8"
)

// plainterm.go: what onedroid prints is mostly text of others: a prompt, a command, an agent's reply, a file's name. A
// terminal acts on some characters in it, or shows the text in another order than it has. At a terminal such a character is
// printed as its code, <U+202E>. The record, JSON and a pipe keep the text as it is: a cited command is compared with it.

// plainTerm is w, with those characters made visible.
type plainTerm struct {
	w    io.Writer
	rest []byte // the start of a character whose end has not come yet, or a carriage return
}

// actsOnATerminal: a control character, one that changes the direction of text, one that breaks a line, or one that
// takes no room. The joiners that some scripts and emoji need stay.
func actsOnATerminal(r rune) bool {
	switch r {
	case '\n', '\t':
		return false
	case '\u200b', '\u2028', '\u2029', '\u2060', '\ufeff':
		return true
	}
	return unicode.IsControl(r) || unicode.Is(unicode.Bidi_Control, r)
}

func (t *plainTerm) Write(p []byte) (int, error) {
	b := append(t.rest, p...)
	var out []byte
	for t.rest = nil; len(b) > 0; {
		if b[0] == '\r' && len(b) == 1 || !utf8.FullRune(b) {
			t.rest = append([]byte(nil), b...)
			break
		}
		r, n := utf8.DecodeRune(b)
		switch {
		case r == '\r' && b[1] == '\n': // a line's end
		case r == utf8.RuneError && n == 1:
			out = fmt.Appendf(out, "<0x%02X>", b[0])
		case actsOnATerminal(r):
			out = fmt.Appendf(out, "<U+%04X>", r)
		default:
			out = append(out, b[:n]...)
		}
		b = b[n:]
	}
	if _, err := t.w.Write(out); err != nil {
		return 0, err
	}
	return len(p), nil
}

// end prints what was held back: nothing more comes.
func (t *plainTerm) end() {
	for _, c := range t.rest {
		fmt.Fprintf(t.w, "<0x%02X>", c)
	}
	t.rest = nil
}

// ownTerminal are the commands that hand the terminal to another program, and the hooks, whose answer a program reads.
var ownTerminal = map[string]bool{"hook": true, "demo": true, "audit": true}

// runAtTerminal is run with this process's own streams.
func runAtTerminal(args []string) int {
	out, outEnd := printsTo(args, os.Stdout)
	errs, errsEnd := printsTo(args, os.Stderr)
	defer outEnd()
	defer errsEnd()
	return run(args, os.Stdin, out, errs)
}

// printsTo is where a command prints to f, and what to call when it has ended.
func printsTo(args []string, f *os.File) (io.Writer, func()) {
	if len(args) > 0 && ownTerminal[args[0]] || !isTerminal(f) {
		return f, func() {}
	}
	t := &plainTerm{w: f}
	return t, t.end
}
