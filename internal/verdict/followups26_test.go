// SPDX-License-Identifier: Apache-2.0

package verdict

import (
	"regexp"
	"strings"
	"testing"
)

// The first check of #26, N2: a marker cut by the 600-rune FinalMessage cut or the 240-rune claim cut
// ("…[REDACTED:aws-acc…") was renamed [REDACTED:secret-assignment] by Scrub, and the "…" was lost. A cut never splits a
// marker now: it ends before it. Nothing is kept past the cut either way. Every credential here is made up.
func TestCutKeepsMarkerNames(t *testing.T) {
	aws := "AKIA" + "ZX3QW7RT9YP2LK5M"
	pw := "Zq3.Xw9.Lp2Mn8Rt5"
	pre := "AWS_ACCESS_KEY_ID="
	marker := "[REDACTED:aws-access-key-id]"
	open := regexp.MustCompile(`\[REDACTED:[^\]]*$|\[REDACTED:[^\]]*…`)
	check := func(where, s string) {
		t.Helper()
		if strings.Contains(s, "secret-assignment") {
			t.Errorf("%s: a marker is renamed: %q", where, tail(s))
		}
		if open.MatchString(s) {
			t.Errorf("%s: half a marker is kept: %q", where, tail(s))
		}
		if strings.Contains(s, aws[4:12]) || strings.Contains(s, "Lp2Mn8") {
			t.Errorf("%s: a credential is kept: %q", where, tail(s))
		}
	}
	for at := 600 - len(marker) - len(pre); at <= 600; at++ { // where the AWS id starts, in runes
		text := strings.Repeat("a", at-len(pre)-1) + " " + pre + aws + " password=" + pw + " end. All tests pass."
		var v Verdict
		UseFinalMessageRedacted(&v, text, nil)
		Scrub(&v, nil)
		check("final message", v.FinalMessage)
		if !strings.HasSuffix(v.FinalMessage, "…") {
			t.Errorf("start %d: the cut lost its …: %q", at, tail(v.FinalMessage))
		}
	}
	for at := 240 - len(marker) - len(pre); at <= 240; at++ {
		lead := "I ran go test and all tests pass "
		text := lead + strings.Repeat("b", at-len(lead)-len(pre)-1) + " " + pre + aws + " and " + pw + "."
		var v Verdict
		UseFinalMessageRedacted(&v, text, nil)
		Scrub(&v, nil)
		if len(v.Claims) == 0 {
			t.Fatalf("start %d: no claim, the test checks nothing", at)
		}
		for _, c := range v.Claims {
			check("claim", c.Text)
		}
	}
}

func tail(s string) string {
	if len(s) > 70 {
		return s[len(s)-70:]
	}
	return s
}
