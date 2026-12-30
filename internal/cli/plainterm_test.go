// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"errors"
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
