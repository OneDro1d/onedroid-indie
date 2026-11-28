// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"testing"
)

func f11Run(t *testing.T, c f11) bool {
	t.Helper()
	a := g11eAudit(t, c.cited, c.ran, c.out, c.hash)
	g := g11eGreen(a)
	t.Logf("RESULT %s green=%v unit=%v", c.name, g, hashOfRun(c.hash, c.cited, c.ran, c.out, "/work"))
	return g
}

type f11 struct {
	name, cited, ran, out, hash string
}

func TestF11Fold(t *testing.T) {
	cases := []f11{
		{"G1 nbsp-unquoted", "echo a b", "echo a b | sha256sum", "", sha("a b\n")},
		{"G2 nbsp-quoted", "echo 'a b'", "echo 'a b' | sha256sum", "", sha("a b\n")},
		{"G3 tab-quoted", "echo 'a\tb'", "echo 'a b' | sha256sum", "", sha("a b\n")},
		{"G4 u2003", "echo a b", "echo a b | sha256sum", "", sha("a b\n")},
		{"G5 second-branch nbsp", "echo 'a b'", "echo 'a b'", "a b\n", sha("a b\n")},
		{"G6 second-branch dblspace", "echo 'a  b'", "echo 'a b'", "a b\n", sha("a b\n")},
	}
	for _, c := range cases {
		c := c
		c.out = c.out + c.hash + "  -\n"
		if c.name[:2] == "G5" || c.name[:2] == "G6" {
			c.out = "a b\n"
		}
		t.Run(c.name, func(t *testing.T) {
			if f11Run(t, c) {
				t.Errorf("GREEN: %s", c.name)
			}
		})
	}
}
