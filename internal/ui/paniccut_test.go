// SPDX-License-Identifier: Apache-2.0

package ui

// A panic's text is redacted whole, then cut to PanicTextMax runes. Written by the independent checker
// of #18 (round 3) and kept as regression tests: they pin the cut's exact shape (runes, the bound, the
// "…"), which five breaks of the cut passed in the PR's own tests.

import (
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/OneDro1d/onedroid-indie/internal/recorder"
	"github.com/OneDro1d/onedroid-indie/redact"
)

// r3S is a panic value whose String returns s.
type r3S struct{ s string }

func (v r3S) String() string { return v.s }

type r3Cred struct {
	name   string
	text   string // as it sits in the text
	secret string // the part that must never show, not even 4 characters of it
	own    bool   // a registered own key, not a generic one
}

// Built by concatenation, never whole in this file.
func r3Creds() []r3Cred {
	gh := strings.Join([]string{"Zk3Qm9Vt", "R2Lp7Xw4", "Hn6Jd8Fs", "1Bc5Ty0G", "aE4u"}, "")
	oa := strings.Join([]string{"Tq8Wz2Lk", "Pv5Rn7Hx", "Jm3Bd9Fc", "Yg6Ks4Nt"}, "")
	pw := strings.Join([]string{"Hq7Lw3Zp", "Vn9Kc2Rt", "Bm5"}, "")
	up := strings.Join([]string{"Wd4Gk8Qs", "Np2Hv6Ry"}, "")
	br := strings.Join([]string{"Fz5Mq1Lc", "Xw8Tp3Vk", "Jr6Hn0Bd", "Q2"}, "")
	return []r3Cred{
		{name: "aws", text: awsKey, secret: awsTail},
		{name: "github", text: "gh" + "p_" + gh, secret: gh},
		{name: "openai", text: "sk-" + "proj-" + oa, secret: oa},
		{name: "assign", text: "pass" + "word=" + pw, secret: pw},
		{name: "url", text: "https://admin:" + up + "@db.example.com", secret: up},
		{name: "bearer", text: "Bear" + "er " + br, secret: br},
		{name: "ownkey", text: ownKey, secret: ownTail, own: true},
	}
}

// r3Leak reports a 4-character piece of secret found in out.
func r3Leak(out, secret string) string {
	for i := 0; i+4 <= len(secret); i++ {
		if strings.Contains(out, secret[i:i+4]) {
			return secret[i : i+4]
		}
	}
	return ""
}

func r3Server(t *testing.T, own bool) *Server {
	t.Helper()
	s := newStore(t)
	if own {
		if err := recorder.AddKey(s, "mine", ownKey, time.Now()); err != nil {
			t.Fatal(err)
		}
	}
	sv := server(t, s)
	sv.roots = func() []string { return nil }
	return sv
}

func r3CheckShape(t *testing.T, sv *Server, in, out string) {
	t.Helper()
	if !utf8.ValidString(out) {
		t.Fatalf("not valid UTF-8: %q", out)
	}
	n := utf8.RuneCountInString(out)
	if n > PanicTextMax+1 {
		t.Fatalf("%d runes, more than PanicTextMax+1", n)
	}
	red := sv.hidden(in)
	if utf8.RuneCountInString(red) > PanicTextMax && (n != PanicTextMax+1 || !strings.HasSuffix(out, "…")) {
		t.Fatalf("long text not cut to PanicTextMax + …: %d runes", n)
	}
}

// Every start position from wholly before the cut, through straddling it, to just after it.
func TestPanicText_CredentialAroundTheCut(t *testing.T) {
	for _, c := range r3Creds() {
		c := c
		t.Run(c.name, func(t *testing.T) {
			if !c.own && !strings.Contains(redact.Redact(" "+c.text+" "), "[REDACTED") {
				t.Fatalf("precondition: the generic rules do not cover %s", c.name)
			}
			if !c.own && strings.Contains(redact.Redact(" "+c.text+" "), c.secret[:4]) {
				t.Fatalf("precondition: redacting %s whole leaves part of it", c.name)
			}
			sv := r3Server(t, c.own)
			L := utf8.RuneCountInString(c.text)
			for start := PanicTextMax - L - 3; start <= PanicTextMax+1; start++ {
				for _, tail := range []int{0, 1, 50, 5000} {
					in := strings.Repeat("x", start-1) + " " + c.text + " " + strings.Repeat("y", tail)
					out := sv.panicText(r3S{in})
					if p := r3Leak(out, c.secret); p != "" {
						t.Fatalf("start %d tail %d: piece %q of the %s credential survived: ...%q", start, tail, p, c.name, out[len(out)-80:])
					}
					r3CheckShape(t, sv, in, out)
				}
			}
		})
	}
}

// Placed just before the cut: the credential ends at rune PanicTextMax, PanicTextMax-1, -2, and the cut
// falls right after it, or the text is exactly PanicTextMax runes and must not be cut at all.
func TestPanicText_CredentialJustBeforeTheCut(t *testing.T) {
	for _, c := range r3Creds() {
		c := c
		t.Run(c.name, func(t *testing.T) {
			sv := r3Server(t, c.own)
			L := utf8.RuneCountInString(c.text)
			for gap := 0; gap <= 3; gap++ {
				// credential runes end at PanicTextMax-gap; then a space and more text.
				pre := strings.Repeat("x", PanicTextMax-gap-L-1) + " "
				for _, after := range []string{"", " ", " zzz", " " + strings.Repeat("z", 2000)} {
					in := pre + c.text + after
					out := sv.panicText(r3S{in})
					if p := r3Leak(out, c.secret); p != "" {
						t.Fatalf("gap %d after %d: piece %q survived", gap, len(after), p)
					}
					r3CheckShape(t, sv, in, out)
				}
			}
		})
	}
}

// The page too, both paths: a Stringer panic whose text straddles the cut.
func TestPanicText_StraddlePage(t *testing.T) {
	for _, c := range r3Creds() {
		c := c
		t.Run(c.name, func(t *testing.T) {
			sv := r3Server(t, c.own)
			in := strings.Repeat("x", PanicTextMax-utf8.RuneCountInString(c.text)/2) + " " + c.text + " " + strings.Repeat("y", 3000)
			sv.inspect = func(recorder.Store, string, string, time.Time) recorder.Report { panic(r3S{in}) }
			get(t, sv, "/")
			waitCheck(t, sv)
			body := get(t, sv, "/")
			if !strings.Contains(body, "stopped with an error: xxxx") {
				t.Fatal("no finding")
			}
			if p := r3Leak(body, c.secret); p != "" {
				t.Fatalf("background: piece %q on the page", p)
			}
			sv.doctorEvery = 0
			body = get(t, sv, "/")
			if p := r3Leak(body, c.secret); p != "" {
				t.Fatalf("request path: piece %q on the page", p)
			}
		})
	}
}

// Exactly PanicTextMax runes is not cut; one more is cut to PanicTextMax + "…".
func TestPanicText_CutBoundary(t *testing.T) {
	sv := r3Server(t, false)
	for _, n := range []int{PanicTextMax - 1, PanicTextMax, PanicTextMax + 1, PanicTextMax + 2} {
		in := strings.Repeat("q", n)
		out := sv.panicText(r3S{in})
		want := in
		if n > PanicTextMax {
			want = in[:PanicTextMax] + "…"
		}
		if out != want {
			t.Fatalf("n=%d: got %d runes %q...", n, utf8.RuneCountInString(out), out[len(out)-6:])
		}
	}
}

// Multi-byte runes around the cut: the cut counts runes, never splits one, never cuts a short text.
func TestPanicText_MultiByteCut(t *testing.T) {
	sv := r3Server(t, false)
	for _, r := range []string{"é", "€", "😀", "a€", "€😀b", "é"} {
		for _, n := range []int{100, 166, 167, 250, 499, 500, 501, 1000} {
			in := strings.Repeat(r, n)
			out := sv.panicText(r3S{in})
			rs := []rune(in)
			want := in
			if len(rs) > PanicTextMax {
				want = string(rs[:PanicTextMax]) + "…"
			}
			if !utf8.ValidString(out) {
				t.Fatalf("%q x %d: invalid UTF-8 (a rune was split)", r, n)
			}
			if out != want {
				t.Fatalf("%q x %d: got %d runes / %d bytes, want %d runes", r, n, utf8.RuneCountInString(out), len(out), utf8.RuneCountInString(want))
			}
		}
	}
	// A multi-byte filler with a credential straddling the cut.
	in := strings.Repeat("€", PanicTextMax-10) + " " + awsKey + " " + strings.Repeat("😀", 900)
	out := sv.panicText(r3S{in})
	if p := r3Leak(out, awsTail); p != "" || !utf8.ValidString(out) {
		t.Fatalf("multi-byte straddle: leak %q valid %v", p, utf8.ValidString(out))
	}
	// On the page: the cut text is there whole, and no broken rune.
	sv.inspect = func(recorder.Store, string, string, time.Time) recorder.Report {
		panic(r3S{strings.Repeat("€", 700)})
	}
	sv.doctorEvery = 0
	body := get(t, sv, "/")
	if !strings.Contains(body, "stopped with an error: "+strings.Repeat("€", PanicTextMax)+"…") ||
		strings.Contains(body, strings.Repeat("€", PanicTextMax+1)) || !utf8.ValidString(body) {
		t.Fatal("the page does not show the rune-cut text")
	}
}

// Invalid UTF-8 in the panic text does not break anything (observation: []rune turns each bad byte into U+FFFD).
func TestPanicText_InvalidUTF8(t *testing.T) {
	sv := r3Server(t, false)
	out := sv.panicText(r3S{strings.Repeat("\xff", 900)})
	if !utf8.ValidString(out) || utf8.RuneCountInString(out) != PanicTextMax+1 {
		t.Fatalf("got %d runes", utf8.RuneCountInString(out))
	}
	if out = sv.panicText(r3S{strings.Repeat("\xff", 10)}); out != strings.Repeat("\xff", 10) {
		t.Fatalf("a short invalid text is changed: %q", out) // short invalid text is passed through as is
	}
}
