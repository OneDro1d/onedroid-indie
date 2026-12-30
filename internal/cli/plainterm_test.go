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
