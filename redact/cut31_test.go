// SPDX-License-Identifier: Apache-2.0

package redact

// #31's check, N1 (mutant MC3): Cut looked for a marker it would split at the LAST '[' before the cut; looking at the
// first passed every test and kept half of the second of two markers. Every cut through a text with several markers.

import (
	"regexp"
	"testing"
)

var reAnyMarker = regexp.MustCompile(`\[REDACTED:[a-z0-9-]{1,64}(?::[^\]\s\[]{1,128})?\]`)

func TestCutNeverSplitsALaterMarker(t *testing.T) {
	for _, s := range []string{
		"a [REDACTED:jwt] b [REDACTED:aws-access-key-id] c",
		"[REDACTED:own-key][REDACTED:jwt] then AWS_ACCESS_KEY_ID=[REDACTED:aws-access-key-id].",
		"x [y] [REDACTED:secret-assignment] z [REDACTED:own-key:work-token] end",
		"é [REDACTED:jwt] ü [REDACTED:slack-token] ö [REDACTED:private-key] ...",
	} {
		spans := reAnyMarker.FindAllStringIndex(s, -1)
		if len(spans) < 2 {
			t.Fatalf("%q holds %d markers, want 2 or more", s, len(spans))
		}
		for n := 0; n <= len([]rune(s)); n++ {
			c, _ := Cut(s, n)
			if len(c) > len(s) || s[:len(c)] != c {
				t.Fatalf("Cut(%q, %d) = %q is not a prefix", s, n, c)
			}
			for _, sp := range spans {
				if sp[0] < len(c) && len(c) < sp[1] {
					t.Errorf("Cut(%q, %d) = %q ends inside the marker %q", s, n, c, s[sp[0]:sp[1]])
				}
			}
		}
	}
}
