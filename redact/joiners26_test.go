// SPDX-License-Identifier: Apache-2.0

package redact

import (
	"strings"
	"testing"
)

// The second check of #26, F1: a credential made only of joiners (, ; : = - _ . /), glued to a kept marker, was
// kept, though the rules call the same value alone a credential and main redacts it. Joiners beside the markers of a
// match stay only while they total fewer runes than the shortest value any rule accepts; past that every piece is
// redacted, so a credential split by markers into short pieces is caught too. All values are made up.
func TestRedactJoinerCredentialsBesideAMarkerAreRedacted(t *testing.T) {
	const joiners = ",;:=-_./,;:=-_./"
	for _, c := range []struct{ name, in, secret string }{
		{"assignment, after the marker", "password=[REDACTED:secret-assignment]" + joiners[1:], joiners[1:]},
		{"assignment, before own-key", "password=" + joiners[1:] + "[REDACTED:own-key]", joiners[1:]},
		{"assignment, between markers", "password=[REDACTED:jwt]" + joiners[1:] + "[REDACTED:own-key]", joiners[1:]},
		{"JSON api_key", `{"api_key":"[REDACTED:secret-assignment]` + joiners[1:] + `"}`, joiners[1:]},
		{"token colon", "token: [REDACTED:secret-assignment]" + joiners[1:], joiners[1:]},
		{"url password", "postgres://app:[REDACTED:secret-assignment]" + ",;:=-_.,;:" + "@db.local:5432/x", ",;:=-_.,;:"},
		{"split by markers", "password=,;:[REDACTED:jwt]=-_[REDACTED:jwt]./,", "=-_"},
	} {
		// the rules treat the joiners alone as a credential: the control must redact them
		out := Redact(c.in)
		if strings.Contains(out, c.secret) {
			t.Errorf("%s: %q -> %q keeps %q", c.name, c.in, out, c.secret)
		}
		if again := Redact(out); again != out {
			t.Errorf("%s: twice %q != once %q", c.name, again, out)
		}
	}
	for _, in := range []string{"password=" + joiners, "postgres://app:,;:=-_.,;:@db.local:5432/x"} {
		if out := Redact(in); strings.Contains(out, ",;:=-_") {
			t.Errorf("control %q -> %q: the rules do not call it a credential, so this test proves nothing", in, out)
		}
	}
}

// A few joiners between kept markers are text, not a credential: no rule accepts a value that short, so they stay.
func TestRedactKeepsShortJoinersBesideMarkers(t *testing.T) {
	for _, in := range []string{
		"AWS_ACCESS_KEY_ID=[REDACTED:aws-access-key-id]",
		"password=[REDACTED:own-key];",
		`{"api_key":"[REDACTED:openai-api-key]"}`,
		"token=[REDACTED:jwt],[REDACTED:own-key]",
	} {
		if out := Redact(in); out != in {
			t.Errorf("%q -> %q, want it unchanged", in, out)
		}
	}
}
