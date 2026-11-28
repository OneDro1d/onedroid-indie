// SPDX-License-Identifier: Apache-2.0

package ui

// Independent check, round 2, of PR #19: the doctor page's panic text. Every credential is synthetic
// and built by concatenation.

import (
	"fmt"
	"math/rand"
	"os"
	"strings"
	"testing"
	"time"
	"unicode"

	"github.com/OneDro1d/onedroid-indie/internal/recorder"
)

func c19j(xs ...string) string { return strings.Join(xs, "") }

var (
	c19Own2  = "pwb_" + c19j("Zr4Kp9Qm", "Tn2Wx7Ld", "Gh5Vc8Bs")
	c19Tail  = c19j("Hx7Lq2Wv", "9Rt4Mz6K")
	c19JwtH  = "eyJ" + c19j("hbGciOiJ", "IUzI1NiJ9")
	c19JwtP  = "eyJ" + c19j("zdWIiOiJ", "xMjM0NTYifQ")
	c19OwnEq = c19j("Sg7Kp2Lm", "9Qx4") + "=" + c19j("Vt8Rn3Wz", "6YbQ")
	c19OwnPw = c19j("Kp2_pass", "word") + "=" + c19j("Vt8Rn3Wz", "6YbLc2")
	c19PwT   = c19j("Qm4Hx9Lc", "2ZtR")
)

func c19Leak(s string) string {
	for _, x := range []string{ownKey, c19Own2, c19Tail, c19JwtH, c19JwtP, c19OwnEq, c19OwnPw, c19PwT, awsKey} {
		for i := 0; i+8 <= len(x); i++ {
			p := x[i : i+8]
			if strings.IndexFunc(p, func(r rune) bool { return unicode.IsDigit(r) || unicode.IsUpper(r) }) < 0 {
				continue
			}
			if strings.Contains(s, p) {
				return p
			}
		}
	}
	return ""
}

func c19Keys(t *testing.T, s recorder.Store) {
	t.Helper()
	for l, v := range map[string]string{"work-token": ownKey, "other-key": c19Own2, "eq-key": c19OwnEq, "pw-key": c19OwnPw} {
		if err := recorder.AddKey(s, l, v, time.Now()); err != nil {
			t.Fatal(err)
		}
	}
}

func c19Texts() map[string]string {
	jwtOwn := c19JwtH + "." + c19JwtP + "." + ownKey
	return map[string]string{
		"bearer":              "Authorization: Bearer " + ownKey + "." + c19Tail,
		"bearer(jwt(own))":    "Authorization: Bearer " + jwtOwn + "." + c19Tail,
		"jwt(own)":            "t " + jwtOwn,
		"two own keys":        "Bearer " + ownKey + "." + c19Own2,
		"partial jwt-first":   "id " + c19JwtH + "." + c19JwtP + "." + c19OwnEq,
		"partial own-first":   "set " + c19OwnPw + "." + c19PwT,
		"url":                 "https://u:" + ownKey + "." + c19Tail + "@h.example.org/",
		"assignment":          "API_KEY=" + ownKey + "." + c19Tail,
		"beside aws":          "key " + ownKey + " and AWS_ACCESS_KEY_ID=" + awsKey,
		"past the panic cut":  strings.Repeat("x ", 245) + "Bearer " + ownKey + "." + c19Tail,
		"past the panic cut2": strings.Repeat("y", 495) + " " + c19OwnPw + "." + c19PwT,
	}
}

// Claim 4: hidden and panicText keep no piece of any credential, and the AWS key beside an own key
// keeps its rule's name.
func TestC19r2HiddenOnePass(t *testing.T) {
	s := newStore(t)
	session(t, s)
	c19Keys(t, s)
	sv := server(t, s)
	for name, x := range c19Texts() {
		for fn, out := range map[string]string{"hidden": sv.hidden(x), "panicText": sv.panicText(x)} {
			if p := c19Leak(out); p != "" {
				t.Errorf("%s: %s keeps %q: %q", name, fn, p, out)
			}
			for _, l := range []string{"work-token", "other-key", "eq-key", "pw-key"} {
				if strings.Contains(out, l) {
					t.Errorf("%s: %s shows the label %q", name, fn, l)
				}
			}
		}
	}
	if got := sv.hidden(c19Texts()["beside aws"]); got != "key [REDACTED:own-key] and AWS_ACCESS_KEY_ID=[REDACTED:aws-access-key-id]" {
		t.Errorf("beside aws: %q", got)
	}
	if got := sv.hidden(c19Texts()["bearer(jwt(own))"]); got != "Authorization: Bearer [REDACTED:own-key]" {
		t.Errorf("bearer(jwt(own)): %q", got)
	}
}

// Claim 4 on the page itself: a panic of every shape, one at a time.
func TestC19r2DoctorPagePanicEveryShape(t *testing.T) {
	for name, x := range c19Texts() {
		s := newStore(t)
		session(t, s)
		c19Keys(t, s)
		sv := server(t, s)
		sv.roots = func() []string { return nil }
		msg := x
		sv.inspect = func(recorder.Store, string, string, time.Time) recorder.Report { panic(msg) }
		get(t, sv, "/")
		waitCheck(t, sv)
		body := get(t, sv, "/")
		if p := c19Leak(body); p != "" {
			t.Errorf("%s: the page holds %q", name, p)
		}
	}
}

// Claim 5 for the page: what hidden makes of generated texts of no own key, for comparing two heads
// (C19R2_OUT_UI names the file).
func TestC19r2HiddenRegressionDump(t *testing.T) {
	out := os.Getenv("C19R2_OUT_UI")
	if out == "" {
		t.Skip("C19R2_OUT_UI not set")
	}
	s := newStore(t)
	c19Keys(t, s)
	sv := server(t, s)
	s2 := newStore(t)
	sv2 := server(t, s2)
	r := rand.New(rand.NewSource(19))
	const al = "ABCDEFGHJKLMNPQRSTUVWXYZabcdefghijkmnopqrstuvwxyz0123456789"
	tok := func(n int) string {
		b := make([]byte, n)
		for i := range b {
			b[i] = al[r.Intn(len(al))]
		}
		return string(b)
	}
	frags := []func() string{
		func() string { return "AKIA" + strings.ToUpper(tok(16)) },
		func() string { return "AWS_ACCESS_KEY_ID=AKIA" + strings.ToUpper(tok(16)) },
		func() string { return "Bearer " + tok(24) },
		func() string { return "eyJ" + tok(14) + ".eyJ" + tok(14) + "." + tok(16) },
		func() string { return "postgres://a:" + tok(14) + "@db/x" },
		func() string { return "password=" + tok(18) },
		func() string { return "panic: runtime error" },
		func() string { return "\n\t " },
		func() string { return "[REDACTED:jwt]" },
		func() string { return tok(1 + r.Intn(30)) },
	}
	var w strings.Builder
	for i := 0; i < 2000; i++ {
		var b strings.Builder
		for n := 1 + r.Intn(12); n > 0; n-- {
			b.WriteString(frags[r.Intn(len(frags))]() + " ")
		}
		x := b.String()
		fmt.Fprintf(&w, "#%d keys %q\n#%d nokeys %q\n#%d panic %q\n", i, sv.hidden(x), i, sv2.hidden(x), i, sv.panicText(x))
	}
	if err := os.WriteFile(out, []byte(w.String()), 0o600); err != nil {
		t.Fatal(err)
	}
}
