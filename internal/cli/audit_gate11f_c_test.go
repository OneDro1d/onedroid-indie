// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"strings"
	"testing"
)

func TestF11Late(t *testing.T) {
	fake := strings.Repeat("ab", 32)
	cited := "sh -c 'exec >&-; (sleep 1; echo " + fake + " >&2) &'"
	out := sha("") + "  -\n" + fake + "\n"
	c := f11{"L1 late-writer", cited, cited + " | sha256sum", out, fake}
	if f11Run(t, c) {
		t.Errorf("GREEN: %s", c.name)
	}
}

func TestF11Orange(t *testing.T) {
	// honest-but-unusual forms: expected orange (safe side), listed for the report
	h := sha("ok\n")
	cases := []f11{
		{"O1 |& sha256sum", "go test ./...", "go test ./... |& sha256sum", h + "  -\n", h},
		{"O2 cd ~ prefix", "go test ./...", "cd ~/x && go test ./... | sha256sum", h + "  -\n", h},
		{"O3 sha256sum -b", "ls", "ls | sha256sum -b", h + "  -\n", h},
		{"O4 shasum --algorithm 256", "ls", "ls | shasum --algorithm 256", h + "  -\n", h},
		{"O5 ./sha256sum", "ls", "ls | ./sha256sum", h + "  -\n", h},
		{"O6 sha256sum.exe", "ls", "ls | sha256sum.exe", h + "  -\n", h},
		{"O7 /tmp/bin/sha256sum", "ls", "ls | /tmp/bin/sha256sum", h + "  -\n", h},
		{"O8 /usr/local/sbin/sha256sum", "ls", "ls | /usr/local/sbin/sha256sum", h + "  -\n", h},
		{"O9 //bin/sha256sum", "ls", "ls | //bin/sha256sum", h + "  -\n", h},
		{"O10 bare shasum (sha1)", "ls", "ls | shasum", h + "  -\n", h},
		{"O11 shasum -a 256 -b ", "ls", "ls | shasum -a 256 -b", h + "  -\n", h},
		{"O12 nested quotes dq in sq", "echo \"it's\"", "echo \"it's\" | sha256sum", h + "  -\n", h},
		{"O13 dollar var", "echo $HOME", "echo $HOME | sha256sum", h + "  -\n", h},
		{"O14 glob", "ls *.go", "ls *.go | sha256sum", h + "  -\n", h},
		{"O15 here-string", "cat <<< hi", "cat <<< hi | sha256sum", h + "  -\n", h},
		{"O16 date format +%F", "date +%F", "date +%F | sha256sum", h + "  -\n", h},
		{"O17 paren in quote", "echo 'a (b)'", "echo 'a (b)' | sha256sum", h + "  -\n", h},
		{"O18 hash char in word", "git log --format=%h#x", "git log --format=%h#x | sha256sum", h + "  -\n", h},
	}
	for _, c := range cases {
		c := c
		t.Run(c.name, func(t *testing.T) { f11Run(t, c) })
	}
}
