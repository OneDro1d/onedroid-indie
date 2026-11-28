// SPDX-License-Identifier: Apache-2.0

package redact

import (
	"math/rand"
	"strings"
	"testing"
)

// Found by the independent check of #26.
// F1: a piece beside a kept marker was redacted only when it held a letter or digit, so a credential made of symbols
// glued to a marker was kept ("password=[REDACTED]&*()_+|<>?" stayed whole; main redacts it).
// F2: redacting twice did not always give what redacting once gives: a second pass found what the first left
// ("token=aaaa.[REDACTED]" grew past the entropy bar once the slack token was a marker; plain text beside a new marker;
// an AWS id glued to an Anthropic key). Redact now runs until nothing changes.
func TestRedactSymbolsBesideAMarkerAreRedacted(t *testing.T) {
	syms := "&*()_+|<>?"
	for _, in := range []string{
		"password=[REDACTED]" + syms,
		"password=~!@#$%^" + syms + "[REDACTED:own-key]",
		"password=[REDACTED]" + syms + "[REDACTED:jwt]",
	} {
		if out := Redact(in); strings.Contains(out, syms) {
			t.Errorf("Redact(%q) = %q: the symbols beside the marker are kept", in, out)
		}
	}
	// what only joins a marker to the text stays
	for in, want := range map[string]string{
		"AWS_ACCESS_KEY_ID=[REDACTED:aws-access-key-id]": "AWS_ACCESS_KEY_ID=[REDACTED:aws-access-key-id]",
		`{"api_key":"[REDACTED:stripe-secret-key]"}`:     `{"api_key":"[REDACTED:stripe-secret-key]"}`,
		"password=[REDACTED:own-key], next":              "password=[REDACTED:own-key], next",
	} {
		if out := Redact(in); out != want {
			t.Errorf("Redact(%q) = %q, want %q", in, out, want)
		}
	}
}

func TestRedactTwiceIsRedactOnceForTheShapesTheCheckFound(t *testing.T) {
	pem := "-----BEGIN RSA PRIVATE KEY-----\n" + strings.Repeat("MIIEowIBAAKCAQEAu1SU1LfVLPHCozMxH2Mo4lgOEePzNm0tRgeLezV6ffAt0gun\n", 3) +
		"-----END RSA PRIVATE KEY-----"
	for _, in := range []string{
		"token=aaaa." + "xoxb-" + "1234567890-1234567890123-AbCdEfGhIjKlMnOpQrStUvWx",
		"token: " + pem + "x7",
		"AKIA" + "Q7RZ2W4X6Y8T3M5N" + "sk-ant-api03-" + strings.Repeat("Ab3dE", 18),
	} {
		once := Redact(in)
		if twice := Redact(once); twice != once {
			t.Errorf("Redact twice differs:\n in    %q\n once  %q\n twice %q", in, once, twice)
		}
	}
}

// The property for many shapes at once: credentials of each rule, kept and lookalike markers, symbols and words, glued
// by the joiners a text has. Redact(Redact(x)) == Redact(x), always.
func TestRedactTwiceIsRedactOnceGenerated(t *testing.T) {
	frags := []string{
		"AKIA" + "Q7RZ2W4X6Y8T3M5N", "ghp_" + strings.Repeat("aB3dE", 8), "xoxb-" + "1234567890-" + strings.Repeat("7", 13) + "-" + strings.Repeat("Ab3dE", 4) + "Fg4h",
		"sk_live_" + "Zq3Xw9Lp2Mn8Rt5Vb7Cd1Fg4", "sk-ant-api03-" + strings.Repeat("Ab3dE", 18),
		"eyJhbGciOiJIUzI1NiJ9.eyJzdWIiOiIxMjM0NTY3ODkwIn0.dBjftJeZ4CVPmB92K27uhbUJU1p1r_wW1gFWFOEjXk",
		"Bearer Xk9mZ2vQw7Lp3Rt8Yb5N", "password=", "token=", "api_key: ", `"api_key":"`, "postgres://app:Hn6Wq3Zt9Kp2@db/x",
		"[REDACTED:aws-access-key-id]", "[REDACTED:own-key]", "[REDACTED:jwt]", "[REDACTED:secret-assignment]",
		"[REDACTED]", "[REDACTED:nope]", "[REDACTED:own-key:mine]", "&*()_+|<>?", "~!@#$%^", "aaaa", "x7", "done", "Zq3.Xw9.Lp2Mn8Rt5",
	}
	seps := []string{"", " ", "=", ":", ".", "-", "_", "/", ",", "\n", `"`, "&", "|"}
	r := rand.New(rand.NewSource(26))
	bad := 0
	for i := 0; i < 20000; i++ {
		var b strings.Builder
		for j, n := 0, 1+r.Intn(6); j < n; j++ {
			b.WriteString(frags[r.Intn(len(frags))])
			b.WriteString(seps[r.Intn(len(seps))])
		}
		in := b.String()
		once := Redact(in)
		if twice := Redact(once); twice != once {
			if bad++; bad <= 5 {
				t.Errorf("Redact twice differs:\n in    %q\n once  %q\n twice %q", in, once, twice)
			}
		}
	}
	if bad > 0 {
		t.Errorf("%d of 20000 generated inputs: Redact twice differs from Redact once", bad)
	}
}
