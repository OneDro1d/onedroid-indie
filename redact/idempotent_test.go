// SPDX-License-Identifier: Apache-2.0

package redact

import (
	"strings"
	"testing"
)

// Found by the independent check of #20 (F3): a text redacted once and then again (the verdict's Scrub after Build)
// lost its marker names: "AWS_ACCESS_KEY_ID=[REDACTED:aws-access-key-id]" read as a secret-assignment the second time
// and became "AWS_ACCESS_KEY_ID=[REDACTED:secret-assignment]". A marker Redact writes is not a secret; redacting twice
// now gives what redacting once gives.
func TestRedactTwiceIsRedactOnce(t *testing.T) {
	aws := "AKIA" + "Q7RZ2W4X6Y8T3M5N"
	for _, in := range []string{
		"AWS_ACCESS_KEY_ID=" + aws,
		"export AWS_ACCESS_KEY_ID=" + aws + " && go test ./...",
		`{"api_key":"` + "sk_live_" + "Zq3Xw9Lp2Mn8Rt5Vb7Cd1Fg4" + `"}`,
		"password=" + "Zq3.Xw9.Lp2Mn8Rt5",
		"Authorization: Bearer " + "Xk9mZ2vQw7Lp3Rt8Yb5N",
		"token=[REDACTED:own-key]",
		"postgres://app:" + "Hn6Wq3Zt9Kp2" + "@db.local:5432/x",
		"a jwt " + "eyJhbGciOiJIUzI1NiJ9" + "." + "eyJzdWIiOiIxMjM0NTY3ODkwIn0" + "." + "dBjftJeZ4CVPmB92K27uhbUJU1p1r_wW1gFWFOEjXk",
	} {
		once := Redact(in)
		if twice := Redact(once); twice != once {
			t.Errorf("Redact twice renames a marker:\n in    %q\n once  %q\n twice %q", in, once, twice)
		}
	}
}

// What only looks like a marker is still redacted: an id no rule has, a label (Redact never writes one), a marker with
// a credential glued to it, and a value that starts with a marker and goes on.
func TestRedactLookalikeMarkersAreNotKept(t *testing.T) {
	secret := "q8Lz2WkT7nYb3Hm9Xv4"
	for _, in := range []string{
		"password=[REDACTED:" + strings.ToLower(secret) + "]",
		"password=[REDACTED:nosuchrule-" + strings.ToLower(secret) + "]",
		"password=[REDACTED:own-key:" + secret + "]",
		"password=[REDACTED:jwt:" + secret + "]",
		"password=[REDACTED:aws-access-key-id]" + secret,
		"password=" + secret + "[REDACTED:aws-access-key-id]",
	} {
		out := Redact(in)
		if strings.Contains(strings.ToLower(out), strings.ToLower(secret[:8])) {
			t.Errorf("Redact(%q) = %q: the secret is kept", in, out)
		}
	}
}
