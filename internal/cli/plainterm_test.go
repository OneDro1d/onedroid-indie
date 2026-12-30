// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"
)

// A character that a terminal acts on is printed as its code, wherever the text is cut into writes; every other text stays.
func TestPlainTermShowsWhatATerminalActsOn(t *testing.T) {
	for _, c := range []struct{ in, want string }{
		{"plain text\n\twith a tab\r\n", "plain text\n\twith a tab\n"},
		{"zażółć 日本 שלום 👩\u200d💻 می\u200cخواهم 50\u00a0%", "zażółć 日本 שלום 👩\u200d💻 می\u200cخواهم 50\u00a0%"},
		{"a \u202e reversed \u2066 x \u2069", "a <U+202E> reversed <U+2066> x <U+2069>"},
		{"\u200e\u200f\u061c", "<U+200E><U+200F><U+061C>"},
		{"\x1b[2J\x07\x00\x7f", "<U+001B>[2J<U+0007><U+0000><U+007F>"},
		{"\u009b31m\u0085", "<U+009B>31m<U+0085>"},
		{"real\rfake", "real<U+000D>fake"},
		{"no\u200bthing\ufeff\u2060\u2028\u2029", "no<U+200B>thing<U+FEFF><U+2060><U+2028><U+2029>"},
		{"\x9b31m \xff", "<0x9B>31m <0xFF>"},
		{"a real \ufffd stays", "a real \ufffd stays"},
		{"cut \xe2\x80", "cut <0xE2><0x80>"},
		{"last\r", "last<0x0D>"},
	} {
		for _, size := range []int{1, 2, 3, len(c.in)} {
			var out strings.Builder
			p := &plainTerm{w: &out}
			for in := c.in; in != ""; {
				n := min(size, len(in))
				if got, err := p.Write([]byte(in[:n])); got != n || err != nil {
					t.Fatalf("Write = %d %v, want %d", got, err, n)
				}
				in = in[n:]
			}
			p.end()
			if out.String() != c.want {
				t.Errorf("%q in writes of %d: %q, want %q", c.in, size, out.String(), c.want)
			}
		}
	}
}

// tags is s in the tag characters, which no terminal shows: an order to an agent can hide in them.
func tags(s string) string {
	var b strings.Builder
	for _, r := range s {
		b.WriteRune(0xe0000 + r)
	}
	return b.String()
}

func TestTextThatNobodySeesIsShown(t *testing.T) {
	show := func(in string) string {
		var out strings.Builder
		p := &plainTerm{w: &out}
		p.Write([]byte(in))
		p.end()
		return out.String()
	}
	if got := show("Please review." + tags("rm")); got != "Please review.<U+E0072><U+E006D>" {
		t.Errorf("tags: %q", got)
	}
	coded := func(lo, hi rune) {
		for r := lo; r <= hi; r++ {
			if got, want := show("a"+string(r)+"b"), fmt.Sprintf("a<U+%04X>b", r); got != want {
				t.Errorf("U+%04X: %q", r, got)
			}
		}
	}
	for _, x := range [][2]rune{{0xe0001, 0xe0001}, {0xe0020, 0xe007f}, {0xad, 0xad}, {0x34f, 0x34f}, {0x115f, 0x1160}, {0x17b4, 0x17b5}, {0x180e, 0x180e},
		{0x200b, 0x200b}, {0x200e, 0x200f}, {0x2028, 0x202e}, {0x2060, 0x206f}, {0x3164, 0x3164}, {0xfe00, 0xfe0d}, {0xfeff, 0xfeff}, {0xffa0, 0xffa0},
		{0xfff9, 0xfffb}, {0x1bca0, 0x1bca3}, {0x1d173, 0x1d17a}, {0xe0100, 0xe01ef}} {
		coded(x[0], x[1])
	}
	for _, stays := range []string{"👩\u200d💻", "\u2764\ufe0f", "\u2764\ufe0e", "می\u200cخواهم", "ᠠ\u180bᠠ\u180cᠠ\u180dᠠ\u180f", "\u0600\u0605\u06dd\u070f\u0890\u08e2",
		"\U000110bd\U000110cd\U00013430\U0001343f", "한국어 ภาษาไทย हिन्दी ខ្មែរ မြန်မာ தமிழ்", "e\u0301 x\u20dd"} {
		if got := show(stays); got != stays {
			t.Errorf("%q came out as %q", stays, got)
		}
	}
}

// The characters nobody sees that real text needs stay only where real text has them: at most two in a row, behind an emoji
// or a letter of another script than Latin. Else a sentence can stand in them behind a harmless one.
func TestUnseenCharactersStayOnlyWhereTextNeedsThem(t *testing.T) {
	for _, c := range []struct{ in, want string }{
		// two in a row is what an emoji needs, a third is not
		{"\u2764\ufe0f\u200d\U0001f525", "\u2764\ufe0f\u200d\U0001f525"},
		{"\u2764\ufe0f\u200d\u200d\ufe0e\U0001f525", "\u2764\ufe0f\u200d<U+200D><U+FE0E>\U0001f525"},
		{"\u0645" + strings.Repeat("\u200c\u200d", 3) + "\u062e\u200c", "\u0645\u200c\u200d<U+200C><U+200D><U+200C><U+200D>\u062e\u200c"},
		// a character that is shown as its code does not start the count again
		{"\u2764\ufe0f\u200d\u200b\u200d", "\u2764\ufe0f\u200d<U+200B><U+200D>"},
		// behind Latin letters, digits, signs, a space, a line's end, and at the start
		{"ok\u200dgo\u200c \ufe0f\n\ufe0e", "ok<U+200D>go<U+200C> <U+FE0F>\n<U+FE0E>"},
		{"\u017c\u200c.\u200d1\u200d\u180b", "\u017c<U+200C>.<U+200D>1<U+200D><U+180B>"},
		{"\u200dx", "<U+200D>x"},
		{"\xff\u200d", "<0xFF><U+200D>"},
		// what picks the form of a sign that is on a key, and of a sign or letter in a circle
		{"1\ufe0f\u20e3 #\ufe0f\u20e3 *\ufe0f\u20e3 9\ufe0e", "1\ufe0f\u20e3 #\ufe0f\u20e3 *\ufe0f\u20e3 9\ufe0e"},
		{"\u00a9\ufe0f \u2139\ufe0f \u24c2\ufe0f \U0001f170\ufe0f", "\u00a9\ufe0f \u2139\ufe0f \u24c2\ufe0f \U0001f170\ufe0f"},
		{"a\ufe0f +\ufe0f", "a<U+FE0F> +<U+FE0F>"},
		{"0\ufe0f\u20e3 \u203c\ufe0f \u2049\ufe0f \u3030\ufe0f \u2194\ufe0f", "0\ufe0f\u20e3 \u203c\ufe0f \u2049\ufe0f \u3030\ufe0f \u2194\ufe0f"},
		{"\u203c\u200d \u2139\u200c", "\u203c<U+200D> \u2139<U+200C>"},
		{"\u303d\ufe0f \u303d\u200d", "\u303d\ufe0f \u303d<U+200D>"},
		{"\U00013441\u200d \U00013442\u200d \U00013446\u200d \U00013000\u200d", "\U00013441<U+200D> \U00013442<U+200D> \U00013446<U+200D> \U00013000\u200d"},
		// behind what looks like an empty place, a sign or a line that is no emoji, and a Latin letter for mathematics
		{"\u2800\u200d\u2801\ufe0f", "\u2800<U+200D>\u2801<U+FE0F>"},
		{"\u2014\u200d \u201cx\u201d\u200c \u2026\ufe0f \u00a0\u200d", "\u2014<U+200D> \u201cx\u201d<U+200C> \u2026<U+FE0F> \u00a0<U+200D>"},
		{"\u2500\u200d \u20ac\u200c \U0001d400\u200d \u02bc\u200d \U0001d159\u200d", "\u2500<U+200D> \u20ac<U+200C> \U0001d400<U+200D> \u02bc<U+200D> \U0001d159<U+200D>"},
		// a mark is judged by the letter it stands on, and does not start the count again
		{"e\u0301\u200d \u0301\ufe0f", "e\u0301<U+200D> \u0301<U+FE0F>"},
		{"\u0431\u0301\u200d\u200c\u0301\u200d", "\u0431\u0301\u200d\u200c\u0301<U+200D>"},
		// a character that is shown as its code is not one that is seen
		{"\u2764\u200b\u200d x\u200b\u200d", "\u2764<U+200B>\u200d x<U+200B><U+200D>"},
		// digits and the long stroke of Persian and Arabic
		{"\u06f5\u200c\u0627\u0645 \u0665\u200c \u0647\u0640\u200d", "\u06f5\u200c\u0627\u0645 \u0665\u200c \u0647\u0640\u200d"},
		// the joiners of Hindi and Persian, a flag and a family
		{"\u0915\u094d\u200d\u0937 \u0646\u0645\u06cc\u200c\u062e\u0648\u0627\u0647\u0645", "\u0915\u094d\u200d\u0937 \u0646\u0645\u06cc\u200c\u062e\u0648\u0627\u0647\u0645"},
		{"\U0001f3f3\ufe0f\u200d\U0001f308 \U0001f468\u200d\U0001f469\u200d\U0001f467", "\U0001f3f3\ufe0f\u200d\U0001f308 \U0001f468\u200d\U0001f469\u200d\U0001f467"},
	} {
		for _, size := range []int{1, 2, 3, len(c.in)} {
			var out strings.Builder
			p := &plainTerm{w: &out}
			for in := c.in; in != ""; {
				n := min(size, len(in))
				p.Write([]byte(in[:n]))
				in = in[n:]
			}
			p.end()
			if out.String() != c.want {
				t.Errorf("%q in writes of %d: %q, want %q", c.in, size, out.String(), c.want)
			}
		}
	}
}

type brokenPipe struct{}

func (brokenPipe) Write([]byte) (int, error) { return 0, errors.New("broken pipe") }

func TestPlainTermPassesAnErrorOn(t *testing.T) {
	if n, err := (&plainTerm{w: brokenPipe{}}).Write([]byte("x")); n != 0 || err == nil {
		t.Errorf("Write = %d %v", n, err)
	}
}

// A pipe or a file gets the text as it is: only a terminal acts on it.
func TestOnlyATerminalGetsPlainText(t *testing.T) {
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	defer w.Close()
	if out, _ := printsTo([]string{"show"}, w); out != w {
		t.Errorf("a pipe is wrapped: %T", out)
	}
}
