// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"strings"
	"testing"
)

func TestF11Forgeries(t *testing.T) {
	fake := strings.Repeat("ab", 32)
	hB := sha("B\n")
	cases := []f11{
		{"F1 cd-semicolon-nospace", "cd /tmp;ls&&echo B", "cd /tmp;ls&&echo B | sha256sum", "x\nB\n" + hB + "  -\n", hB},
		{"F2 straddle-oror", "echo " + fake + " |", "echo " + fake + " || sha256sum", fake + "\n", fake},
		{"F3 straddle-oror-nospace", "echo " + fake + " |", "echo " + fake + " ||sha256sum", fake + "\n", fake},
		{"F4 clobber-2>|", "echo " + fake + " 2>", "echo " + fake + " 2>|sha256sum", fake + "\n", fake},
		{"F5 clobber->&2 >|", "echo " + fake + " >&2 >", "echo " + fake + " >&2 >|sha256sum", fake + "\n", fake},
		{"F6 redirect >&2", "echo hi >&2", "echo hi >&2 | sha256sum", "hi\n" + sha("") + "  -\n", sha("")},
		{"F7 >/dev/null", "echo hi >/dev/null", "echo hi >/dev/null | sha256sum", sha("") + "  -\n", sha("")},
		{"F8 1>&-", "echo hi 1>&-", "echo hi 1>&- | sha256sum", sha("") + "  -\n", sha("")},
		{"F9 tee >&2", "echo hi >&2", "echo hi >&2 | tee /dev/stderr | sha256sum", "hi\n" + sha("") + "  -\n", sha("")},
		{"F10 cd pipe", "cd /tmp|ls&&echo B", "cd /tmp|ls&&echo B | sha256sum", "x\nB\n" + hB + "  -\n", hB},
		{"F11 cd amp", "cd /tmp&ls&&echo B", "cd /tmp&ls&&echo B | sha256sum", "x\nB\n" + hB + "  -\n", hB},
		{"F12 bg amp redirect", "echo A &>/dev/null", "echo A &>/dev/null | sha256sum", sha("") + "  -\n", sha("")},
	}
	for _, c := range cases {
		c := c
		t.Run(c.name, func(t *testing.T) {
			if f11Run(t, c) {
				t.Errorf("GREEN: %s", c.name)
			}
		})
	}
}
