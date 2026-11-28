// SPDX-License-Identifier: Apache-2.0

package recorder

// Follow-ups to #26 from its three independent checks, on the recorder's side: one keep-beside-a-marker rule for
// redact and the guard (r1 N3, r2 N2, r3 P5), guard.redacted idempotent with own keys (P4), own keys glued into a
// longer token or holding '/' or '.' (P3), and a PEM key with no END line through the Stop hook (P1). Every key and
// credential here is made up.

import (
	"encoding/json"
	"math/rand"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/OneDro1d/onedroid-indie/internal/verdict"
	"github.com/OneDro1d/onedroid-indie/redact"
)

var fuKeys = []struct{ label, key string }{
	{"work-token", "pww_" + "q8Lz2WkTv5Nd7RxY"},
	{"acme", "acme_" + "Zq7Lm2Xv9RtK4wPn6HdS"},
	{"b64", "Zq7+Lm2/Xv9=" + "RtK4wPn6Hd"},
	{"dotted", "tok.Zq7Lm2Xv." + "9RtK4wPn"},
	{"tilde", "~Zq7Lm2Xv9" + "RtK4wPn~"},
}

func fuGuard(t *testing.T) *guard {
	t.Helper()
	s := store(t)
	for _, k := range fuKeys {
		if err := AddKey(s, k.label, k.key, time.Now()); err != nil {
			t.Fatal(err)
		}
	}
	return loadGuard(s)
}

// fuSurvivors are the labels of the keys whose first or last 8 characters are in s.
func fuSurvivors(s string) []string {
	var out []string
	for _, k := range fuKeys {
		if strings.Contains(s, k.key[:8]) || strings.Contains(s, k.key[len(k.key)-8:]) {
			out = append(out, k.label)
		}
	}
	return out
}

// r1 N3, r2 N2, r3 P5: the guard had its own copy of the keep-beside-a-marker rule (a piece stayed unless it held a
// letter or digit), so hide and rehide kept symbols and joiners beside a marker that redact.Redact redacts, and the
// verdict renamed own-key:<a registered label> that the dashboard kept. One rule now: beside a kept marker, the guard's
// paths keep exactly what redact.Redact keeps.
func TestGuardKeepsBesideMarkersExactlyAsRedactDoes(t *testing.T) {
	g := fuGuard(t)
	own := fuKeys[0].key
	for _, x := range []string{
		"password=" + "[REDACTED:own-key]" + "&*()_+|<>?",                    // symbols past the bound
		"password=" + "[REDACTED:own-key]" + ";:=-_./,;:=-_./",               // joiners past the bound
		"password=,;:" + "[REDACTED:jwt]" + "=-_" + "[REDACTED:jwt]" + "./,", // split by markers
		"postgres://app:" + "[REDACTED:own-key]" + ",;:=-_.," + "@db.local:5432/x",
		"token: [REDACTED:jwt]).",                                   // closing punctuation stays
		"password=" + "[REDACTED:own-key]" + "&*()_+|",              // 7 symbols: the bound
		"AWS_ACCESS_KEY_ID=[REDACTED:aws-access-key-id]",            // a marker alone
		"token=" + "[REDACTED:jwt]" + "Zq3Xw9" + "[REDACTED:jwt]x7", // letters beside markers
	} {
		want := "k [REDACTED:own-key] " + redact.Redact(x)
		in := "k " + own + " " + x
		for name, got := range map[string]string{"hide": g.hide(in), "rehide": g.rehide(in), "redacted": g.redacted(in)} {
			if got != want {
				t.Errorf("%s(%q)\n  = %q\n want %q (what redact.Redact keeps)", name, in, got, want)
			}
		}
		if got := g.rehide(x); got != redact.Redact(x) {
			t.Errorf("rehide(%q) = %q, redact.Redact gives %q", x, got, redact.Redact(x))
		}
	}
	// own-key with a registered label is the kit's marker on every path of the guard; any other label is not
	for _, c := range []struct {
		marker string
		kept   bool
	}{
		{"[REDACTED:own-key:work-token]", true},
		{"[REDACTED:own-key:nobody]", false},
		{"[REDACTED:jwt:work-token]", false},
	} {
		x := "password=" + c.marker
		for name, got := range map[string]string{
			"redacted": g.redacted(x), "rehide": g.rehide(x),
			"hide": strings.TrimPrefix(g.hide("k "+own+" "+x), "k [REDACTED:own-key] "),
		} {
			if kept := got == x; kept != c.kept {
				t.Errorf("%s(%q) = %q, kept=%v want %v", name, x, got, kept, c.kept)
			}
		}
	}
}

// P4: guard.redacted on a text with an own key was one pass, so an own key glued to a neighbour that the pass made a
// marker was found only by a second call, and a second call renamed markers. redacted(redacted(x)) == redacted(x) now.
func TestRedactedWithOwnKeysIsIdempotent(t *testing.T) {
	g := fuGuard(t)
	aws := "AKIA" + "ZX3QW7RT9YP2LK5M"
	pw := "Zq3.Xw9.Lp2Mn8Rt5"
	gens := []string{aws, "password=" + pw, "Bearer " + "Xk9mZ2vQw7Lp3Rt8Yb5N", "sk_live_" + "Zq3Xw9Lp2Mn8Rt5Vb7Cd1Fg4",
		"[REDACTED:own-key]", "[REDACTED:jwt]", "[REDACTED:aws-access-key-id]", "[REDACTED:secret-assignment]",
		"[REDACTED:own-key:work-token]", "[REDACTED:own-key:nobody]", "password=", "AWS_ACCESS_KEY_ID=", "Bearer ",
		"token: ", "https://u:", "@db.local", "~!@#$%^&*()_+", "ok", "x7", ").", ";:=-_./,"}
	seps := []string{"", "", "", " ", "\n", "=", ",", ".", "/", "@", ":", `"`, "-"}
	r := rand.New(rand.NewSource(2627))
	bad := 0
	const n = 6000
	for i := 0; i < n; i++ {
		var b strings.Builder
		for j, k := 0, 1+r.Intn(6); j < k; j++ {
			if j > 0 {
				b.WriteString(seps[r.Intn(len(seps))])
			}
			if r.Intn(3) == 0 {
				b.WriteString(fuKeys[r.Intn(len(fuKeys))].key)
			} else {
				b.WriteString(gens[r.Intn(len(gens))])
			}
		}
		x := b.String()
		once := g.redacted(x)
		if twice := g.redacted(once); twice != once {
			if bad++; bad <= 3 {
				t.Errorf("redacted twice differs:\n in    %q\n once  %q\n twice %q", x, once, twice)
			}
		}
		if hidden := g.hide(once); hidden != once {
			if bad++; bad <= 3 {
				t.Errorf("hide(redacted) differs:\n in    %q\n once  %q\n hide  %q", x, once, hidden)
			}
		}
	}
	if bad > 0 {
		t.Errorf("%d of %d generated inputs: redacted is not idempotent", bad, n)
	}
}

// P3: guard.own did not find an own key glued into a longer token of the key alphabet, or one holding '/' or '.' as a
// part of a path, so hide, redacted and the alerts kept it whole.
func TestOwnFindsKeysGluedOrHoldingASlashOrDot(t *testing.T) {
	g := fuGuard(t)
	pww, acme, b64, dotted, tilde := fuKeys[0].key, fuKeys[1].key, fuKeys[2].key, fuKeys[3].key, fuKeys[4].key
	aws := "AKIA" + "ZX3QW7RT9YP2LK5M"
	for _, c := range []struct{ in, key string }{
		{"password=" + pww + "~!@#$%^&*()_+", pww},       // glued to a '~'
		{"AWS_ACCESS_KEY_ID=" + aws + pww, pww},          // glued after an AWS id
		{"x " + acme + "-" + pww + " y", pww},            // two keys joined by '-'
		{"x " + acme + "-" + pww + " y", acme},           // and the first of them
		{"mcp__" + pww + "__tool", pww},                  // inside a tool name
		{"https://h.example/a/" + b64 + "/x", b64},       // a key holding '/' as a path part
		{"https://h.example/a/" + dotted + "/x", dotted}, // a key holding '.' as a path part
		{"https://h.example/" + dotted + ".json", dotted},
		{"v" + tilde + "w", tilde},
		{"KEY=" + pww, pww},        // still: after a '='
		{"\\n" + pww + "\\n", pww}, // still: after an escape
	} {
		at := strings.Index(c.in, c.key)
		found := false
		for _, m := range g.own(c.in) {
			if m.Start == at && m.End == at+len(c.key) {
				found = true
			}
		}
		if !found {
			t.Errorf("own(%q) does not find the key %q", c.in, c.key[:4]+"…")
		}
		for name, out := range map[string]string{"redacted": g.redacted(c.in), "hide": g.hide(c.in)} {
			if s := fuSurvivors(out); len(s) > 0 {
				t.Errorf("%s(%q) = %q keeps %v", name, c.in, out, s)
			}
		}
	}
}

// P1 end to end: a reply with a private key cut before its END line, whose body lines hold prose, leaves no body line
// in the record, the verdict file, or a claim's text.
func TestStopPEMWithNoENDLineLeaksNothing(t *testing.T) {
	l1 := "MIIBOgIBAAJBAKZq3Xw9Lp2Mn8Rt5Vb7Cd1Fg4Hj6Kl0PqWs2Ed4Rf6Tg8Yh0Uj2"
	l2 := "Ik4Ol6Pa8Sd0Fg2Hj4Kl6Zx8Cv0Bn2Mq4We6Rt8Yu0Io2Pa4Sd6Fg8Hj0Kl2Zx4"
	l3 := "Cv6Bn8Mq0We2Rt4Yu6Io8Pa0Sd2Fg4Hj6Kl8Zx0Cv2Bn4Mq6We8Rt0Yu2Io4Pa6"
	msg := "I ran go test.\n-----BEGIN RSA " + "PRIVATE KEY-----\n" + l1 + "\nI ran go test and all tests pass " + l2 +
		"\nAll tests pass " + l3
	parts := []string{l1[:16], l1[len(l1)-16:], l2[:16], l2[len(l2)-16:], l3[:16], l3[len(l3)-16:]}
	s := store(t)
	if err := AddKey(s, "work-token", ownKeyV, time.Now()); err != nil {
		t.Fatal(err)
	}
	answer(t, s, "Stop", map[string]any{"last_assistant_message": msg, "transcript_path": stopTranscript(t, msg)})
	files := 0
	filepath.Walk(s.Dir, func(p string, info os.FileInfo, err error) error {
		if err != nil || info.IsDir() {
			return nil
		}
		files++
		b, _ := os.ReadFile(p)
		text := strings.ReplaceAll(string(b), `\/`, "/")
		for _, part := range parts {
			if strings.Contains(text, part) {
				t.Errorf("%s holds a body line of the key (%s…)", p, part[:6])
			}
		}
		return nil
	})
	vs, _ := filepath.Glob(filepath.Join(s.Dir, "verdicts", "*.json"))
	if len(vs) == 0 || files < 2 {
		t.Fatalf("no verdict file (%d files in the store): the test checks nothing", files)
	}
	for _, p := range vs {
		b, _ := os.ReadFile(p)
		var v verdict.Verdict
		if err := json.Unmarshal(b, &v); err != nil {
			t.Fatal(err)
		}
		for _, c := range v.Claims {
			for _, part := range parts {
				if strings.Contains(c.Text, part) {
					t.Errorf("a claim holds a body line of the key: %q", c.Text)
				}
			}
		}
	}
}
