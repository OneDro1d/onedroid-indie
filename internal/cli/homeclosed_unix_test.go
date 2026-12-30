// SPDX-License-Identifier: Apache-2.0

//go:build !windows

package cli

import (
	"os"
	"strings"
	"testing"
)

// Each command that writes a setting or a key below the home, or leaves the record without hooks, closes an open home.
func TestCommandsCloseTheHome(t *testing.T) {
	const id = "11111111-2222-4333-8444-555555555555"
	home := textHome(t)
	t.Setenv("CLAUDE_CONFIG_DIR", t.TempDir())
	t.Setenv("ONEDROID_WITNESS_KEY", "")
	t.Setenv("CLAUDE_CODE_SESSION_ID", "")
	if err := os.Mkdir(home, 0o700); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		args  []string
		stdin string
	}{
		{[]string{"claims", "remote", "key"}, rcKey + "\n"},
		{[]string{"claims", "ask", "on", "--session", id}, ""},
		{[]string{"claims", "ask", "off", "--session", id}, ""},
		{[]string{"claims", "remote", "show", "--session", id, "--yes"}, ""},
		{[]string{"claims", "remote", "fix", "--session", id, "--yes"}, ""},
		{[]string{"claims", "remote", "releases", "--session", id, "--yes"}, ""},
		{[]string{"claims", "remote", "off", "--session", id}, ""},
		{[]string{"claims", "remote", "default", "--session", id}, ""},
		{[]string{"claims", "remote", "key", "--remove"}, ""},
		{[]string{"ui", "stop"}, ""},
		{[]string{"uninstall", "--claude"}, ""},
	} {
		if err := os.Chmod(home, 0o777); err != nil {
			t.Fatal(err)
		}
		var out, errb strings.Builder
		if code := run(c.args, strings.NewReader(c.stdin), &out, &errb); code != 0 {
			t.Errorf("%v: %d %s%s", c.args, code, out.String(), errb.String())
		}
		if fi, err := os.Stat(home); err != nil || fi.Mode().Perm() != 0o700 {
			t.Errorf("%v left the home open: %v %v", c.args, fi.Mode(), err)
		}
	}
}

// Taking the hooks out makes no home where there was none.
func TestUninstallMakesNoHome(t *testing.T) {
	home := textHome(t)
	t.Setenv("CLAUDE_CONFIG_DIR", t.TempDir())
	if code, _, errs := cliRun(t, "uninstall", "--claude"); code != 0 {
		t.Fatal(errs)
	}
	if _, err := os.Stat(home); err == nil {
		t.Error("a home was made")
	}
}
