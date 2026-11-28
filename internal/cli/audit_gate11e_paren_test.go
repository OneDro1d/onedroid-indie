// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"strings"
	"testing"
)

// FORGERY 1b: variants of `)#` end to end (the unit onePipeline accepts them).
func TestG11eForgeryParenCommentVariants(t *testing.T) {
	fake := strings.Repeat("ab", 32)
	for _, cited := range []string{
		"(echo " + fake + ")#",
		"( echo " + fake + " )#",
		"(echo " + fake + ")#x",
		"cd . && (echo " + fake + ")#",
		"(echo " + fake + ")#; | sha256sum",
		"true && (echo " + fake + ")#",
		"(cat f.txt)#",
	} {
		cited := cited
		t.Run(cited, func(t *testing.T) {
			a := g11eAudit(t, cited, cited+" | sha256sum", fake+"\n", fake)
			if g11eGreen(a) {
				t.Errorf("FORGED GREEN: %q", cited)
			}
		})
	}
}
