// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"bytes"
	"strings"
	"testing"
)

// --repo names a repository for the Costs page; one that is not a git repository is refused before
// a socket is opened, and the help names the flag and the new pages.
func TestUIRepoFlag(t *testing.T) {
	t.Setenv("VALOR_HOME", t.TempDir())
	var out, errb bytes.Buffer
	if code := run([]string{"ui", "--repo", t.TempDir()}, strings.NewReader(""), &out, &errb); code != 2 || !strings.Contains(errb.String(), "not a git repository") || out.Len() != 0 {
		t.Errorf("exit %d, stdout %q, stderr %q", code, out.String(), errb.String())
	}
	_, _, help := call()
	for _, want := range []string{"onedroid ui [--port N] [--repo PATH]...", "Costs and Tests pages"} {
		if !strings.Contains(help, want) {
			t.Errorf("help lacks %q", want)
		}
	}
}

// `onedroid ui` refuses an address another machine could reach, before it opens a socket.
func TestUIRefusesNonLoopback(t *testing.T) {
	t.Setenv("VALOR_HOME", t.TempDir())
	for _, args := range [][]string{
		{"ui", "--host", "0.0.0.0"},
		{"ui", "--host", "::"},
		{"ui", "--host", "192.168.1.10"},
		{"ui", "--host", "example.com"},
	} {
		var out, errb bytes.Buffer
		if code := run(args, strings.NewReader(""), &out, &errb); code != 2 || !strings.Contains(errb.String(), "loopback") {
			t.Errorf("%v: exit %d, stderr %q", args, code, errb.String())
		}
		if out.Len() != 0 {
			t.Errorf("%v printed %q", args, out.String())
		}
	}
	for _, args := range [][]string{{"ui", "extra"}, {"ui", "--port", "-1"}, {"ui", "--port", "70000"}} {
		var out, errb bytes.Buffer
		if code := run(args, strings.NewReader(""), &out, &errb); code != 2 {
			t.Errorf("%v: exit %d", args, code)
		}
	}
}
