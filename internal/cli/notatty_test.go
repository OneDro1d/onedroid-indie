// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Standard input from the null device (`< /dev/null`, as in a script or CI) is not a person at a terminal. It is a
// character device, so it was taken for one: `onedroid claims remote show` asked "Turn it on? [y/N]", read nothing, and
// said only "not turned on", never naming --yes; `onedroid audit` asked and got "not agreed" instead of its "not a
// terminal" message.

func TestTheNullDeviceIsNotATerminal(t *testing.T) {
	f, err := os.Open(os.DevNull)
	if err != nil {
		t.Skipf("no null device: %v", err)
	}
	defer f.Close()
	if isTerminal(f) {
		t.Errorf("%s was taken for a terminal", os.DevNull)
	}
}

// A shell's `< /dev/null` hands the process the null device as its standard input, named /dev/stdin, not /dev/null: the
// device itself must be recognised, not its name (review: with only the name check, a script's redirect still asked).
func TestTheNullDeviceUnderAnotherNameIsNotATerminal(t *testing.T) {
	if _, err := os.Stat(os.DevNull); err != nil {
		t.Skipf("no null device to compare with: %v", err)
	}
	link := filepath.Join(t.TempDir(), "stdin") // the same device under another name, as a redirect gives it
	if err := os.Symlink(os.DevNull, link); err != nil {
		t.Skipf("cannot link to the null device here: %v", err)
	}
	stdin, err := os.Open(link)
	if err != nil {
		t.Skipf("cannot open the null device through a link: %v", err)
	}
	defer stdin.Close()
	if stdin.Name() == os.DevNull {
		t.Fatalf("the file is named %q: this test needs another name", stdin.Name())
	}
	if isTerminal(stdin) {
		t.Errorf("the null device named %q was taken for a terminal", stdin.Name())
	}
}

func TestClaimsRemoteFromTheNullDeviceNamesYes(t *testing.T) {
	_, _, srv := rcStart(t, &rcFake{}, nil, "")
	f, err := os.Open(os.DevNull)
	if err != nil {
		t.Skipf("no null device: %v", err)
	}
	defer f.Close()
	var stdout, stderr bytes.Buffer
	code := run([]string{"claims", "remote", "show", "--url", srv.URL + "/mcp"}, f, &stdout, &stderr)
	if code == 0 {
		t.Fatalf("turned on without consent:\n%s\n%s", stdout.String(), stderr.String())
	}
	if strings.Contains(stdout.String(), "[y/N]") {
		t.Errorf("asked a question of the null device:\n%s", stdout.String())
	}
	if !strings.Contains(stderr.String(), "--yes") {
		t.Errorf("the refusal does not name --yes:\n%s", stderr.String())
	}
}
