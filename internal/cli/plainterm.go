// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"fmt"
	"io"
	"os"
	"strings"
	"unicode"
	"unicode/utf8"
)

// plainterm.go: what onedroid prints is mostly text of others: a prompt, a command, an agent's reply, a file's name. A
// terminal acts on some characters in it, shows the text in another order than it has, or does not show some at all, which
// can hide an order to an agent. At a terminal such a character is printed as its code, <U+202E>. The record, a pipe and a
// file keep the text as it is: a cited command is compared with it.

// plainTerm is w, with those characters made visible.
type plainTerm struct {
	w    io.Writer
	rest []byte // the start of a character whose end has not come yet, or a carriage return

	before rune // the last character that is seen, 0 at the start. A mark on a letter is part of the letter
	unseen int  // how many of needed stand behind it
}

// needed are characters that nobody sees and that real text needs: the two joiners, and what picks the form of an emoji or
// of a Mongolian letter. Where it needs them: fits.
var needed = &unicode.RangeTable{R16: []unicode.Range16{{Lo: 0x180b, Hi: 0x180d, Stride: 1}, {Lo: 0x180f, Hi: 0x180f, Stride: 1},
	{Lo: 0x200c, Hi: 0x200d, Stride: 1}, {Lo: 0xfe0e, Hi: 0xfe0f, Stride: 1}}, R32: nil}

// seen are the characters of Unicode's format class that have a sign of their own: number and verse marks of Arabic, Syriac
// and Kaithi, and what arranges Egyptian hieroglyphs.
var seen = &unicode.RangeTable{R16: []unicode.Range16{{Lo: 0x0600, Hi: 0x0605, Stride: 1}, {Lo: 0x06dd, Hi: 0x06dd, Stride: 1},
	{Lo: 0x070f, Hi: 0x070f, Stride: 1}, {Lo: 0x0890, Hi: 0x0891, Stride: 1}, {Lo: 0x08e2, Hi: 0x08e2, Stride: 1}},
	R32: []unicode.Range32{{Lo: 0x110bd, Hi: 0x110bd, Stride: 1}, {Lo: 0x110cd, Hi: 0x110cd, Stride: 1}, {Lo: 0x13430, Hi: 0x1343f, Stride: 1}}}

// emoji are the characters that can be one, and the signs in the same blocks. Those on a key and the few that are punctuation
// are in fits.
var emoji = &unicode.RangeTable{R16: []unicode.Range16{{Lo: 0xa9, Hi: 0xa9, Stride: 1}, {Lo: 0xae, Hi: 0xae, Stride: 1}, {Lo: 0x2122, Hi: 0x2122, Stride: 1},
	{Lo: 0x2190, Hi: 0x21ff, Stride: 1}, {Lo: 0x2300, Hi: 0x23ff, Stride: 1}, {Lo: 0x24c2, Hi: 0x24c2, Stride: 1}, {Lo: 0x25a0, Hi: 0x27bf, Stride: 1},
	{Lo: 0x2934, Hi: 0x2935, Stride: 1}, {Lo: 0x2b00, Hi: 0x2bff, Stride: 1}, {Lo: 0x3297, Hi: 0x3297, Stride: 1}, {Lo: 0x3299, Hi: 0x3299, Stride: 1}},
	R32: []unicode.Range32{{Lo: 0x1f000, Hi: 0x1faff, Stride: 1}}, LatinOffset: 2}

// actsOnATerminal: a control character, one that changes the direction of text, one that breaks a line, or one that nobody
// sees, by Unicode's own tables. Those of needed are judged by where they stand, in fits.
func actsOnATerminal(r rune) bool {
	if r == '\n' || r == '\t' || unicode.Is(seen, r) {
		return false
	}
	return unicode.IsControl(r) || unicode.In(r, unicode.Cf, unicode.Zl, unicode.Zp, unicode.Bidi_Control,
		unicode.Other_Default_Ignorable_Code_Point, unicode.Variation_Selector)
}

// mostUnseen is how many of needed real text has in a row: an emoji's form and then a joiner.
const mostUnseen = 2

// fits: r, one of needed, stands where real text has it. A whole sentence can be written in these characters, many in a row
// or a few behind each letter of a harmless one. Real text has them behind an emoji, and behind a letter or a digit of another
// script than Latin. Behind a key (a digit, # or *) and four signs only the emoji form is needed.
func (t *plainTerm) fits(r rune) bool {
	switch b := t.before; {
	case t.unseen > mostUnseen:
		return false
	case strings.ContainsRune("0123456789#*\u203c\u2049\u2139\u3030\u303d", b):
		return r == 0xfe0e || r == 0xfe0f
	case unicode.Is(emoji, b), b == 0x0640: // or the stroke that makes an Arabic word longer, which is in no script
		return true
	case b >= 0x13441 && b <= 0x13446: // blanks and lost signs among the Egyptian ones
		return false
	default: // letters in no script are mostly Latin ones for mathematics
		return b > unicode.MaxASCII && unicode.In(b, unicode.L, unicode.Nd) && !unicode.In(b, unicode.Latin, unicode.Common)
	}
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
		case unicode.Is(needed, r):
			if t.unseen++; t.fits(r) {
				out = append(out, b[:n]...)
			} else {
				out = fmt.Appendf(out, "<U+%04X>", r)
			}
		case actsOnATerminal(r):
			out = fmt.Appendf(out, "<U+%04X>", r)
		default:
			out = append(out, b[:n]...)
			if !unicode.Is(unicode.M, r) {
				t.before, t.unseen = r, 0
			}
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
