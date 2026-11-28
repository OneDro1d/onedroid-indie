// SPDX-License-Identifier: Apache-2.0

package recorder

import (
	"strings"
	"testing"
	"time"
)

// The check of #21 (N1): only the markers the kit writes are kept when a text is hidden again, and none of #21's tests
// pinned which those are. A marker is kept only with a rule's id, or own-key bare or with a REGISTERED label; anything
// else marker-shaped is a credential's text and is redacted (a secret in [a-z0-9-] written as [REDACTED:<secret>]
// would otherwise survive).
func TestHideKeepsOnlyTheKitsMarkers(t *testing.T) {
	s := store(t)
	const key = "pww_q8Lz2WkT7nYb3Hm9"
	if err := AddKey(s, "work-token", key, time.Now()); err != nil {
		t.Fatal(err)
	}
	g := loadGuard(s)
	secret := "zq3xw9lp2mn8rt5vb7cd" // lower case and digits: fits the id pattern [a-z0-9-]
	for _, c := range []struct {
		marker string
		kept   bool
	}{
		{"[REDACTED:aws-access-key-id]", true},
		{"[REDACTED:secret-assignment]", true},
		{"[REDACTED:own-key]", true},
		{"[REDACTED:own-key:work-token]", true},
		{"[REDACTED:" + secret + "]", false},         // not a rule's id
		{"[REDACTED:own-key:" + secret + "]", false}, // a label nobody registered
		{"[REDACTED:jwt:work-token]", false},         // a label on a rule that has none
		{"[REDACTED:aws-access-key-id:" + secret + "]", false},
	} {
		in := "k " + key + " password=" + c.marker
		out := g.hide(in)
		if strings.Contains(out, key[:8]) {
			t.Fatalf("hide(%q) keeps the own key: %q", in, out)
		}
		if c.kept && !strings.Contains(out, "password="+c.marker) {
			t.Errorf("the kit's marker %s is not kept: hide(%q) = %q", c.marker, in, out)
		}
		if !c.kept && (strings.Contains(out, secret[:8]) || strings.Contains(out, "password="+c.marker)) {
			t.Errorf("a marker-shaped secret is kept: hide(%q) = %q", in, out)
		}
	}
}
