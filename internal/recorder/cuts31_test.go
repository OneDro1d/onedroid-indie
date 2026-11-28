// SPDX-License-Identifier: Apache-2.0

package recorder

// #31's check, N1: three claims with no test that could fail. The recorder's cutLine and summaryMax never keep half a
// marker (mutants MC5, MC6: back to a plain rune cut), and rehide is redacted, to the fixpoint (mutant MS4: one pass).
// Every key and credential here is made up.

import (
	"math/rand"
	"regexp"
	"strings"
	"testing"

	"github.com/OneDro1d/onedroid-indie/redact"
)

var reKitMarker = regexp.MustCompile(`\[REDACTED:[a-z0-9-]{1,64}(?::[^\]\s\[]{1,128})?\]`)

func TestRecorderCutsNeverSplitAMarker(t *testing.T) {
	s := "I ran the tests. AWS_ACCESS_KEY_ID=[REDACTED:aws-access-key-id] and the token [REDACTED:jwt], see [REDACTED:own-key] ok."
	if redact.Redact(s) != s {
		t.Fatalf("the test text is not stable under redact.Redact: %q", redact.Redact(s))
	}
	spans := reKitMarker.FindAllStringIndex(s, -1)
	for name, f := range map[string]func(string, int) string{"cutLine": cutLine, "summaryMax": summaryMax} {
		bad := 0
		for n := 2; n <= len([]rune(s))+1; n++ {
			got := f(s, n)
			body := strings.TrimSuffix(got, "…")
			if !strings.HasPrefix(s, body) {
				t.Fatalf("%s(s, %d) = %q is not a prefix of s and \"…\"", name, n, got)
			}
			for _, sp := range spans {
				if sp[0] < len(body) && len(body) < sp[1] {
					if bad++; bad <= 3 {
						t.Errorf("%s(s, %d) = %q ends inside the marker %q", name, n, got, s[sp[0]:sp[1]])
					}
				}
			}
			if again := redact.Redact(got); again != got {
				t.Errorf("%s(s, %d) = %q: redact.Redact changes it to %q", name, n, got, again)
			}
		}
		if bad > 0 {
			t.Errorf("%s: %d cuts end inside a marker", name, bad)
		}
	}
}

// rehide is redacted: own keys and every credential in one merged set, repeated until the text stops changing, so a
// second rehide changes nothing.
func TestRehideIsRedactedToTheFixpoint(t *testing.T) {
	g := fuGuard(t)
	aws := "AKIA" + "ZX3QW7RT9YP2LK5M"
	gens := []string{aws, "password=" + "Zq3.Xw9.Lp2Mn8Rt5", "Bearer " + "Xk9mZ2vQw7Lp3Rt8Yb5N", "sk_live_" + "Zq3Xw9Lp2Mn8Rt5Vb7Cd1Fg4",
		"[REDACTED:own-key]", "[REDACTED:jwt]", "[REDACTED:aws-access-key-id]", "[REDACTED:secret-assignment]",
		"[REDACTED:own-key:work-token]", "password=", "AWS_ACCESS_KEY_ID=", "Bearer ", "token: ", "https://u:", "@db.local",
		"~!@#$%^&*()_+", "ok", "x7", ").", ";:=-_./,"}
	seps := []string{"", "", "", " ", "\n", "=", ",", ".", "/", "@", ":", `"`, "-"}
	r := rand.New(rand.NewSource(3106))
	bad, moved := 0, 0
	const n = 8000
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
		once := g.rehide(x)
		if g.redactOnce(x) != g.redacted(x) {
			moved++ // a text one pass does not settle: the case this test is for
		}
		if twice := g.rehide(once); twice != once || once != g.redacted(x) {
			if bad++; bad <= 3 {
				t.Errorf("rehide is not redacted to the fixpoint:\n in    %q\n once  %q\n twice %q", x, once, twice)
			}
		}
	}
	if bad > 0 {
		t.Errorf("%d of %d generated inputs", bad, n)
	}
	if moved == 0 {
		t.Errorf("no generated input needs a second pass: the test checks nothing")
	}
	t.Logf("%d inputs, %d need more than one pass", n, moved)
}
