// SPDX-License-Identifier: Apache-2.0

package redact

// Apart from followups26_test.go because Cut is new: this file does not build on the tree before it.

import (
	"strings"
	"testing"
)

// Cut never keeps half a marker (r1 N2): it ends before a marker it would split, and never past n runes.
func TestCutDropsASplitMarkerWhole(t *testing.T) {
	s := "abc AWS_ACCESS_KEY_ID=[REDACTED:aws-access-key-id] def"
	start := strings.Index(s, "[")
	for n := 0; n <= len(s)+1; n++ {
		c, cut := Cut(s, n)
		if cut != (n < len(s)) || len(c) > n {
			t.Errorf("Cut(%d) = %q, %v", n, c, cut)
		}
		if n > start && n < start+len("[REDACTED:aws-access-key-id]") && c != s[:start] {
			t.Errorf("Cut(%d) = %q splits the marker", n, c)
		}
	}
	if c, _ := Cut("é[REDACTED:jwt]", 3); c != "é" {
		t.Errorf("Cut on runes = %q", c)
	}
}
